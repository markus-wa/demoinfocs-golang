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
	health := func(entity *st.Entity) int { return getKept(dip, &ref, entity, "m_iHealth", st.PropertyValue.Int) }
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
