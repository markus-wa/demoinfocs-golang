package cs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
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

// A player is looked up for a uint64 handle value only.
func TestPlayerByHandleProp_Values(t *testing.T) {
	player := new(Player)
	find := func(handle st.Handle) *Player {
		assert.Equal(t, st.Handle(42), handle)

		return player
	}

	assert.Same(t, player, playerByHandleProp(entityWithProperty("m_hOwnerEntity", st.PropertyValue{Any: uint64(42)}), "m_hOwnerEntity", find))
	assert.Nil(t, playerByHandleProp(entityWithProperty("m_hOwnerEntity", st.PropertyValue{Any: uint32(42)}), "m_hOwnerEntity", find))
	assert.Nil(t, playerByHandleProp(entityWithProperty("m_hOwnerEntity", st.PropertyValue{}), "m_hOwnerEntity", find))
	assert.Nil(t, playerByHandleProp(entityWithProperty("m_hOther", st.PropertyValue{Any: uint64(42)}), "m_hOwnerEntity", find))
	assert.Nil(t, playerByHandleProp(nil, "m_hOwnerEntity", find))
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
	a := stfake.NewEntity(1, stfake.P("m_iHealth", int32(100)))
	b := stfake.NewEntity(2, stfake.P("m_iHealth", int32(50)))

	assert.Equal(t, 100, getKept(dip, &ref, a, "m_iHealth", readInt))

	stfake.Set(a, stfake.P("m_iHealth", int32(90)))
	assert.Equal(t, 90, getKept(dip, &ref, a, "m_iHealth", readInt))

	assert.Equal(t, 50, getKept(dip, &ref, b, "m_iHealth", readInt))
	assert.Equal(t, 90, getKept(dip, &ref, a, "m_iHealth", readInt))

	assert.Zero(t, getKept(dip, &ref, nil, "m_iHealth", readInt))
	assert.Zero(t, getKept(dip, &ref, entityWithoutProperty("m_iHealth"), "m_iHealth", readInt))
	assert.Equal(t, []string{"m_iHealth"}, missing)
	assert.Equal(t, 90, getKept(dip, &ref, a, "m_iHealth", readInt))
}

// propRef.handle() reads like PropertyValue.Handle(), false without a value or the property.
func TestPropRef_Handle(t *testing.T) {
	var ref propRef

	h, ok := ref.handle(stfake.NewEntity(1, stfake.P("m_hPawn", uint64(1234567))), "m_hPawn")
	assert.True(t, ok)
	assert.Equal(t, st.Handle(1234567), h)

	_, ok = ref.handle(entityWithProperty("m_hPawn", st.PropertyValue{Any: nil}), "m_hPawn")
	assert.False(t, ok)

	_, ok = ref.handle(entityWithoutProperty("m_hPawn"), "m_hPawn")
	assert.False(t, ok)

	assert.Panics(t, func() { ref.handle(stfake.NewEntity(1, stfake.P("m_hPawn", int32(1))), "m_hPawn") })
}

// propRef.handle() keeps nothing of an entity it read before for one that lacks the property, also when both
// entities have the same stbridge.Version.
func TestPropRef_HandleOfEntityWithoutIt(t *testing.T) {
	var ref propRef

	_, ok := ref.handle(stfake.NewEntity(1, stfake.P("m_hPawn", uint64(1))), "m_hPawn")
	assert.True(t, ok)

	without := stfake.NewEntity(2, stfake.P("m_iOther", int32(0)))

	for range 2 {
		_, ok = ref.handle(without, "m_hPawn")
		assert.False(t, ok)
	}
}

// propRef.handle() reads the value anew after each change of the entity, also when an update handler reads it in the
// middle of an update: before the update reaches the property, and after.
func TestPropRef_HandleAfterChanges(t *testing.T) {
	var ref propRef

	e := stfake.NewEntity(1, stfake.P("m_iA", int32(0)), stfake.P("m_hPawn", uint64(1)), stfake.P("m_iB", int32(0)))

	read := func() st.Handle {
		h, ok := ref.handle(e, "m_hPawn")
		assert.True(t, ok)

		return h
	}

	assert.Equal(t, st.Handle(1), read())

	stfake.Set(e, stfake.P("m_hPawn", uint64(2)))
	assert.Equal(t, st.Handle(2), read())

	var inA, inB st.Handle

	e.Property("m_iA").OnUpdate(func(st.PropertyValue) { inA = read() })
	e.Property("m_iB").OnUpdate(func(st.PropertyValue) { inB = read() })

	stfake.Update(e, stfake.P("m_iA", int32(1)), stfake.P("m_hPawn", uint64(3)), stfake.P("m_iB", int32(1)))
	assert.Equal(t, st.Handle(2), inA, "before the update reaches m_hPawn")
	assert.Equal(t, st.Handle(3), inB, "after")

	stfake.Update(e, stfake.P("m_iA", int32(2)), stfake.P("m_hPawn", uint64(4)))
	assert.Equal(t, st.Handle(3), inA)
	assert.Equal(t, st.Handle(4), read(), "after an update with no handler after m_hPawn")

	other := stfake.NewEntity(2, stfake.P("m_hPawn", uint64(5)))
	h, ok := ref.handle(other, "m_hPawn")
	assert.True(t, ok)
	assert.Equal(t, st.Handle(5), h)
	assert.Equal(t, st.Handle(4), read())
}

// The readers read what their as() reads from the boxed value, also the values they don't read unboxed, and panic
// where it panics.
func TestReadersReadLikeAs(t *testing.T) {
	values := []any{false, true, int32(-5), int32(300), uint32(7), uint64(1 << 40), float32(1.5), [3]float32{1, 2, 3},
		[]float32{4, 5, 6}, "x", []byte("b")}

	for _, v := range values {
		e := stfake.NewEntity(1, stfake.P("m_x", v))

		assertReadsLikeAs(t, e, readInt)
		assertReadsLikeAs(t, e, readUint64)
		assertReadsLikeAs(t, e, readHandle)
		assertReadsLikeAs(t, e, readFloat)
		assertReadsLikeAs(t, e, readBool)
		assertReadsLikeAs(t, e, readR3Vec)
		assertReadsLikeAs(t, e, readString)
	}
}

func assertReadsLikeAs[T any](t *testing.T, e *st.Entity, r reader[T]) {
	t.Helper()

	read := func(f func() T) (v T, panicked bool) {
		defer func() { panicked = recover() != nil }()

		return f(), false
	}

	want, wantPanic := read(func() T { return r.as(e.MustPropertyValue("m_x")) })
	got, gotPanic := read(func() T { return get(nil, e, "m_x", r) })

	assert.Equal(t, wantPanic, gotPanic, "%T of %v", want, e.MustPropertyValue("m_x").Any)
	assert.Equal(t, want, got, "%T of %v", want, e.MustPropertyValue("m_x").Any)
}
