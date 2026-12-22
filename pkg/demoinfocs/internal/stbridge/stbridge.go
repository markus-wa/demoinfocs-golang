// Package stbridge gives other internal packages access to unexported functionality of the send-tables package:
// package demoinfocs to the send-tables parser and the registration of its own (internal) entity callbacks,
// internal/stfake to parsers with synthetic server-classes and their synthetic entities.
// It also owns PropertyValueType and the ValType* constants, which both packages use for BindProperty,
// and EntityOp, which the parser passes to its entity handlers (see Parser.OnEntity).
//
// The send-tables package sets the hooks in its init(). They are typed with any because the
// send-tables package imports this package, so this package can't import it back.
// Use internal/stfake and the typed st* helpers of package demoinfocs instead of calling the hooks directly.
package stbridge

import "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"

// Parser is the send-tables parser, the unexported *sendtables.parser, as returned by NewParser.
// SC is sendtables.ServerClasses and H func(*sendtables.Entity, EntityOp) error; they are type parameters because
// this package can't import the send-tables package.
type Parser[SC, H any] interface {
	// ServerClasses returns a view of all known server-classes, which includes classes added later on.
	ServerClasses() SC
	// OnEntity registers a handler that's called when an entity is created, enters or leaves the PVS
	// (also by an update) or is deleted; not for the other updates.
	OnEntity(h H)
	// OnServerInfo processes a CSVCMsg_ServerInfo message.
	OnServerInfo(m *msg.CSVCMsg_ServerInfo) error
	// OnDemoClassInfo processes a CDemoClassInfo message, registering the server-classes.
	OnDemoClassInfo(m *msg.CDemoClassInfo) error
	// SetInstanceBaseline sets the raw instance-baseline data for a server-class by ID.
	SetInstanceBaseline(scID int, data []byte)
	// ParsePacket parses a FlattenedSerializer packet, building the serializer/field model.
	ParsePacket(b []byte) error
	// DecodePacketEntities decodes a PacketEntities message and adds it to decoded, the result of the previous call or nil.
	// It may run on another goroutine ahead of ApplyPacketEntities, as long as that doesn't call a method above
	// other than ServerClasses and OnEntity meanwhile.
	DecodePacketEntities(decoded any, m *msg.CSVCMsg_PacketEntities) any
	// ApplyPacketEntities applies the next message of decoded and fires the handlers.
	ApplyPacketEntities(decoded any) error
	// ResetDecoder makes DecodePacketEntities go on from the entities as they were applied, after ApplyPacketEntities failed.
	// The messages that were decoded and not applied must not be applied anymore.
	ResetDecoder()
	// ReleaseDecoded recycles decoded (which may be nil) once its messages were applied, or aren't needed.
	ReleaseDecoded(decoded any)
}

// NewParser returns a new *sendtables.parser, see Parser. It learns the server-classes from the demo.
var NewParser func() any

// EntityOp is a bitmask representing the type of operation performed on an Entity.
type EntityOp int

// Possible entity operations.
const (
	EntityOpNone           EntityOp = 0x00
	EntityOpCreated        EntityOp = 0x01
	EntityOpUpdated        EntityOp = 0x02
	EntityOpDeleted        EntityOp = 0x04
	EntityOpEntered        EntityOp = 0x08
	EntityOpLeft           EntityOp = 0x10
	EntityOpCreatedEntered EntityOp = EntityOpCreated | EntityOpEntered
	EntityOpUpdatedEntered EntityOp = EntityOpUpdated | EntityOpEntered
	EntityOpDeletedLeft    EntityOp = EntityOpDeleted | EntityOpLeft
)

var entityOpNames = map[EntityOp]string{
	EntityOpNone:           "None",
	EntityOpCreated:        "Created",
	EntityOpUpdated:        "Updated",
	EntityOpDeleted:        "Deleted",
	EntityOpEntered:        "Entered",
	EntityOpLeft:           "Left",
	EntityOpCreatedEntered: "Created+Entered",
	EntityOpUpdatedEntered: "Updated+Entered",
	EntityOpDeletedLeft:    "Deleted+Left",
}

// String returns a human identifiable string for the EntityOp.
func (o EntityOp) String() string {
	return entityOpNames[o]
}

// PropertyValueType specifies which field of a PropertyValue a BindProperty binding uses.
type PropertyValueType int

// Possible types of property values.
const (
	ValTypeInt PropertyValueType = iota
	ValTypeFloat32
	ValTypeFloat64 // Like ValTypeFloat32 but with additional cast to float64
	ValTypeString
	ValTypeVector
	ValTypeBoolInt // Int that is treated as bool (1 -> true, != 1 -> false)
)

// NumberKind is the Go type of a number value, see Number.
type NumberKind uint8

// The kinds of numbers.
const (
	NumberBool NumberKind = iota
	NumberInt32
	NumberUint64
	NumberFloat32
)

// Array is the state of an array property.
type Array interface {
	Len() int
	// Uint64 returns element i of an array of uint64, false if it has no value.
	Uint64(i int) (uint64, bool)
	// Bool reports whether element i is true, false if it has no value.
	Bool(i int) bool
}

// Hooks for the parser's own entity callbacks and reads.
// Unlike the public registration methods they don't tag the callbacks' panics as user-code panics (see internal/panics).
var (
	// OnUpdate is Property.OnUpdate(handler) for prop *Property and handler PropertyUpdateHandler.
	OnUpdate func(prop, handler any)

	// OnEntityCreated is ServerClass.OnEntityCreated(handler) for class *ServerClass and handler EntityCreatedHandler.
	OnEntityCreated func(class, handler any)

	// BindProperty is Entity.bindProperty(prop, variable, t) for entity *Entity.
	BindProperty func(entity any, prop string, variable any, t PropertyValueType)

	// ArrayElements returns the elements of the array property prop of entity *Entity, nil if it has none.
	// It's the entity's state, not a copy, and unlike Entity.PropertyValue() it doesn't allocate.
	ArrayElements func(entity any, prop string) Array

	// ArrayLen returns the length of the array property prop of entity *Entity, without the copy Property.Value() makes.
	// found is false if the property doesn't exist, n is -1 if it has no value or isn't an array.
	ArrayLen func(entity any, prop string) (n int, found bool)

	// Number returns the bits of the value of prop *Property without boxing it, ok is false unless it's a number of
	// the given kind.
	Number func(prop any, kind NumberKind) (bits uint64, ok bool)

	// Vector returns the value of prop *Property without boxing it, ok is false unless it's a vector ([3]float32).
	Vector func(prop any) (v [3]float32, ok bool)

	// Version returns the number of changes of entity *Entity: of its values, or of the properties its names resolve
	// to. What's read from the entity is the same as long as it's the same. It's 0 only before the first change.
	Version func(entity any) uint64

	// HasProperty reports whether class *ServerClass has the property prop, which can't be one of a nested serializer.
	HasProperty func(class any, prop string) bool

	// OnDestroy is Entity.OnDestroy(delegate) for entity *Entity.
	OnDestroy func(entity any, delegate func())

	// OnCreateFinished is Entity.OnCreateFinished(delegate) for entity *Entity.
	OnCreateFinished func(entity any, delegate func())

	// OnUpdateFinished is Entity.OnUpdateFinished(delegate) for entity *Entity.
	OnUpdateFinished func(entity any, delegate func())
)

// Hooks for internal/stfake.
var (
	// NewSyntheticParser returns a new *sendtables.parser that knows synthetic server-classes with the given names.
	NewSyntheticParser func(classes []string) any

	// NewEntity returns a new synthetic *Entity that declares exactly the given properties, in that (field-path) order.
	// parser is a *sendtables.parser and may be nil; if it's not, class must be one of its server-classes.
	// The entity doesn't keep a reference to the parser, pass the same one to Create, Set and Destroy.
	NewEntity func(parser any, class string, id, serial int, names []string, values []any) any

	// Create fires everything an entity packet fires when it creates the entity.
	// parser is the entity's *sendtables.parser (may be nil).
	Create func(entity, parser any)

	// Set sets the given property values of the entity, in field-path order.
	// If fire is set, each property's update handlers fire right after it's set.
	// If finish is set as well, the entity's update is finished like at the end of an entity packet.
	// parser is the entity's *sendtables.parser (may be nil).
	Set func(entity, parser any, names []string, values []any, fire, finish bool)

	// Destroy deletes the entity like an entity packet does, with replaced like one that creates a new entity at its index.
	// parser is the entity's *sendtables.parser (may be nil).
	Destroy func(entity, parser any, replaced bool)

	// Leave makes the entity leave the PVS without being deleted, like an entity packet does.
	// parser is the entity's *sendtables.parser (may be nil).
	Leave func(entity, parser any)
)
