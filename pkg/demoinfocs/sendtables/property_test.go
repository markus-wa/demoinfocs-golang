package sendtables

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// A held *Property follows the entity's updates, and Entity.Property() hands out the same handle again.
func TestPropertyValueHeld(t *testing.T) {
	t.Parallel()

	e := newSyntheticEntity(nil, "CTest", 1, 1,
		[]string{"m_iHealth", "m_pSvc.m_flX", "m_pSvc.m_flY"},
		[]any{int32(100), float32(1.5), nil})

	hp := e.Property("m_iHealth")
	x := e.Property("m_pSvc.m_flX")
	y := e.Property("m_pSvc.m_flY")

	assert.Equal(t, int32(100), hp.Value().Any)
	assert.Equal(t, float32(1.5), x.Value().Any)
	assert.Nil(t, y.Value().Any, "a property without a value")

	syntheticSet(e, nil, []string{"m_iHealth", "m_pSvc.m_flY"}, []any{int32(37), float32(2)}, false, false)

	assert.Equal(t, int32(37), hp.Value().Any)
	assert.Equal(t, float32(1.5), x.Value().Any)
	assert.Equal(t, float32(2), y.Value().Any)

	assert.Same(t, hp, e.Property("m_iHealth"))
	assert.Equal(t, hp.Value(), e.MustPropertyValue("m_iHealth"))
}

// Entity.Property() hands out the same handle for equal names however the caller built them, also when more names
// share a set of Entity.recentProps than it keeps, and it finds no property for a name the entity lacks.
func TestPropertySameHandleForEqualNames(t *testing.T) {
	t.Parallel()

	names := make([]string, 200)
	values := make([]any, len(names))

	for i := range names {
		names[i] = fmt.Sprintf("m_pSvc.m_iField%d", i)
		values[i] = int32(i)
	}

	e := newSyntheticEntity(nil, "CTest", 1, 1, names, values)

	props := make([]*Property, len(names))
	for i, name := range names {
		props[i] = e.Property(name)
		require.NotNil(t, props[i], name)
	}

	for range 2 {
		for i, name := range names {
			assert.Same(t, props[i], e.Property(name))
			assert.Same(t, props[i], e.Property(strings.Clone(name)))
			assert.Equal(t, int32(i), e.MustPropertyValue(name).Any)
			assert.Nil(t, e.Property(name+"x"))
		}
	}
}

// assertHeldReadsLikeLookup asserts that the held property p reads want, which is what a lookup of its
// name on e reads right now: the same value, or none while the name doesn't resolve.
func assertHeldReadsLikeLookup(t *testing.T, e *Entity, p *Property, want any) {
	t.Helper()

	assert.Equal(t, want, p.Value().Any)

	if fresh, ok := e.PropertyValue(p.Name()); ok {
		assert.Equal(t, fresh.Any, p.Value().Any)
	} else {
		assert.Nil(t, p.Value().Any, "the name doesn't resolve, the held property has no value")
	}
}

// A *Property held across changes of the entity's active polymorphic type (which clear the entity's
// name caches) reads what a fresh lookup reads: the value under the type active now, none while its
// name doesn't resolve, and the value again once its type is active again.
func TestPropertyValueAcrossTypeSwitch(t *testing.T) {
	t.Parallel()

	cls, modeA, modeB := polyTestClass(t)

	e := newEntity(1, 1, cls)
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})

	health := newFieldPath()
	health.path[0] = 0 // m_iHealth
	e.state.set(health, int32(100))
	e.state.set(polySubPath(), int32(5))

	hp := e.Property("m_iHealth")
	a := e.Property("m_pMode.m_aField")
	require.NotNil(t, a)

	assertHeldReadsLikeLookup(t, e, hp, int32(100))
	assertHeldReadsLikeLookup(t, e, a, int32(5))

	// Mode B: m_aField doesn't resolve any more, the sub-field slot is m_bField now
	// (the stale state under mode B's layout, see TestPolyFieldPaths).
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeB})

	assert.Nil(t, e.Property("m_pMode.m_aField"))
	assertHeldReadsLikeLookup(t, e, a, nil)
	assertHeldReadsLikeLookup(t, e, hp, int32(100))

	b := e.Property("m_pMode.m_bField")
	require.NotNil(t, b)
	assertHeldReadsLikeLookup(t, e, b, int32(5))

	e.state.set(polySubPath(), int32(7))
	assertHeldReadsLikeLookup(t, e, b, int32(7))

	// Back to mode A: the held property of mode A resolves again, the one of mode B doesn't.
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})

	assertHeldReadsLikeLookup(t, e, a, int32(7))
	assertHeldReadsLikeLookup(t, e, b, nil)
	assertHeldReadsLikeLookup(t, e, hp, int32(100))

	// The same type again is no change.
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})

	assertHeldReadsLikeLookup(t, e, a, int32(7))
}

// A re-entry resets the active polymorphic types (see TestPVS_ReentryResetsPolymorphicTypes):
// a held *Property has no value until its type is active again, then reads the new state.
//
// The new state is written before the type is active again: a handle that kept its old path
// across the re-entry would read it too early (the re-entry itself must invalidate the path,
// not only the type switch that follows).
func TestPropertyValueAcrossReentry(t *testing.T) {
	t.Parallel()

	cls, modeA, _ := polyTestClass(t)

	e := newEntity(1, 1, cls)
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})
	e.state.set(polySubPath(), int32(5))

	a := e.Property("m_pMode.m_aField")
	require.NotNil(t, a)
	assertHeldReadsLikeLookup(t, e, a, int32(5))

	budget := newEntityBudget()

	e.reenter(&decodedPackets{}, &decodedEntity{}, &decodedCreate{}, &budget)

	assert.Nil(t, e.polySerializers[0])

	// the new state arrives at the sub-field's slot while no type is active: the name doesn't
	// resolve, so the held handle has no value, whatever its old path would read there
	e.state.set(polySubPath(), int32(9))

	assertHeldReadsLikeLookup(t, e, a, nil)

	// the type is sent anew: the handle resolves again and reads the new state
	e.applyPolyUpdate(&polyUpdate{id: 0, ser: modeA})

	assertHeldReadsLikeLookup(t, e, a, int32(9))
}

// BenchmarkPropertyValue reads one of an entity's 50 properties: through a held *Property (Value),
// and by name (Entity.PropertyValue) for comparison.
func BenchmarkPropertyValue(b *testing.B) {
	const n = 50

	names := make([]string, n)
	values := make([]any, n)

	for i := range n {
		names[i] = fmt.Sprintf("m_pServices.m_prop%02d", i)
		values[i] = int32(i)
	}

	e := newSyntheticEntity(nil, "CBench", 1, 1, names, values)
	name := names[n/2]

	var sink PropertyValue

	b.Run("held", func(b *testing.B) {
		p := e.Property(name)

		for b.Loop() {
			sink = p.Value()
		}
	})

	b.Run("by-name", func(b *testing.B) {
		for b.Loop() {
			sink, _ = e.PropertyValue(name)
		}
	})

	if sink.Any != int32(n/2) {
		b.Fatalf("read %v, want %d", sink.Any, n/2)
	}
}

// bind converts the property value to each value type's Go type.
func TestBind(t *testing.T) {
	t.Parallel()

	names := []string{"m_int", "m_bool", "m_float", "m_string", "m_vec"}
	e := newSyntheticEntity(nil, "CTest", 1, 1, names, []any{int32(0), false, float32(0), "", [3]float32{}})

	var (
		i   int
		b   bool
		f   float32
		f64 float64
		s   string
		vec r3.Vector
	)

	e.bindProperty("m_int", &i, stbridge.ValTypeInt)
	e.bindProperty("m_bool", &b, stbridge.ValTypeBoolInt)
	e.bindProperty("m_float", &f, stbridge.ValTypeFloat32)
	e.bindProperty("m_float", &f64, stbridge.ValTypeFloat64)
	e.bindProperty("m_string", &s, stbridge.ValTypeString)
	e.bindProperty("m_vec", &vec, stbridge.ValTypeVector)

	syntheticSet(e, nil, names, []any{int32(5), true, float32(2.5), "x", [3]float32{1, 2, 3}}, true, false)

	assert.Equal(t, 5, i)
	assert.True(t, b)
	assert.Equal(t, float32(2.5), f)
	assert.Equal(t, 2.5, f64)
	assert.Equal(t, "x", s)
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, vec)
}

// Update handlers fire for exactly the updated properties they're registered on,
// also for field indexes beyond 63 and for handlers registered after earlier updates.
func TestOnUpdateFiresForHandledFieldsOnly(t *testing.T) {
	t.Parallel()

	names := make([]string, 130)
	values := make([]any, len(names))

	for i := range names {
		names[i] = fmt.Sprintf("m_f%03d", i)
		values[i] = int32(i)
	}

	e := newSyntheticEntity(nil, "CTest", 1, 1, names, values)

	var fired []string

	onUpdate := func(name string) {
		e.Property(name).OnUpdate(func(v PropertyValue) {
			fired = append(fired, fmt.Sprintf("%s=%d", name, v.Int()))
		})
	}

	onUpdate("m_f001")
	onUpdate("m_f065")
	onUpdate("m_f129")

	syntheticSet(e, nil, names, values, true, false)

	assert.Equal(t, []string{"m_f001=1", "m_f065=65", "m_f129=129"}, fired)

	fired = nil

	onUpdate("m_f100")

	syntheticSet(e, nil, names, values, true, false)

	assert.Equal(t, []string{"m_f001=1", "m_f065=65", "m_f100=100", "m_f129=129"}, fired)
}

// Each update handler of an array gets its own copy, so one that writes to it doesn't change what the next one gets.
func TestProperty_OnUpdateArrayIsEachHandlersOwn(t *testing.T) {
	t.Parallel()

	e := newSyntheticEntity(nil, "CTest", 1, 1, []string{"m_arr"}, []any{[]any{uint64(1), uint64(2)}})

	var got [][]any

	for range 2 {
		e.Property("m_arr").OnUpdate(func(v PropertyValue) {
			arr := v.Array()
			got = append(got, append([]any(nil), arr...))
			arr[0] = "x"
		})
	}

	syntheticSet(e, nil, []string{"m_arr"}, []any{[]any{uint64(3), uint64(4)}}, true, false)

	assert.Equal(t, [][]any{{uint64(3), uint64(4)}, {uint64(3), uint64(4)}}, got)
}

// Position() reads position values of another type than the usual ones as their boxed values: no position while any
// value is missing, otherwise the type assertion panics, as PropertyValue.Uint64() does.
func TestPosition_ValueOfAnotherType(t *testing.T) {
	t.Parallel()

	e := newSyntheticEntity(nil, "CEnt", 1, 1, positionProps[:3], []any{uint32(1), uint64(1), uint64(1)})
	assert.Equal(t, r3.Vector{}, e.Position())

	syntheticSet(e, nil, positionProps[3:], []any{float32(1), float32(1), float32(1)}, false, false)
	assert.Panics(t, func() { e.Position() })
}
