package sendtables

import (
	"fmt"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// callbackMethod is one of the On* methods, reduced to what they have in common.
type callbackMethod struct {
	name     string
	register func(p *parser, e *Entity, f func()) (unregister func())
	fire     func(p *parser, e *Entity)
	// handlers returns how many handlers dispatch goes through.
	handlers func(p *parser, e *Entity) int
}

func updateHandlerCount(_ *parser, e *Entity) (n int) {
	for _, hs := range e.updateHandlers {
		n += len(hs)
	}

	return n + e.handlers.count()
}

// count returns the number of handlers of n and the nodes below.
func (n *handlerNode) count() int {
	if n == nil {
		return 0
	}

	sum := len(n.handlers)
	for _, below := range n.below {
		sum += below.count()
	}

	return sum
}

var callbackMethods = []callbackMethod{
	{
		name: "ServerClass.OnEntityCreated",
		register: func(p *parser, _ *Entity, f func()) func() {
			return p.classesByName[guardTestClass].OnEntityCreated(func(*Entity) { f() })
		},
		fire:     func(p *parser, e *Entity) { syntheticCreate(e, p) },
		handlers: func(p *parser, _ *Entity) int { return len(p.classesByName[guardTestClass].createdHandlers) },
	},
	{
		name:     "Entity.OnCreateFinished",
		register: func(_ *parser, e *Entity, f func()) func() { return e.OnCreateFinished(f) },
		fire:     func(p *parser, e *Entity) { syntheticCreate(e, p) },
		handlers: func(_ *parser, e *Entity) int { return len(e.onCreateFinished) },
	},
	{
		name:     "Entity.OnUpdateFinished",
		register: func(_ *parser, e *Entity, f func()) func() { return e.OnUpdateFinished(f) },
		fire:     func(p *parser, e *Entity) { syntheticSet(e, p, []string{"m_x"}, []any{2}, true, true) },
		handlers: func(_ *parser, e *Entity) int { return len(e.onUpdateFinished) },
	},
	{
		name:     "Entity.OnDestroy",
		register: func(_ *parser, e *Entity, f func()) func() { return e.OnDestroy(f) },
		fire: func(p *parser, e *Entity) {
			e.active = true // so it can be destroyed more than once
			syntheticDestroy(e, p, false)
		},
		handlers: func(_ *parser, e *Entity) int { return len(e.onDestroy) },
	},
	{
		name:     "Entity.OnLeavePVS",
		register: func(_ *parser, e *Entity, f func()) func() { return e.OnLeavePVS(f) },
		fire: func(p *parser, e *Entity) {
			e.inPVS = true // so it can leave more than once
			syntheticLeave(e, p)
		},
		handlers: func(_ *parser, e *Entity) int { return len(e.onLeavePVS) },
	},
	{
		name:     "Entity.OnEnterPVS",
		register: func(_ *parser, e *Entity, f func()) func() { return e.OnEnterPVS(f) },
		fire:     func(_ *parser, e *Entity) { e.fireEnterPVS() },
		handlers: func(_ *parser, e *Entity) int { return len(e.onEnterPVS) },
	},
	{
		name: "Property.OnUpdate",
		register: func(_ *parser, e *Entity, f func()) func() {
			return e.Property("m_x").OnUpdate(func(PropertyValue) { f() })
		},
		fire:     func(_ *parser, e *Entity) { syntheticSet(e, nil, []string{"m_x"}, []any{2}, true, false) },
		handlers: updateHandlerCount,
	},
	{
		name: "Entity.OnPositionUpdate",
		register: func(_ *parser, e *Entity, f func()) func() {
			return e.OnPositionUpdate(func(r3.Vector) { f() })
		},
		fire: func(_ *parser, e *Entity) {
			cellX, _ := e.Property(propCellX).Value().Any.(uint64)

			syntheticSet(e, nil, positionProps[:], []any{cellX, uint64(1), uint64(1), float32(1), float32(1), float32(1)}, false, false)
			syntheticSet(e, nil, []string{propCellX}, []any{cellX + 1}, true, false)
		},
		handlers: updateHandlerCount,
	},
}

func TestUnregister(t *testing.T) {
	t.Parallel()

	for _, m := range callbackMethods {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			p, e := newGuardTestEntity()

			var fired []string

			m.register(p, e, func() { fired = append(fired, "a") })
			unregister := m.register(p, e, func() { fired = append(fired, "b") })
			m.register(p, e, func() { fired = append(fired, "c") })

			m.fire(p, e)
			assert.Equal(t, []string{"a", "b", "c"}, fired)

			unregister()

			fired = nil

			m.fire(p, e)
			assert.Equal(t, []string{"a", "c"}, fired)

			// a second call is a no-op, also for handlers registered in between
			m.register(p, e, func() { fired = append(fired, "d") })
			unregister()

			fired = nil

			m.fire(p, e)
			assert.Equal(t, []string{"a", "c", "d"}, fired)
		})
	}
}

func TestUnregister_LeavesNothingToDispatch(t *testing.T) {
	t.Parallel()

	for _, m := range callbackMethods {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			p, e := newGuardTestEntity()

			m.register(p, e, func() {})

			before := m.handlers(p, e)
			require.Positive(t, before)

			for range 3 {
				m.register(p, e, func() {})()
			}

			assert.Equal(t, before, m.handlers(p, e))
		})
	}
}

func TestUnregister_DuringDispatch(t *testing.T) {
	t.Parallel()

	for _, m := range callbackMethods {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			p, e := newGuardTestEntity()

			var (
				fired                             []string
				unregisterEarlier, unregisterSelf func()
				unregisterLater                   func()
			)

			unregisterEarlier = m.register(p, e, func() { fired = append(fired, "earlier") })
			unregisterSelf = m.register(p, e, func() {
				fired = append(fired, "self")

				unregisterEarlier()
				unregisterSelf()
				unregisterLater()
			})
			unregisterLater = m.register(p, e, func() { fired = append(fired, "later") })
			m.register(p, e, func() { fired = append(fired, "last") })

			m.fire(p, e)
			assert.Equal(t, []string{"earlier", "self", "last"}, fired)

			fired = nil

			m.fire(p, e)
			assert.Equal(t, []string{"last"}, fired)
		})
	}
}

// A type switch of a polymorphic pointer re-resolves all update handlers, that must not bring back unregistered ones.
func TestUnregister_OnUpdate_PolyTypeSwitch(t *testing.T) {
	t.Parallel()

	cls, modeA, modeB := polyTestClass(t)

	e := newEntity(1, 1, cls)
	e.polySerializers[0] = modeA

	var fired []string

	unregister := e.Property("m_pMode.m_aField").OnUpdate(func(PropertyValue) { fired = append(fired, "unregistered") })
	e.Property("m_pMode.m_aField").OnUpdate(func(PropertyValue) { fired = append(fired, "kept") })

	unregister()

	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeB})
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})

	e.state.set(polySubPath(), int32(1))
	e.dispatchUpdate(polySubPath())
	assert.Equal(t, []string{"kept"}, fired)

	assert.Equal(t, 1, e.handlers.count())
}

// A re-entry compares each handler's value from before with the one after, by the handler's position in handlerLog:
// unregistering must not shift the remaining handlers, also not between the two reads.
func TestUnregister_OnUpdate_PVSReentry(t *testing.T) {
	t.Parallel()

	p, log := pvsTestParser(t)

	pvsPacket(t, p, log, entityOp{index: 5, serial: 1, arrSize: 2})

	e := p.entities.at(5)

	var fired []string

	onUpdate := func(name string) (unregister func()) {
		return e.Property("m_arr").OnUpdate(func(v PropertyValue) {
			fired = append(fired, fmt.Sprintf("%s=%d", name, len(v.Array())))
		})
	}

	unregisterBefore := onUpdate("unregistered before")
	onUpdate("a")
	unregisterDuring := onUpdate("unregistered during")
	onUpdate("b")

	unregisterBefore()

	// entity handlers run between the two reads
	p.OnEntity(func(_ *Entity, op stbridge.EntityOp) error {
		if op&stbridge.EntityOpEntered != 0 {
			unregisterDuring()
		}

		return nil
	})

	pvsPacket(t, p, log, entityOp{index: 5, leave: true})
	assert.Empty(t, fired)

	pvsPacket(t, p, log, entityOp{index: 5, serial: 1, arrSize: 3})
	require.Same(t, e, p.entities.at(5))
	assert.Equal(t, []string{"a=3", "b=3"}, fired)

	fired = nil

	// unchanged values don't fire
	pvsPacket(t, p, log, entityOp{index: 5, leave: true})
	pvsPacket(t, p, log, entityOp{index: 5, serial: 1, arrSize: 3})
	assert.Empty(t, fired)

	pvsPacket(t, p, log, entityOp{index: 5, update: true, arrSize: 4})
	assert.Equal(t, []string{"a=4", "b=4"}, fired)
}
