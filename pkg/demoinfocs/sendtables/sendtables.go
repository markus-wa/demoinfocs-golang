// Package sendtables provides the server-classes (ServerClass), entities (Entity) and their properties (Property)
// of CS2 demos, see demoinfocs.Parser.ServerClasses() and the GameState's entities.
//
// It also decodes them from send-tables (flattened serializers) and packet entities, for package demoinfocs.
package sendtables

import (
	"fmt"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
)

// Handle is a networked entity handle, as entity properties store it to reference another entity (e.g. m_hOwnerEntity):
// a 14-bit entity index, then the entity's serial number. See demoinfocs.GameState.EntityByHandle.
type Handle uint64

// EntityID returns the ID of the entity the handle refers to (see Entity.ID()), -1 for the handle that refers to none.
func (h Handle) EntityID() int {
	if h == constants.InvalidEntityHandleSource2 {
		return -1
	}

	return int(h & constants.EntityHandleIndexMaskSource2)
}

// SerialNum returns the serial number in the handle. Networked handles only have the lower 10 bits of Entity.SerialNum().
func (h Handle) SerialNum() int {
	return int(h >> constants.MaxEdictBitsSource2)
}

// PropertyValue stores parsed & decoded send-table values.
// For instance player health, location etc.
//
// Each accessor takes the Go type(s) named in its doc. Except for String, they panic if Any holds another type or,
// except for R3VecOrNil, if the property has no value (Any is nil). They don't convert between number types.
//
// Integers are decoded by their type in the demo: int8 to int32 as int32; uint8 to uint64 and handles as uint64;
// types the parser doesn't know (e.g. some enums) and m_iClip1 as uint32.
type PropertyValue struct {
	Any any
}

// R3Vec returns the value as a vector. It takes a [3]float32, or a []float32, of which it uses the first three elements
// and panics if there are fewer (e.g. Vector2D properties).
func (v PropertyValue) R3Vec() r3.Vector {
	switch fs := v.Any.(type) {
	case [3]float32:
		return r3.Vector{X: float64(fs[0]), Y: float64(fs[1]), Z: float64(fs[2])}
	default:
		sl := v.Any.([]float32)
		return r3.Vector{X: float64(sl[0]), Y: float64(sl[1]), Z: float64(sl[2])}
	}
}

// R3VecOrNil is like R3Vec, but returns nil if the property has no value.
func (v PropertyValue) R3VecOrNil() *r3.Vector {
	if v.Any == nil {
		return nil
	}

	switch fs := v.Any.(type) {
	case [3]float32:
		return &r3.Vector{X: float64(fs[0]), Y: float64(fs[1]), Z: float64(fs[2])}
	default:
		sl := v.Any.([]float32)
		return &r3.Vector{X: float64(sl[0]), Y: float64(sl[1]), Z: float64(sl[2])}
	}
}

// Int returns the value as an int. It only takes an int32.
func (v PropertyValue) Int() int {
	return int(v.Any.(int32))
}

// Int64 returns the value as an int64. It only takes an int64, which the parser currently decodes no property to.
func (v PropertyValue) Int64() int64 {
	return v.Any.(int64)
}

// Uint64 returns the value as a uint64. It only takes a uint64.
func (v PropertyValue) Uint64() uint64 {
	return v.Any.(uint64)
}

// Array returns the elements of an array property. It only takes a []any.
// It's a copy, see Property.Value().
func (v PropertyValue) Array() []any {
	return v.Any.([]any)
}

// Uint32 returns the value as a uint32. It only takes a uint32.
func (v PropertyValue) Uint32() uint32 {
	return v.Any.(uint32)
}

// Handle returns the value as an entity handle, for properties that reference an entity. It only takes a uint64.
func (v PropertyValue) Handle() Handle {
	return Handle(v.Uint64())
}

// Float returns the value as a float32. It only takes a float32.
func (v PropertyValue) Float() float32 {
	return v.Any.(float32)
}

// Str returns the value of a string property. It only takes a string, see String for a representation of any value.
func (v PropertyValue) Str() string {
	return v.Any.(string)
}

// String returns a human readable representation of any value, "<nil>" if there is none. It never panics.
func (v PropertyValue) String() string {
	if s, ok := v.Any.(string); ok {
		return s
	}

	return fmt.Sprint(v.Any)
}

// Bool returns the value as a bool. It only takes a bool.
func (v PropertyValue) Bool() bool {
	return v.Any.(bool)
}

// PropertyUpdateHandler is the interface for handlers that are interested in property changes.
type PropertyUpdateHandler func(PropertyValue)

// EntityCreatedHandler is the type of handlers for created entities, see ServerClass.OnEntityCreated().
type EntityCreatedHandler func(*Entity)
