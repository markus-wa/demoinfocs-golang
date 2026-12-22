package cs

import (
	"math"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// get returns the value of the entity's property read by r, the zero value if the entity is nil, the property has
// no value or the entity doesn't have it. A missing property is reported to dip (if set), it may have been renamed in
// a game update or be newer than the demo.
// Use getBoolIfExists / getFloatIfExists for properties that are absent by design.
func get[T any](dip demoInfoProvider, entity *st.Entity, propName string, r reader[T]) T {
	var ref propRef

	return getKept(dip, &ref, entity, propName, r)
}

// getKept is get() reading the property through ref.
func getKept[T any](dip demoInfoProvider, ref *propRef, entity *st.Entity, propName string, r reader[T]) T {
	var zero T

	if entity == nil {
		return zero
	}

	if prop := ref.property(entity, propName); prop != nil && r.unboxed != nil {
		if v, ok := r.unboxed(prop); ok {
			return v
		}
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

	return r.as(value)
}

// reader reads a property's value as T: as converts the value, unboxed (if set) reads the values it can
// without boxing them, it returns what as would.
type reader[T any] struct {
	unboxed func(prop *st.Property) (T, bool)
	as      func(st.PropertyValue) T
}

// The readers of the get*() functions.
var (
	readInt = reader[int]{
		unboxed: func(prop *st.Property) (int, bool) {
			bits, ok := stbridge.Number(prop, stbridge.NumberInt32)

			return int(int32(bits)), ok
		},
		as: st.PropertyValue.Int,
	}
	readUint64 = reader[uint64]{
		unboxed: func(prop *st.Property) (uint64, bool) { return stbridge.Number(prop, stbridge.NumberUint64) },
		as:      st.PropertyValue.Uint64,
	}
	readHandle = reader[st.Handle]{
		unboxed: func(prop *st.Property) (st.Handle, bool) {
			bits, ok := stbridge.Number(prop, stbridge.NumberUint64)

			return st.Handle(bits), ok
		},
		as: st.PropertyValue.Handle,
	}
	readFloat = reader[float32]{
		unboxed: func(prop *st.Property) (float32, bool) {
			bits, ok := stbridge.Number(prop, stbridge.NumberFloat32)

			return math.Float32frombits(uint32(bits)), ok
		},
		as: st.PropertyValue.Float,
	}
	readBool = reader[bool]{
		unboxed: func(prop *st.Property) (bool, bool) {
			bits, ok := stbridge.Number(prop, stbridge.NumberBool)

			return bits != 0, ok
		},
		as: st.PropertyValue.Bool,
	}
	readR3Vec = reader[r3.Vector]{
		unboxed: func(prop *st.Property) (r3.Vector, bool) {
			v, ok := stbridge.Vector(prop)

			return r3.Vector{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}, ok
		},
		as: st.PropertyValue.R3Vec,
	}
	// readString doesn't format a string, which PropertyValue.String() would copy. Other values aren't boxed.
	readString = reader[string]{
		as: func(v st.PropertyValue) string {
			if s, ok := v.Any.(string); ok {
				return s
			}

			return v.String()
		},
	}
)

// propRef keeps the property of an entity that was last read through it, so reading the property again doesn't look
// its name up. The zero value is ready to use. Like the entity reads, it isn't safe for concurrent use.
type propRef struct {
	entity *st.Entity
	prop   *st.Property

	// handle() keeps what it last read from entity, at the entity's stbridge.Version handleVersion (0 = nothing).
	handleVersion uint64
	handleValue   st.Handle
	handleOK      bool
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

	// A kept property also reads no value while its name doesn't resolve under the entity's active polymorphic
	// types, see Property.Value().
	v := prop.Value()
	if v.Any == nil {
		return v, entity.Property(name) != nil
	}

	return v, true
}

// handle returns the value of the entity's handle property name, false if the entity lacks it or it has no value.
// See property(). Unlike value() it doesn't box the value.
// It reads the value again only after the entity changed.
func (r *propRef) handle(entity *st.Entity, name string) (st.Handle, bool) {
	version := stbridge.Version(entity)
	if r.entity == entity && r.handleVersion == version && version != 0 {
		return r.handleValue, r.handleOK
	}

	prop := r.property(entity, name)
	if prop == nil {
		r.handleVersion = 0 // not kept: the name may resolve once the class's serializer is replaced

		return 0, false
	}

	h, ok := readHandle.unboxed(prop)
	if !ok {
		v := prop.Value()
		if ok = v.Any != nil; ok {
			h = v.Handle()
		}
	}

	r.handleVersion, r.handleValue, r.handleOK = version, h, ok

	return h, ok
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
	return get(dip, entity, propName, readHandle)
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

	if f, ok := readFloat.unboxed(prop); ok {
		return f, true
	}

	value := prop.Value()
	if value.Any == nil {
		return 0, false
	}

	floatVal, ok := value.Any.(float32)
	if !ok {
		return 0, false
	}

	return floatVal, true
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

	p := entity.Property(prop)
	if p == nil {
		return nil
	}

	handle, ok := readHandle.unboxed(p)
	if !ok || handle == constants.InvalidEntityHandleSource2 {
		return nil
	}

	return find(handle)
}
