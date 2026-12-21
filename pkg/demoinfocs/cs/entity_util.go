package cs

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// get returns as(value) of the entity's property, the zero value if the entity is nil, the property has no value
// or the entity doesn't have it. A missing property is reported to dip (if set), it may have been renamed in a
// game update or be newer than the demo.
// Use getBoolIfExists / getFloatIfExists for properties that are absent by design.
func get[T any](dip demoInfoProvider, entity *st.Entity, propName string, as func(st.PropertyValue) T) T {
	var zero T

	if entity == nil {
		return zero
	}

	value, ok := entity.PropertyValue(propName)
	if !ok {
		if dip != nil { // nil e.g. for a hostage built without a provider in tests
			dip.PropertyMissing(entity, propName)
		}

		return zero
	}

	if value.Any == nil {
		return zero
	}

	return as(value)
}

// getArrayLen returns the length of the array property propName, -1 if the entity lacks it or it has no value.
// Unlike get() with PropertyValue.Array it doesn't copy the array.
func getArrayLen(dip demoInfoProvider, entity *st.Entity, propName string) int {
	if entity == nil {
		return -1
	}

	n, found := stbridge.ArrayLen(entity, propName)
	if !found {
		if dip != nil {
			dip.PropertyMissing(entity, propName)
		}

		return -1
	}

	return n
}

func getInt(dip demoInfoProvider, entity *st.Entity, propName string) int {
	return get(dip, entity, propName, st.PropertyValue.Int)
}

func getUint64(dip demoInfoProvider, entity *st.Entity, propName string) uint64 {
	return get(dip, entity, propName, st.PropertyValue.Uint64)
}

func getHandle(dip demoInfoProvider, entity *st.Entity, propName string) st.Handle {
	return get(dip, entity, propName, st.PropertyValue.Handle)
}

func getFloat(dip demoInfoProvider, entity *st.Entity, propName string) float32 {
	return get(dip, entity, propName, st.PropertyValue.Float)
}

func getFloatIfExists(entity *st.Entity, propName string) (float32, bool) {
	if entity == nil {
		return 0, false
	}

	value, ok := entity.PropertyValue(propName)
	if !ok || value.Any == nil {
		return 0, false
	}

	floatVal, ok := value.Any.(float32)
	if !ok {
		return 0, false
	}

	return floatVal, true
}

func getString(dip demoInfoProvider, entity *st.Entity, propName string) string {
	return get(dip, entity, propName, st.PropertyValue.String)
}

func getBool(dip demoInfoProvider, entity *st.Entity, propName string) bool {
	return get(dip, entity, propName, st.PropertyValue.Bool)
}

// getBoolIfExists returns false if the entity is nil or doesn't have the property (with a value).
func getBoolIfExists(entity *st.Entity, propName string) bool {
	if entity == nil {
		return false
	}

	value, ok := entity.PropertyValue(propName)
	if !ok {
		return false
	}

	b, _ := value.Any.(bool)

	return b
}

// playerByHandleProp returns the player that find returns for the entity handle in the entity's prop,
// nil if the entity is nil, the prop is missing or has no value, or the handle is invalid (e.g. dropped weapons).
func playerByHandleProp(entity *st.Entity, prop string, find func(handle st.Handle) *Player) *Player {
	if entity == nil {
		return nil
	}

	val, ok := entity.PropertyValue(prop)
	if !ok {
		return nil
	}

	handle, ok := val.Any.(uint64)
	if !ok || handle == constants.InvalidEntityHandleSource2 {
		return nil
	}

	return find(st.Handle(handle))
}
