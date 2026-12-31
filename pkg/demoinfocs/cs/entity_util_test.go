package cs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// The invalid handle (e.g. of a dropped weapon's owner) is never a player, so it isn't looked up.
func TestPlayerByHandleProp_InvalidHandle(t *testing.T) {
	entity := entityWithProperty("m_hOwnerEntity", st.PropertyValue{Any: uint64(constants.InvalidEntityHandleSource2)})

	assert.Nil(t, playerByHandleProp(entity, "m_hOwnerEntity", func(st.Handle) *Player {
		t.Error("find must not be called for the invalid handle")

		return nil
	}))
}

func TestGetFloat_Nil(t *testing.T) {
	assert.Zero(t, getFloat(nil, nil, "test"))
}

func TestGetFloatIfExists_Nil(t *testing.T) {
	value, ok := getFloatIfExists(nil, "test")
	assert.Zero(t, value)
	assert.False(t, ok)
}

func TestGetFloatIfExists_Missing(t *testing.T) {
	value, ok := getFloatIfExists(entityWithoutProperty("test"), "test")
	assert.Zero(t, value)
	assert.False(t, ok)
}

func TestGetFloatIfExists_NilValue(t *testing.T) {
	value, ok := getFloatIfExists(entityWithProperty("test", st.PropertyValue{Any: nil}), "test")
	assert.Zero(t, value)
	assert.False(t, ok)
}

func TestGetFloatIfExists_WrongType(t *testing.T) {
	value, ok := getFloatIfExists(entityWithProperty("test", st.PropertyValue{Any: int32(12)}), "test")
	assert.Zero(t, value)
	assert.False(t, ok)
}

func TestGetFloatIfExists(t *testing.T) {
	value, ok := getFloatIfExists(entityWithProperty("test", st.PropertyValue{Any: float32(12.5)}), "test")
	assert.Equal(t, float32(12.5), value)
	assert.True(t, ok)
}

func TestGetInt_Nil(t *testing.T) {
	assert.Zero(t, getInt(nil, nil, "test"))
}

func TestGetString_Nil(t *testing.T) {
	assert.Empty(t, getString(nil, nil, "test"))
}

func TestGetBool_Nil(t *testing.T) {
	assert.Empty(t, getBool(nil, nil, "test"))
}

// A missing property reads as zero and is reported, the parser then warns about it.
func TestGet_Missing(t *testing.T) {
	var missing []string

	dip := demoInfoProviderMock{missingProps: &missing}

	assert.Zero(t, getInt(dip, entityWithoutProperty("m_x"), "m_x"))
	assert.Empty(t, getString(dip, entityWithoutProperty("m_y"), "m_y"))
	assert.Equal(t, []string{"m_x", "m_y"}, missing)

	assert.Zero(t, getInt(nil, entityWithoutProperty("m_x"), "m_x"), "without provider")
}

// A property without a value (yet) reads as zero, it isn't missing.
func TestGet_NilValue(t *testing.T) {
	var missing []string

	dip := demoInfoProviderMock{missingProps: &missing}

	assert.Zero(t, getInt(dip, entityWithProperty("m_x", st.PropertyValue{}), "m_x"))
	assert.Empty(t, getString(dip, entityWithProperty("m_x", st.PropertyValue{}), "m_x"), "not fmt's <nil>")
	assert.Empty(t, missing)
}

// A propRef reads the property of the entity it's given: the kept one's current value, another entity's after a switch.
func TestPropRef(t *testing.T) {
	var (
		missing []string
		ref     propRef
	)

	dip := demoInfoProviderMock{missingProps: &missing}
	health := func(entity *st.Entity) int { return getKept(dip, &ref, entity, "m_iHealth", readInt) }
	a := stfake.NewEntity(1, stfake.P("m_iHealth", nil))
	b := stfake.NewEntity(1, stfake.P("m_iHealth", int32(50)))

	assert.Zero(t, health(a), "no value yet")
	assert.Zero(t, health(a), "no value yet, kept")

	stfake.Set(a, stfake.P("m_iHealth", int32(100)))
	assert.Equal(t, 100, health(a))

	stfake.Leave(a)
	assert.Equal(t, 100, health(a), "left the PVS")

	stfake.Set(a, stfake.P("m_iHealth", int32(90)))
	assert.Equal(t, 90, health(a), "back in the PVS")

	assert.Equal(t, 50, health(b), "another entity with the same ID")
	assert.Equal(t, 90, health(a))
	assert.Zero(t, health(nil))
	assert.Empty(t, missing)

	noHealth := entityWithoutProperty("m_iHealth")
	assert.Zero(t, health(noHealth))
	assert.Zero(t, health(noHealth))
	assert.Equal(t, []string{"m_iHealth", "m_iHealth"}, missing, "every read of a missing property is reported")
	assert.Equal(t, 90, health(a))

	assert.Panics(t, func() { health(entityWithProperty("m_iHealth", st.PropertyValue{Any: uint64(1)})) }, "wrong type")
}

// A handleRef returns what entity.PropertyValue() returns at that moment, after every change of the entity, also when an
// update handler reads it in the middle of an update.
func TestHandleRef(t *testing.T) {
	const name = "m_hPawn"

	var ref handleRef

	e := stfake.NewEntity(1, stfake.P("m_iA", int32(0)), stfake.P(name, nil), stfake.P("m_iB", int32(0)))
	read := func(entity *st.Entity) st.Handle {
		t.Helper()

		var got st.Handle

		for range 2 { // the second read is of the kept handle
			var ok bool

			got, ok = ref.value(entity, name)

			want, exists := entity.PropertyValue(name)
			assert.Equal(t, exists && want.Any != nil, ok)

			if ok {
				assert.Equal(t, want.Handle(), got)
			}
		}

		return got
	}

	assert.Zero(t, read(e), "no value yet")

	stfake.Set(e, stfake.P(name, uint64(1)))
	assert.Equal(t, st.Handle(1), read(e))

	var inA, inB st.Handle

	e.Property("m_iA").OnUpdate(func(st.PropertyValue) { inA = read(e) })
	e.Property("m_iB").OnUpdate(func(st.PropertyValue) { inB = read(e) })

	stfake.Update(e, stfake.P("m_iA", int32(1)), stfake.P(name, uint64(2)), stfake.P("m_iB", int32(1)))
	assert.Equal(t, st.Handle(1), inA, "before the update reaches the handle")
	assert.Equal(t, st.Handle(2), inB, "after")

	stfake.Update(e, stfake.P("m_iA", int32(2)), stfake.P(name, uint64(3)))
	assert.Equal(t, st.Handle(2), inA)
	assert.Equal(t, st.Handle(3), read(e), "changed after the last handler")

	stfake.Leave(e)
	assert.Equal(t, st.Handle(3), read(e), "left the PVS")

	stfake.Update(e, stfake.P(name, uint64(4)))
	assert.Equal(t, st.Handle(4), read(e), "back in the PVS")

	stfake.Set(e, stfake.P(name, nil))
	assert.Zero(t, read(e), "no value anymore")
}

// A handleRef never returns the handle of the entity it read before, also if both entities have the same version.
func TestHandleRef_OtherEntity(t *testing.T) {
	const name = "m_hPawn"

	entity := func(handle any) *st.Entity { return stfake.NewEntity(1, stfake.P(name, handle)) }

	for _, tc := range []struct {
		name  string
		other *st.Entity
		want  st.Handle
		found bool
	}{
		{"another handle", entity(uint64(2)), 2, true},
		{"no value", entity(nil), 0, false},
		{"no property", entityWithProperty("m_hOther", st.PropertyValue{Any: uint64(2)}), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ref handleRef

			first := entity(uint64(1))
			assert.Equal(t, stbridge.Version(first), stbridge.Version(tc.other))

			for range 2 {
				got, ok := ref.value(first, name)
				assert.Equal(t, st.Handle(1), got)
				assert.True(t, ok)

				for range 2 {
					got, ok = ref.value(tc.other, name)
					assert.Equal(t, tc.want, got)
					assert.Equal(t, tc.found, ok)
				}
			}
		})
	}

	t.Run("never set", func(t *testing.T) {
		var ref handleRef

		_, _ = ref.value(entity(uint64(1)), name)

		neverSet := stfake.NewEntity(1)
		for range 2 {
			_, ok := ref.value(neverSet, name)
			assert.False(t, ok)
		}
	})

	t.Run("wrong type", func(t *testing.T) {
		var ref handleRef

		_, _ = ref.value(entity(uint64(1)), name)

		wrong := entity(int32(1))
		for range 2 {
			assert.Panics(t, func() { ref.value(wrong, name) })
		}
	})
}

// The read*() functions read what the conversions of PropertyValue read from the boxed value, also the values they
// can't read unboxed, and panic where those panic.
func TestReadsLikePropertyValue(t *testing.T) {
	for _, v := range []any{false, true, int32(-5), int32(300), uint32(7), uint64(1 << 40), float32(1.5), [3]float32{1, 2, 3},
		[]float32{4, 5, 6}, []float32{4}, "x", []byte("b"), []any{uint64(1)}} {
		e := stfake.NewEntity(1, stfake.P("m_x", v))

		assertReadsLike(t, e, readInt, st.PropertyValue.Int)
		assertReadsLike(t, e, readUint64, st.PropertyValue.Uint64)
		assertReadsLike(t, e, readFloat, st.PropertyValue.Float)
		assertReadsLike(t, e, readBool, st.PropertyValue.Bool)
		assertReadsLike(t, e, readR3Vec, st.PropertyValue.R3Vec)
		assertReadsLike(t, e, readString, st.PropertyValue.String)
	}

	assert.Zero(t, get(nil, stfake.NewEntity(1, stfake.P("m_x", nil)), "m_x", readR3Vec), "no value")
}

func assertReadsLike[T any](t *testing.T, e *st.Entity, read func(*st.Property) (T, bool), as func(st.PropertyValue) T) {
	t.Helper()

	recovered := func(f func() T) (v T, panicked bool) {
		defer func() { panicked = recover() != nil }()

		return f(), false
	}

	value := e.MustPropertyValue("m_x")
	want, wantPanic := recovered(func() T { return as(value) })
	got, gotPanic := recovered(func() T { return get(nil, e, "m_x", read) })

	assert.Equal(t, wantPanic, gotPanic, "%T of %T", want, value.Any)
	assert.Equal(t, want, got, "%T of %T", want, value.Any)
}

// Getters are called for every player on every frame.
//
//nolint:paralleltest // AllocsPerRun
func TestReads_WithoutAllocating(t *testing.T) {
	e := stfake.NewEntity(1, stfake.P("m_int", int32(1000)), stfake.P("m_uint64", uint64(1000)),
		stfake.P("m_float", float32(1.5)), stfake.P("m_vector", [3]float32{1, 2, 3}))

	assert.Zero(t, testing.AllocsPerRun(100, func() {
		getInt(nil, e, "m_int")
		getUint64(nil, e, "m_uint64")
		getFloat(nil, e, "m_float")
		getFloatIfExists(e, "m_float")
		get(nil, e, "m_vector", readR3Vec)
	}))
}
