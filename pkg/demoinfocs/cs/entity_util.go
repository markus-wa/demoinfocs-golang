package cs

import (
	"math"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// get returns what read returns for the entity's property, the zero value if the entity is nil, the
// property has no value or the entity doesn't have it. A missing property is reported to dip (if set), it may have
// been renamed in a game update or be newer than the demo.
// Use getBoolIfExists / getFloatIfExists for properties that are absent by design.
func get[T any](dip demoInfoProvider, entity *st.Entity, propName string, read func(*st.Property) (T, bool)) T {
	var ref propRef

	return getKept(dip, &ref, entity, propName, read)
}

// getKept is get() reading the property through ref.
func getKept[T any](
	dip demoInfoProvider, ref *propRef, entity *st.Entity, propName string, read func(*st.Property) (T, bool),
) T {
	var zero T

	if entity == nil {
		return zero
	}

	if prop := ref.property(entity, propName); prop != nil {
		if v, ok := read(prop); ok {
			return v
		}
	}

	// A kept property has no value, only a lookup tells whether it's missing.
	if entity.Property(propName) == nil && dip != nil { // nil e.g. for a hostage built without a provider in tests
		dip.PropertyMissing(entity, propName)
	}

	return zero
}

// valueAs returns as(value) of prop, false if it has no value.
// The read*() functions use it for the values they don't read unboxed, it panics if as doesn't take their type.
func valueAs[T any](prop *st.Property, as func(st.PropertyValue) T) (T, bool) {
	value := prop.Value()
	if value.Any == nil {
		var zero T

		return zero, false
	}

	return as(value), true
}

func readInt(prop *st.Property) (int, bool) {
	if bits, ok := stbridge.Number(prop, stbridge.NumberInt32); ok {
		return int(int32(bits)), true
	}

	return valueAs(prop, st.PropertyValue.Int)
}

func readUint64(prop *st.Property) (uint64, bool) {
	if bits, ok := stbridge.Number(prop, stbridge.NumberUint64); ok {
		return bits, true
	}

	return valueAs(prop, st.PropertyValue.Uint64)
}

func readFloat(prop *st.Property) (float32, bool) {
	if bits, ok := stbridge.Number(prop, stbridge.NumberFloat32); ok {
		return math.Float32frombits(uint32(bits)), true
	}

	return valueAs(prop, st.PropertyValue.Float)
}

func readBool(prop *st.Property) (bool, bool) {
	if bits, ok := stbridge.Number(prop, stbridge.NumberBool); ok {
		return bits != 0, true
	}

	return valueAs(prop, st.PropertyValue.Bool)
}

func readR3Vec(prop *st.Property) (r3.Vector, bool) {
	if v, ok := stbridge.Vector(prop); ok {
		return r3.Vector{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}, true
	}

	return valueAs(prop, st.PropertyValue.R3Vec)
}

func readString(prop *st.Property) (string, bool) {
	return valueAs(prop, st.PropertyValue.String)
}

// propRef keeps the property last read through it, so reading it again from the same entity doesn't look its name up.
// The zero value is ready to use. Like the entity reads, it isn't safe for concurrent use.
type propRef struct {
	entity *st.Entity
	prop   *st.Property // nil if the entity lacked it, it's looked up again then
}

// property is entity.Property(name), name must be the same on every call.
// It also returns the kept property while its name doesn't resolve under the entity's active polymorphic types,
// it has no value then.
func (r *propRef) property(entity *st.Entity, name string) *st.Property {
	if r.entity != entity || r.prop == nil {
		r.entity, r.prop = entity, entity.Property(name)
	}

	return r.prop
}

// handleRef is a propRef for a handle property that also keeps the handle: it's read again only after the entity
// changed. The zero value is ready to use. Like propRef, it isn't safe for concurrent use.
type handleRef struct {
	prop    propRef
	version uint64 // stbridge.Version of prop.entity when handle was read, 0 if none is kept
	handle  st.Handle
}

// value returns the entity's handle property name, false if the entity lacks it or it has no value.
// name must be the same on every call.
func (r *handleRef) value(entity *st.Entity, name string) (st.Handle, bool) {
	version := stbridge.Version(entity)
	if r.prop.entity == entity && r.version == version {
		return r.handle, true
	}

	r.version = 0

	prop := r.prop.property(entity, name)
	if prop == nil {
		return 0, false
	}

	handle, ok := readUint64(prop)
	if !ok {
		return 0, false
	}

	r.handle = st.Handle(handle)
	r.version = version

	return r.handle, true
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
	return get(dip, entity, propName, readInt)
}

func getUint64(dip demoInfoProvider, entity *st.Entity, propName string) uint64 {
	return get(dip, entity, propName, readUint64)
}

func getHandle(dip demoInfoProvider, entity *st.Entity, propName string) st.Handle {
	return st.Handle(getUint64(dip, entity, propName))
}

func getFloat(dip demoInfoProvider, entity *st.Entity, propName string) float32 {
	return get(dip, entity, propName, readFloat)
}

func getFloatIfExists(entity *st.Entity, propName string) (float32, bool) {
	var ref propRef

	return getFloatIfExistsKept(&ref, entity, propName)
}

// getFloatIfExistsKept is getFloatIfExists() reading the property through ref.
func getFloatIfExistsKept(ref *propRef, entity *st.Entity, propName string) (float32, bool) {
	if entity == nil {
		return 0, false
	}

	prop := ref.property(entity, propName)
	if prop == nil {
		return 0, false
	}

	bits, ok := stbridge.Number(prop, stbridge.NumberFloat32)

	return math.Float32frombits(uint32(bits)), ok
}

func getString(dip demoInfoProvider, entity *st.Entity, propName string) string {
	return get(dip, entity, propName, readString)
}

func getBool(dip demoInfoProvider, entity *st.Entity, propName string) bool {
	return get(dip, entity, propName, readBool)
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
