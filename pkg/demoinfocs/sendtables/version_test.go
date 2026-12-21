package sendtables

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// versionChecker reads entities and checks that what it read at a version is all there is to read at that version,
// see stbridge.Version. Versions only grow, so the last read of each entity is enough.
type versionChecker struct {
	t     *testing.T
	reads map[*Entity]versionRead
	// repeats and changes count the reads at the version of the read before, and at a new one.
	repeats, changes int
}

type versionRead struct {
	version uint64
	values  string
}

func newVersionChecker(t *testing.T) *versionChecker {
	t.Helper()

	return &versionChecker{t: t, reads: make(map[*Entity]versionRead)}
}

func (c *versionChecker) read(e *Entity) {
	c.t.Helper()

	now, last := versionRead{e.version, e.String()}, c.reads[e]
	c.reads[e] = now

	assert.Positive(c.t, now.version)

	if now.version != last.version {
		assert.Greater(c.t, now.version, last.version)

		c.changes++

		return
	}

	c.repeats++

	if now.values != last.values {
		c.t.Errorf("entity %d changed without a new version (%d)", e.index, now.version)
	}
}

// Real data: every entity is read in all of its update handlers, in the other callbacks, and after each message.
func TestVersion_RealData(t *testing.T) {
	t.Parallel()

	p, err := newS2Parser(t, s2File(t, "sendtables.bin"))
	require.NoError(t, err)

	c := newVersionChecker(t)

	for _, class := range p.classesById {
		class.OnEntityCreated(func(e *Entity) {
			read := func() { c.read(e) }

			read()
			e.OnCreateFinished(read)
			e.OnUpdateFinished(read)
			e.OnLeavePVS(read)
			e.OnEnterPVS(read)
			e.OnDestroy(read)

			for i, prop := range e.Properties() {
				if i%40 == 0 { // a read of all values per property would take too long
					prop.OnUpdate(func(PropertyValue) { read() })
				}
			}
		})
	}

	p.OnEntity(func(e *Entity, _ stbridge.EntityOp) error {
		c.read(e)

		return nil
	})

	for _, m := range readPacketEntities(s2File(t, "packetentities.bin"))[:10] {
		require.NoError(t, p.OnPacketEntities(m))

		for _, e := range p.entities.all() {
			c.read(e)
		}
	}

	assert.Positive(t, c.changes)
	assert.Positive(t, c.repeats)
}

// Every op of an entity packet that changes an entity's values changes its version.
func TestVersion_EntityOps(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)
	c := newVersionChecker(t)

	p.classesById[0].OnEntityCreated(func(e *Entity) {
		e.Property("m_arr").OnUpdate(func(PropertyValue) { c.read(e) })
	})

	apply := func(op entityOp) *Entity {
		op.index = 5
		require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, op)))

		e := p.entities.at(5)
		c.read(e)

		return e
	}

	e := apply(entityOp{serial: 1, arrSize: 1})

	for _, step := range []struct {
		name    string
		op      entityOp
		changes bool
	}{
		{"update", entityOp{update: true, arrSize: 2}, true},
		{"leave", entityOp{leave: true}, false},
		{"back by an update", entityOp{update: true, arrSize: 3}, true},
		{"leave again", entityOp{leave: true}, false},
		{"back by a re-create", entityOp{serial: 1, arrSize: 4}, true},
		{"re-create without a leave, without values", entityOp{serial: 1, noArr: true}, true},
		{"delete", entityOp{delete: true}, false},
		{"re-activated by an update", entityOp{update: true, arrSize: 5}, true},
	} {
		before := e.version
		assert.Same(t, e, apply(step.op), step.name)
		assert.Equal(t, step.changes, e.version != before, step.name)
	}

	assert.NotSame(t, e, apply(entityOp{serial: 2, arrSize: 6}), "a new entity at the index is another *Entity")
}

// With IgnorePacketEntitiesPanic, parsing goes on after corrupt data: what's left of the entity has a new version too.
func TestVersion_CorruptData(t *testing.T) {
	t.Parallel()

	t.Run("re-entry before the first field", func(t *testing.T) {
		t.Parallel()

		p := budgetTestParser(t)

		require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 1, arrSize: 2})))

		e := p.entities.at(5)
		before := e.version

		p.entityBudget.allocatedSlots = 1 << 60
		require.Error(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 1, arrSize: 2})))
		require.Same(t, e, p.entities.at(5))
		assert.Nil(t, e.MustPropertyValue("m_arr").Any)
		assert.Greater(t, e.version, before)
	})

	t.Run("after an update handler", func(t *testing.T) {
		t.Parallel()

		cls := vecTestClass(t)
		e := newEntity(1, 1, cls)
		c := newVersionChecker(t)
		budget := newEntityBudget()

		update := func(n int) {
			r := newReader(vecUpdate(t, n))
			defer r.release()

			readFields(e, r, &fieldUpdates{}, &budget)
		}

		update(1)

		e.Property(cls.serializer.fields[0].name).OnUpdate(func(PropertyValue) {
			c.read(e)

			budget.allocatedSlots = 1 << 60
		})

		assert.Panics(t, func() { update(100) })
		assert.Equal(t, 1, c.changes, "the handler ran")
		c.read(e)
	})
}

// A switch of the active polymorphic type changes what names resolve to.
func TestVersion_TypeSwitch(t *testing.T) {
	t.Parallel()

	cls, _, _ := polyTestClass(t)
	e := newEntity(1, 1, cls)
	budget := newEntityBudget()

	activate := func(typ uint64) {
		w := &bitWriter{}
		w.fieldPathOp(t, "PlusTwo") // m_pMode
		w.fieldPathOp(t, "FieldPathEncodeFinish")
		w.bits(1, 1)
		w.bits(typ, 6)

		r := newReader(w.buf)
		defer r.release()

		readFields(e, r, &fieldUpdates{}, &budget)
	}

	activate(0)
	require.NotNil(t, e.Property("m_pMode.m_aField"))

	before := e.version

	activate(1)
	require.Nil(t, e.Property("m_pMode.m_aField"))
	assert.Greater(t, e.version, before)
}
