package sendtables

import (
	"strings"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// positionValues are values of the positionProps for the position (x, y, z), for coordinates in [0, 512).
func positionValues(x, y, z float32) []any {
	return []any{uint64(32), uint64(32), uint64(32), x, y, z}
}

func setStatePosition(t *testing.T, e *Entity, x, y, z float32) {
	t.Helper()

	for i, v := range positionValues(x, y, z) {
		fp := e.fieldPathFor(positionProps[i])
		require.NotNil(t, fp)
		e.state.set(fp, v)
	}
}

// polyBodyEntity returns an entity whose CBodyComponent is polymorphic: body has the positionProps,
// shifted has them too but in other fields, other has none of them. No type is active yet.
func polyBodyEntity(t *testing.T) (e *Entity, body, shifted, other *serializer) {
	t.Helper()

	body = newSerializer("CBody", 0)
	shifted = newSerializer("CShifted", 0)
	other = newSerializer("COther", 0)

	shifted.addField(simpleField("m_first", ""))
	other.addField(simpleField("m_other", ""))

	for _, name := range positionProps {
		body.addField(simpleField(strings.TrimPrefix(name, "CBodyComponent."), ""))
		shifted.addField(simpleField(strings.TrimPrefix(name, "CBodyComponent."), ""))
	}

	polyField := &field{
		varName:    "CBodyComponent",
		name:       "CBodyComponent",
		varType:    "CBodyComponent*",
		serializer: body,
		polyTypes:  []*serializer{body, shifted, other},
	}
	polyField.setModel(fieldModelFixedTable)

	ent := newSerializer("CEnt", 0)
	ent.addField(polyField)

	cls := &ServerClass{
		name:        "CEnt",
		serializer:  ent,
		polyCount:   1,
		fpNameCache: &fpNameTreeCache{},
		fpFlatCache: make(map[uint64]string),
	}

	return newEntity(1, 1, cls), body, shifted, other
}

// Position() follows the active polymorphic type: no position while the type lacks one of the properties (also if
// it had them before), and the properties' values at their field paths under the type that's active now.
func TestPosition_AcrossTypeSwitch(t *testing.T) {
	t.Parallel()

	e, body, shifted, other := polyBodyEntity(t)

	assert.Zero(t, e.Position(), "the properties don't exist yet")

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: body})
	assert.Zero(t, e.Position(), "the properties have no values yet")

	setStatePosition(t, e, 1, 2, 3)
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, e.Position())

	setStatePosition(t, e, 4, 5, 6)
	assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, e.Position())

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: other})
	assert.Zero(t, e.Position())

	e.OnPositionUpdate(func(r3.Vector) {})
	assert.Empty(t, e.handlerLog, "there are no properties to register the handler on")

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: body})
	assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, e.Position())

	// without a type in between that lacks the properties
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: shifted})
	setStatePosition(t, e, 7, 8, 9)
	assert.Equal(t, r3.Vector{X: 7, Y: 8, Z: 9}, e.Position())

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: nil})
	assert.Zero(t, e.Position())
}

// A re-entry resets the active polymorphic types: no position until the type is sent anew,
// though the state already has values where the properties were.
func TestPosition_AcrossPolymorphicReentry(t *testing.T) {
	t.Parallel()

	e, body, _, _ := polyBodyEntity(t)

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: body})
	setStatePosition(t, e, 1, 2, 3)
	require.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, e.Position())

	fps := make([]*fieldPath, len(positionProps))
	for i, name := range positionProps {
		fps[i] = e.fieldPathFor(name)
	}

	budget := newEntityBudget()

	e.reenter(&decodedPackets{}, &decodedEntity{}, &decodedCreate{}, &budget)

	for i, v := range positionValues(4, 5, 6) {
		e.state.set(fps[i], v)
	}

	assert.Zero(t, e.Position())

	e.OnPositionUpdate(func(r3.Vector) {})
	assert.Empty(t, e.handlerLog, "there are no properties to register the handler on")

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: body})
	assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, e.Position())
}

// An entity keeps its position while it's out of the PVS and reads its new state after the re-entry.
// A new entity at the same index has its own.
func TestPosition_AcrossPVSAndRecreation(t *testing.T) {
	t.Parallel()

	p, log := pvsTestParser(t)

	for _, name := range positionProps {
		p.classesById[0].serializer.addField(simpleField(name, ""))
	}

	pvsPacket(t, p, log, entityOp{index: 5, serial: 1})

	e := p.entities.at(5)
	setStatePosition(t, e, 1, 2, 3)
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, e.Position())

	pvsPacket(t, p, log, entityOp{index: 5, leave: true})
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, e.Position())

	pvsPacket(t, p, log, entityOp{index: 5, serial: 1})
	require.Same(t, e, p.entities.at(5))
	assert.Zero(t, e.Position(), "the state is read anew, without a position")

	setStatePosition(t, e, 4, 5, 6)
	assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, e.Position())

	pvsPacket(t, p, log, entityOp{index: 5, serial: 2})

	recreated := p.entities.at(5)
	require.NotSame(t, e, recreated)
	assert.Zero(t, recreated.Position())

	setStatePosition(t, recreated, 7, 8, 9)
	assert.Equal(t, r3.Vector{X: 7, Y: 8, Z: 9}, recreated.Position())
	assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, e.Position())
}

// Entities whose class lacks one or all of the properties (e.g. controllers) have no position.
func TestPosition_WithoutProperties(t *testing.T) {
	t.Parallel()

	for _, names := range [][]string{nil, positionProps[:5]} {
		c := newSyntheticClass(0, "CEnt")
		for _, name := range names {
			c.addSyntheticField(name, false)
		}

		e := newEntity(1, 1, c)

		for range 2 {
			assert.Zero(t, e.Position())
		}

		e.OnPositionUpdate(func(r3.Vector) { t.Error("position update of an entity without a position") })
		assert.Empty(t, e.handlerLog)
	}
}

// There's no position while any value is missing. With all values, one of an unexpected type panics,
// as PropertyValue.Uint64() does.
func TestPosition_ValueOfAnotherType(t *testing.T) {
	t.Parallel()

	e := newSyntheticEntity(nil, "CEnt", 1, 1, positionProps[:3], []any{uint32(1), uint64(1), uint64(1)})
	assert.Zero(t, e.Position())

	syntheticSet(e, nil, positionProps[3:], []any{float32(1), float32(1), float32(1)}, false, false)

	for range 2 {
		assert.Panics(t, func() { e.Position() })
	}

	syntheticSet(e, nil, positionProps[:], positionValues(1, 2, 3), false, false)
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, e.Position())
}

//nolint:paralleltest // AllocsPerRun
func TestPosition_WithoutAllocating(t *testing.T) {
	e := newSyntheticEntity(nil, "CEnt", 1, 1, positionProps[:], positionValues(1, 2, 3))

	assert.Zero(t, testing.AllocsPerRun(100, func() { e.Position() }))
}

func BenchmarkPosition(b *testing.B) {
	b.Run("found", func(b *testing.B) {
		e := newSyntheticEntity(nil, "CBench", 1, 1, positionProps[:], positionValues(1, 2, 3))

		b.ReportAllocs()

		for b.Loop() {
			e.Position()
		}
	})

	b.Run("none", func(b *testing.B) {
		e := newEntity(1, 1, newSyntheticClass(0, "CBench"))

		b.ReportAllocs()

		for b.Loop() {
			e.Position()
		}
	})
}
