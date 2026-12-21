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
	var ref propRef

	return getKept(dip, &ref, entity, propName, as)
}

// getKept is get() reading the property through ref.
func getKept[T any](dip demoInfoProvider, ref *propRef, entity *st.Entity, propName string, as func(st.PropertyValue) T) T {
	var zero T

	if entity == nil {
		return zero
	}

	value, ok := ref.value(entity, propName)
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

// propRef keeps the property of an entity that was last read through it, so reading the property again doesn't look
// its name up. The zero value is ready to use. Like the entity reads, it isn't safe for concurrent use.
type propRef struct {
	entity *st.Entity
	prop   *st.Property
}

// property is entity.Property(name), name must be the same as on the previous call for the same entity.
func (r *propRef) property(entity *st.Entity, name string) *st.Property {
	if r.entity != entity || r.prop == nil {
		r.entity, r.prop = entity, entity.Property(name)
	}

	return r.prop
}

// value is entity.PropertyValue(name), see property().
func (r *propRef) value(entity *st.Entity, name string) (st.PropertyValue, bool) {
	prop := r.property(entity, name)
	if prop == nil {
		return st.PropertyValue{}, false
	}

	// A kept property reads no value once its name doesn't resolve anymore under the entity's active polymorphic
	// types, see Property.Value().
	v := prop.Value()
	if v.Any == nil && entity.Property(name) == nil {
		r.prop = nil

		return v, false
	}

	return v, true
}

// handle returns the value of the entity's handle property name, false if the entity lacks it or it has no value.
// See property(). Unlike value() it doesn't box the value.
func (r *propRef) handle(entity *st.Entity, name string) (st.Handle, bool) {
	prop := r.property(entity, name)
	if prop == nil {
		return 0, false
	}

	h, ok := stbridge.Uint64(prop)

	return st.Handle(h), ok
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
