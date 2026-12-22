package sendtables

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// Entity stores an entity in the game (e.g. players etc.) with its properties.
//
// Entities are created by the parser, see demoinfocs.GameState.Entities() and ServerClass.OnEntityCreated();
// the zero value is not usable.
type Entity struct {
	index  int32
	serial int32
	class  *ServerClass
	active bool
	// inPVS is cleared when the entity leaves the snapshot (PVS) or is destroyed, see InPVS().
	inPVS bool
	// replaced is set if the entity was destroyed because a new entity was created at its index, see Replaced().
	replaced bool
	state    *fieldState
	fpCache  map[string]*fieldPath
	fpNoop   map[string]bool
	// fpGen counts the invalidations of fpCache and fpNoop (the active polymorphic types changed,
	// see invalidateNameCaches()), so a Property knows whether the field path it holds is current,
	// see Property.Value().
	fpGen uint64
	// polySerializers holds the currently active serializer for each polymorphic
	// pointer field, indexed by field.polySerializerID. Nil entries mean the
	// pointer is inactive. This slice is per-entity so that two entities of the
	// same class can hold different active types simultaneously.
	polySerializers []*serializer
	// budgetSlots are the live slots charged for the entity, see entityBudget.
	budgetSlots int64
	// version counts the changes of the entity's values and of the properties its names resolve to, see changed().
	version uint64

	onCreateFinished []*func()
	onUpdateFinished []*func()
	onDestroy        []*func()
	onLeavePVS       []*func()
	onEnterPVS       []*func()
	updateHandlers   map[string][]*PropertyUpdateHandler
	// handlerLog preserves the global registration order of update handlers.
	// updateHandlers remains the name-keyed index for lookup; this log is the
	// single source of truth for dispatch ordering (rebuildHandlers() and
	// the initial entity-creation dispatch). An unregistered handler's entry stays
	// in it without the handler: reentry refers to the entries by position.
	handlerLog []handlerRegistration
	// handlers has the update handlers by field path.
	handlers    handlerNode
	hasHandlers bool // cached: len(updateHandlers) > 0
	propCache   map[string]*Property
	// recentProps holds properties found by Property(), see propertySet(). Nil before the first, cleared with propCache.
	recentProps *[recentPropSets][2]*Property
	// posProps are the positionProps once all were found, nil before, see positionProperties().
	// Cleared with propCache.
	posProps *[len(positionProps)]*Property
}

// handlerRegistration records a single update-handler registration so that
// dispatch order can follow registration order instead of map-iteration order.
type handlerRegistration struct {
	name    string
	handler *PropertyUpdateHandler // nil once unregistered
}

// handlerNode has the update handlers of a field, and the nodes of the fields below it by their index.
// Nodes of fields without handlers (also below them) are nil.
type handlerNode struct {
	handlers []*PropertyUpdateHandler
	below    []*handlerNode
}

// at returns the node of the field at index z below n, nil if there is none.
func (n *handlerNode) at(z int) *handlerNode {
	if n == nil || z >= len(n.below) {
		return nil
	}

	return n.below[z]
}

// add registers handler for the field at path, relative to n.
func (n *handlerNode) add(path []int32, handler *PropertyUpdateHandler) {
	for _, component := range path {
		z := int(component)
		if z >= len(n.below) {
			n.below = append(n.below, make([]*handlerNode, z+1-len(n.below))...)
		}

		if n.below[z] == nil {
			n.below[z] = &handlerNode{}
		}

		n = n.below[z]
	}

	n.handlers = append(n.handlers, handler)
}

// remove unregisters handler from all fields, see removeHandler() for noop.
func (n *handlerNode) remove(handler *PropertyUpdateHandler, noop PropertyUpdateHandler) {
	if n == nil {
		return
	}

	n.handlers = removeHandler(n.handlers, handler, noop)

	for _, below := range n.below {
		below.remove(handler, noop)
	}
}

// fire calls the handlers of n with the value of c. Each handler gets its own copy of an array.
func (n *handlerNode) fire(c *cell) {
	if len(n.handlers) == 0 {
		return
	}

	v := PropertyValue{Any: c.value()}
	for i, h := range n.handlers {
		if i > 0 && c.fields() != nil {
			v = PropertyValue{Any: c.value()}
		}

		(*h)(v)
	}
}

// ServerClass returns the entity's server-class.
func (e *Entity) ServerClass() *ServerClass {
	return e.class
}

// ID returns the entity's ID (its index in the entity list).
func (e *Entity) ID() int {
	return int(e.index)
}

// SerialNum returns the entity's serial number.
func (e *Entity) SerialNum() int {
	return int(e.serial)
}

// Properties returns all properties of the entity.
func (e *Entity) Properties() []*Property {
	var out []*Property

	for _, fp := range e.class.getFieldPaths(newFieldPath(), e.state, e.polySerializers) {
		prop := e.Property(e.class.getNameForFieldPath(&fp, e.polySerializers))
		if prop == nil {
			continue // a generated name must always resolve; don't hand out nil properties if it doesn't
		}

		out = append(out, prop)
	}

	return out
}

// Property is a property of an Entity and allows registering handlers
// that are triggered on updates of the property.
//
// Properties are obtained from Entity.Property() and Entity.Properties(); the zero value is not usable.
type Property struct {
	entity *Entity
	name   string
	// fp is the field path of name, nil before the first read and while the name doesn't resolve under the
	// entity's active polymorphic types. fpGen is the entity's fpGen when fp was resolved. See Value().
	fp    *fieldPath
	fpGen uint64
}

// Name returns the property's name.
func (p *Property) Name() string {
	return p.name
}

// Value returns the current value of the property.
// It's nil while the property has no value, or doesn't exist under the entity's active polymorphic types.
//
// Holding on to a *Property and calling Value repeatedly is cheaper than looking the property up by name each time.
//
// Like the rest of the parser's state, a Property isn't safe to read from several goroutines at once,
// also after the parse.
//
// An array's value (also a struct's, which is an array of its fields) is a copy the caller may keep and modify;
// its structs and nested arrays are []any as well.
// Other slices (the []float32 of Vector2D, Vector4D, Quaternion and CTransform properties, the []byte of binary blobs)
// are the parser's own and must not be modified. Updates replace them instead of changing them, so they may be kept.
func (p *Property) Value() PropertyValue {
	c := p.cell()
	if c == nil {
		return PropertyValue{}
	}

	return PropertyValue{
		Any: c.value(),
	}
}

// cell returns the cell of the property's value, nil if there is none, see Value().
func (p *Property) cell() *cell {
	e := p.entity

	// The field path of the name is kept, and resolved anew only after the active polymorphic types changed
	// (see Entity.invalidateNameCaches()). A class's serializer replaced by a later CSVCMsg_FlattenedSerializer
	// isn't such a change: the kept path stays the old serializer's then, as the entity's fpCache does.
	if p.fp == nil || p.fpGen != e.fpGen {
		p.fp, p.fpGen = e.fieldPathFor(p.name), e.fpGen
	}

	if p.fp == nil {
		return nil
	}

	return e.state.cell(p.fp)
}

// arrayLen returns the length of the array property name without copying it, and whether the property exists.
// The length is -1 if the property has no value or isn't an array.
func (e *Entity) arrayLen(name string) (n int, found bool) {
	if e.Property(name) == nil {
		return 0, false
	}

	if arr := e.arrayElements(name); arr != nil {
		return len(arr.state), true
	}

	return -1, true
}

// OnUpdate registers a handler for updates of the property's value.
// An array's value is the handler's own copy, as with Value().
//
// Handlers registered before the entity is fully created (e.g. in a ServerClass.OnEntityCreated() handler)
// are called once with the initial value after the creation; handlers registered later are only
// called on subsequent updates.
//
// The returned function unregisters the handler; calling it more than once has no further effect.
// Only call it from inside a handler or while the parser isn't parsing. It takes effect at once: a handler that's
// unregistered by another one isn't called for the current update anymore (demoinfocs.Parser.On() still delivers
// the current event).
//
// A handler registered by OnUpdate or Entity.OnPositionUpdate leaves a small record in the entity when it's
// unregistered, other handlers leave nothing behind.
func (p *Property) OnUpdate(handler PropertyUpdateHandler) (unregister func()) {
	guarded := PropertyUpdateHandler(func(v PropertyValue) {
		defer panics.GuardUser()

		handler(v)
	})
	logStart := len(p.entity.handlerLog)
	p.onUpdate(&guarded)

	return func() { p.entity.removeUpdateHandler(&guarded, logStart) }
}

// onUpdate is OnUpdate without tagging the handler's panics as user-code panics.
func (p *Property) onUpdate(handler *PropertyUpdateHandler) {
	p.entity.updateHandlers[p.name] = append(p.entity.updateHandlers[p.name], handler)
	p.entity.handlerLog = append(p.entity.handlerLog, handlerRegistration{name: p.name, handler: handler})
	p.entity.addHandler(p.name, handler)
	p.entity.hasHandlers = true
}

// addHandler registers handler in e.handlers, unless name doesn't resolve under the active polymorphic types.
// Called alongside every updateHandlers insertion so the two stay in sync.
func (e *Entity) addHandler(name string, handler *PropertyUpdateHandler) {
	fp := newFieldPath()

	if e.class.getFieldPathForName(fp, name, e.polySerializers) {
		e.handlers.add(fp.path[:fp.last+1], handler)
	}
}

// removeUpdateHandler unregisters handler from all properties it's registered on.
// logStart is the position of its first entry in e.handlerLog.
func (e *Entity) removeUpdateHandler(handler *PropertyUpdateHandler, logStart int) {
	noop := func(PropertyValue) {}

	for i := logStart; i < len(e.handlerLog); i++ {
		if r := &e.handlerLog[i]; r.handler == handler {
			r.handler = nil
			e.updateHandlers[r.name] = removeHandler(e.updateHandlers[r.name], handler, noop)
		}
	}

	e.handlers.remove(handler, noop)
}

// registerHandler adds handler to handlers, see removeHandler() for noop.
func registerHandler[F any](handlers *[]*F, handler, noop F) (unregister func()) {
	*handlers = append(*handlers, &handler)

	return func() { *handlers = removeHandler(*handlers, &handler, noop) }
}

// removeHandler returns a copy of handlers without handler. A dispatch that's ranging over handlers goes on
// undisturbed, but calls noop instead of handler.
func removeHandler[F any](handlers []*F, handler *F, noop F) []*F {
	*handler = noop

	return slices.DeleteFunc(slices.Clone(handlers), func(h *F) bool { return h == handler })
}

// applyPolyUpdate stores the newly selected serializer of a polymorphic pointer
// and invalidates the per-entity caches whenever the active type changes.
//
// Note on entity state: the activation bool stored at the pointer field's slot
// is replaced by the state of the fields below it once sub-field updates arrive (fieldState.set
// semantics, same as for regular fixed pointers), so the value is only readable
// as a bool while the pointer has no sub-fields. The source of truth for the
// active type is e.polySerializers, not the stored value.
func (e *Entity) applyPolyUpdate(pu *polyUpdate) {
	if e.polySerializers[pu.id] == pu.ser {
		// Same active type, nothing to invalidate.
		return
	}

	e.polySerializers[pu.id] = pu.ser

	e.invalidateNameCaches()
}

// invalidateNameCaches drops everything the entity resolved from property names under its previous
// active polymorphic types: the field paths of names (fpCache and fpNoop, and the paths held by
// Property values, through fpGen), the property lookups (propCache) and the update handlers by field path,
// which are rebuilt from the name-keyed ones.
func (e *Entity) invalidateNameCaches() {
	clear(e.fpCache)
	clear(e.fpNoop)
	clear(e.propCache)

	e.recentProps = nil
	e.posProps = nil
	e.fpGen++
	e.changed()

	e.rebuildHandlers()
}

// rebuildHandlers re-resolves the field paths of all registered update
// handlers after the active polymorphic type changed, so dispatch by field path
// keeps matching the fields of the now-active serializer.
//
// Name-keyed handlers (e.updateHandlers) are preserved as-is: handlers bound to
// sub-fields of a type that is no longer active simply stop firing until the
// type switches back. e.handlers is rebuilt because its
// numeric paths map to different fields under a different active type.
//
// The rebuild walks handlerLog in registration order, so handlers sharing a field
// path (e.g. via deprecated bare-name aliases resolving to the same field) keep
// firing in their original registration order across rebuilds.
func (e *Entity) rebuildHandlers() {
	e.handlers = handlerNode{}

	for _, r := range e.handlerLog {
		if r.handler != nil {
			e.addHandler(r.name, r.handler)
		}
	}
}

// fireInitialUpdateHandlers fires every registered update handler once with the
// entity's current value for its property, in registration order. It is called
// right after a newly created entity has been fully read (baseline + initial
// update), so update handlers registered in created-handlers observe the
// initial state immediately.
func (e *Entity) fireInitialUpdateHandlers() {
	for _, r := range e.handlerLog {
		if r.handler != nil {
			(*r.handler)(e.MustPropertyValue(r.name))
		}
	}
}

type bindFactory func(variable any) PropertyUpdateHandler

var bindFactoryByType = map[stbridge.PropertyValueType]bindFactory{
	stbridge.ValTypeVector: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*r3.Vector) = v.R3Vec()
		}
	},
	stbridge.ValTypeInt: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*int) = v.Int()
		}
	},
	stbridge.ValTypeString: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*string) = v.String()
		}
	},
	stbridge.ValTypeBoolInt: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*bool) = v.Bool()
		}
	},
	stbridge.ValTypeFloat32: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*float32) = v.Float()
		}
	},
	stbridge.ValTypeFloat64: func(variable any) PropertyUpdateHandler {
		return func(v PropertyValue) {
			*variable.(*float64) = float64(v.Float())
		}
	},
}

// bind binds the property's value to the pointer variable: every time the property is updated, *variable is too.
// t indicates which field of the PropertyValue to use.
// Only for the parser's own bindings, its panics (e.g. a wrong pointer type) aren't tagged as user-code panics.
func (p *Property) bind(variable any, t stbridge.PropertyValueType) {
	handler := bindFactoryByType[t](variable)
	p.onUpdate(&handler)
}

// Property finds a property on the entity by name.
//
// Returns nil if the property wasn't found.
func (e *Entity) Property(name string) *Property {
	set := propertySet(name)
	if recent := e.recentProps; recent != nil {
		// callers mostly pass string constants: comparing a name to the same string is a pointer comparison
		for _, prop := range recent[set] {
			if prop != nil && prop.name == name {
				return prop
			}
		}
	}

	prop := e.lookUpProperty(name)
	if prop != nil {
		if e.recentProps == nil {
			e.recentProps = new([recentPropSets][2]*Property)
		}

		recent := &e.recentProps[set]
		recent[1], recent[0] = recent[0], prop
	}

	return prop
}

// recentPropSets is the number of sets of Entity.recentProps, a power of two.
const recentPropSets = 32

// propertySet returns the set of Entity.recentProps that keeps the property name. It hashes the length and some bytes
// of name, which is cheaper than hashing all of it as the lookup in Entity.propCache does.
func propertySet(name string) int {
	n := uint(len(name))
	if n == 0 {
		return 0
	}

	h := n*0x9E3779B1 ^ uint(name[n-1])*0x85EBCA77 ^ uint(name[n>>1])*0xC2B2AE3D ^ uint(name[n*3>>2])*0x27D4EB2F

	return int((h ^ h>>15) & (recentPropSets - 1))
}

// lookUpProperty is Property() without Entity.recentProps.
func (e *Entity) lookUpProperty(name string) *Property {
	if prop := e.propCache[name]; prop != nil {
		return prop
	}

	var ok bool
	if len(e.polySerializers) == 0 {
		// Fast path for entities without polymorphic pointer fields.
		ok = e.class.serializer.checkFieldName(name)
	} else {
		// Poly-aware path: use the active serializers to check existence.
		// The predicate is identical to Get's (the same resolver call with the
		// same active serializers), so fpNoop doubles as the negative property
		// cache; it is cleared together with propCache whenever the active type
		// changes.
		if e.fpNoop[name] {
			return nil
		}

		fp := newFieldPath()
		ok = e.class.getFieldPathForName(fp, name, e.polySerializers)
		if !ok {
			e.fpNoop[name] = true

			return nil
		}
	}

	if !ok {
		return nil
	}

	prop := &Property{
		entity: e,
		name:   name,
	}
	e.propCache[name] = prop

	return prop
}

// bindProperty is Property(prop).bind(variable, t).
func (e *Entity) bindProperty(prop string, variable any, t stbridge.PropertyValueType) {
	e.Property(prop).bind(variable, t)
}

// PropertyValue finds a property on the entity by name and returns its value.
//
// Returns false as second value if the property was not found.
func (e *Entity) PropertyValue(name string) (PropertyValue, bool) {
	prop := e.Property(name)
	if prop == nil {
		return PropertyValue{}, false
	}

	v := prop.Value()

	return v, true
}

// arrayElements returns the state of the array property name, nil if it has none.
func (e *Entity) arrayElements(name string) *fieldState {
	fp := e.fieldPathFor(name)
	if fp == nil {
		return nil
	}

	c := e.state.cell(fp)
	if c == nil {
		return nil
	}

	return c.fields()
}

// MustPropertyValue finds a property on the entity by name and returns its value.
//
// Panics with a *PropertyNotFoundError if the property was not found.
// When this happens during parsing (also in a handler), parsing stops and demoinfocs.Parser.ParseToEnd()
// returns a demoinfocs.DecodeError with the *PropertyNotFoundError as cause, since a missing property means
// the demo's schema differs from what the code expects (e.g. after a game update).
// Use PropertyValue() for properties that may be missing.
func (e *Entity) MustPropertyValue(name string) PropertyValue {
	val, ok := e.PropertyValue(name)
	if !ok {
		panic(newPropertyNotFoundError(e, name))
	}

	return val
}

// PropertyNotFoundError is the panic value of Entity.MustPropertyValue() if the entity has no property with the given name.
// This usually means the demo's schema differs from what the caller expects (e.g. after a game update).
// It's returned by demoinfocs.Parser.ParseToEnd() as the cause of a demoinfocs.DecodeError (see errors.As()).
type PropertyNotFoundError struct {
	Name        string // Name of the property
	EntityID    int    // ID of the entity, see Entity.ID()
	ServerClass string // Name of the entity's server-class, see ServerClass.Name()
}

func newPropertyNotFoundError(e *Entity, name string) *PropertyNotFoundError {
	err := &PropertyNotFoundError{
		Name:     name,
		EntityID: int(e.index),
	}

	if e.class != nil {
		err.ServerClass = e.class.name
	}

	return err
}

// Error implements error.
func (e *PropertyNotFoundError) Error() string {
	return fmt.Sprintf("property '%s' not found on entity %d (server-class %q)", e.Name, e.EntityID, e.ServerClass)
}

const (
	propCellX = "CBodyComponent.m_cellX"
	propCellY = "CBodyComponent.m_cellY"
	propCellZ = "CBodyComponent.m_cellZ"
	propVecX  = "CBodyComponent.m_vecX"
	propVecY  = "CBodyComponent.m_vecY"
	propVecZ  = "CBodyComponent.m_vecZ"
)

// positionProps are the properties Position() is computed from.
var positionProps = [...]string{propCellX, propCellY, propCellZ, propVecX, propVecY, propVecZ}

// Returns a coordinate from a cell + offset
func coordFromCell(cell uint64, offset float32) float64 {
	const (
		cellBits    = 9
		maxCoordInt = 16384
	)

	cellCoord := float64(cell)*float64(1<<cellBits) - maxCoordInt

	return cellCoord + float64(offset)
}

// positionProperties returns the entity's positionProps, nil if it lacks any of them.
// They're kept, so they must not be modified.
func (e *Entity) positionProperties() *[len(positionProps)]*Property {
	if e.posProps != nil {
		return e.posProps
	}

	props := new([len(positionProps)]*Property)

	for i, name := range positionProps {
		props[i] = e.Property(name)
		if props[i] == nil {
			return nil
		}
	}

	e.posProps = props

	return props
}

// Position returns the entity's position in world coordinates.
// It returns the zero vector for entities without a position, such as controllers.
func (e *Entity) Position() r3.Vector {
	props := e.positionProperties()
	if props == nil {
		return r3.Vector{}
	}

	var bits [len(positionProps)]uint64

	for i, prop := range props {
		kind := kindUint64 // the cells
		if i >= 3 {
			kind = kindFloat32 // the offsets
		}

		var ok bool
		if bits[i], ok = prop.cell().numberBits(kind); !ok {
			return positionFromValues(props)
		}
	}

	return r3.Vector{
		X: coordFromCell(bits[0], math.Float32frombits(uint32(bits[3]))),
		Y: coordFromCell(bits[1], math.Float32frombits(uint32(bits[4]))),
		Z: coordFromCell(bits[2], math.Float32frombits(uint32(bits[5]))),
	}
}

// positionFromValues is Position() from the values of the position properties props, for the values that aren't
// numbers of the usual types: none at all on CS2 POV demos.
func positionFromValues(props *[len(positionProps)]*Property) r3.Vector {
	cellXVal := props[0].Value()
	cellYVal := props[1].Value()
	cellZVal := props[2].Value()
	offsetXVal := props[3].Value()
	offsetYVal := props[4].Value()
	offsetZVal := props[5].Value()

	if cellXVal.Any == nil || cellYVal.Any == nil || cellZVal.Any == nil || offsetXVal.Any == nil || offsetYVal.Any == nil || offsetZVal.Any == nil {
		return r3.Vector{} // CS2 POV demos
	}

	cellX := cellXVal.Uint64()
	cellY := cellYVal.Uint64()
	cellZ := cellZVal.Uint64()
	offsetX := offsetXVal.Float()
	offsetY := offsetYVal.Float()
	offsetZ := offsetZVal.Float()

	return r3.Vector{
		X: coordFromCell(cellX, offsetX),
		Y: coordFromCell(cellY, offsetY),
		Z: coordFromCell(cellZ, offsetZ),
	}
}

// OnPositionUpdate registers a handler for the entity's position update.
// The handler is called with the new position every time a position-relevant property is updated.
//
// The returned function unregisters the handler, see Property.OnUpdate().
//
// For entities without a position, such as controllers, the handler is never called.
//
// See also Position()
func (e *Entity) OnPositionUpdate(h func(pos r3.Vector)) (unregister func()) {
	props := e.positionProperties()
	if props == nil {
		return func() {}
	}

	// Only the user's handler is guarded, firing it is library code.
	guarded := func(pos r3.Vector) {
		defer panics.GuardUser()

		h(pos)
	}

	pos := new(r3.Vector)
	firePosUpdate := PropertyUpdateHandler(func(PropertyValue) {
		newPos := e.Position()
		if *pos != newPos {
			guarded(newPos)
			*pos = newPos
		}
	})

	logStart := len(e.handlerLog)

	for _, prop := range props {
		prop.onUpdate(&firePosUpdate)
	}

	return func() { e.removeUpdateHandler(&firePosUpdate, logStart) }
}

// OnDestroy registers a function to be called on the entity's destruction.
//
// The returned function unregisters the delegate, see Property.OnUpdate().
func (e *Entity) OnDestroy(delegate func()) (unregister func()) {
	return registerDelegate(&e.onDestroy, delegate)
}

// registerDelegate adds a user's delegate to delegates and tags its panics as user-code panics.
func registerDelegate(delegates *[]*func(), delegate func()) (unregister func()) {
	return registerHandler(delegates, func() {
		defer panics.GuardUser()

		delegate()
	}, func() {})
}

// addOnDestroy is OnDestroy without tagging the delegate's panics as user-code panics.
func (e *Entity) addOnDestroy(delegate func()) {
	e.onDestroy = append(e.onDestroy, &delegate)
}

// Replaced returns true if the entity was destroyed because the server created a new entity (new serial) at its index
// without an explicit delete for it - usually because entities are re-created on a round restart or backup restore.
// The entity may or may not have gone away in-game the usual way (e.g. a flashbang may not have detonated),
// so OnDestroy handlers can use this to skip events derived from a regular deletion.
func (e *Entity) Replaced() bool {
	return e.replaced
}

// destroy marks the entity as inactive and triggers all via OnDestroy() registered functions.
func (e *Entity) destroy() {
	e.active = false
	e.inPVS = false

	for _, delegate := range e.onDestroy {
		(*delegate)()
	}
}

// InPVS returns false after the entity left the snapshot (its PVS on POV demos) without being deleted
// (see OnLeavePVS) and after its destruction, otherwise true - i.e. it's true unless a leave op was seen
// and the entity hasn't re-entered the PVS since (see OnEnterPVS).
func (e *Entity) InPVS() bool {
	return e.inPVS
}

// OnLeavePVS registers a function to be called when the entity leaves the snapshot (the PVS) without being deleted.
// The entity isn't destroyed yet, its properties keep their last values.
// Afterwards, unless the demo ends first:
//   - it's destroyed (OnDestroy) if it's deleted, or if its index is reused for a new entity (new serial, Replaced()),
//   - or it re-enters the PVS and is the same object again, see OnEnterPVS.
//
// It isn't called when the entity is deleted, only OnDestroy is.
//
// Like OnDestroy, it's called while the entity packet is parsed: other entities of the packet may not be updated yet.
//
// The returned function unregisters the delegate, see Property.OnUpdate().
func (e *Entity) OnLeavePVS(delegate func()) (unregister func()) {
	return registerDelegate(&e.onLeavePVS, delegate)
}

// OnEnterPVS registers a function to be called when the entity re-enters the snapshot (the PVS) - the same object,
// its handlers and everything bound to it are kept.
//
// The server usually sends a re-entry as a re-create of the entity with the same serial, on POV demos also for entities
// it never sent a leave op for (so OnLeavePVS doesn't always fire before). The entity's state is then read anew
// (instance baseline plus the sent fields), so properties the server doesn't send fall back to their baseline value.
// The parser sees an update, not a create: ServerClass.OnEntityCreated() and OnCreateFinished
// don't fire again. Property update handlers fire once with the new value of each property whose value changed
// (for arrays: whose length changed), properties without a value don't fire. Then OnEnterPVS and OnUpdateFinished fire.
//
// Rarely, the server sends an update instead of a re-create (not yet seen during testing),
// then OnEnterPVS fires after the update's handlers, before OnUpdateFinished.
//
// The returned function unregisters the delegate, see Property.OnUpdate().
func (e *Entity) OnEnterPVS(delegate func()) (unregister func()) {
	return registerDelegate(&e.onEnterPVS, delegate)
}

func (e *Entity) fireEnterPVS() {
	for _, delegate := range e.onEnterPVS {
		(*delegate)()
	}
}

// reentry holds the values of e's update handlers' properties from before e re-entered the PVS, see reenter().
type reentry struct {
	values []any // per e.handlerLog entry
}

// handlerValue returns the value of the property name as it's passed to update handlers (nil if it has none).
func (e *Entity) handlerValue(name string) any {
	fp := e.fieldPathFor(name)
	if fp == nil {
		return nil
	}

	return e.state.get(fp)
}

// reenter applies ent, with which e re-enters the PVS as a re-create with the same serial (see OnEnterPVS).
// The state of e is set anew, like that of a new entity. Update handlers don't fire meanwhile: they'd see the baseline's values
// before the sent ones. fireReentry() fires them for the changed values once the parser's entity handlers ran.
// The caller refunded e's live budget before.
func (e *Entity) reenter(d *decodedPackets, ent *decodedEntity, create *decodedCreate, budget *entityBudget) *reentry {
	re := &reentry{values: make([]any, len(e.handlerLog))}

	for i, h := range e.handlerLog {
		if h.handler != nil {
			re.values[i] = e.handlerValue(h.name)
		}
	}

	e.state = newEntityState(e.class)
	e.changed()

	if e.class.polyCount > 0 {
		// the active types are sent anew too, see applyPolyUpdate()
		e.polySerializers = make([]*serializer, e.class.polyCount)

		e.invalidateNameCaches()
	} else {
		e.polySerializers = nil
	}

	budget.spendEntity(e, len(e.polySerializers))

	// Restored also if the data is corrupt: with IgnorePacketEntitiesPanic, parsing goes on after a decode error.
	hasHandlers := e.hasHandlers
	e.hasHandlers = false

	defer func() { e.hasHandlers = hasHandlers }()

	e.applyBaseline(create.baseline, budget)
	e.applyDecoded(d, ent, budget)

	e.active = true
	e.inPVS = true

	return re
}

// fireReentry fires the update handlers of the properties whose value changed when e re-entered the PVS
// (in registration order), then OnEnterPVS and OnUpdateFinished, see reenter().
// Handlers registered after reenter() (by the parser's entity handlers) don't fire.
func (e *Entity) fireReentry(re *reentry) {
	for i, h := range e.handlerLog[:len(re.values)] {
		if h.handler == nil {
			continue
		}

		v := e.handlerValue(h.name)
		if v == nil || sameHandlerValue(re.values[i], v) {
			continue
		}

		(*h.handler)(PropertyValue{Any: v})
	}

	e.fireEnterPVS()
	e.fireUpdateFinished()
}

// sameHandlerValue returns whether the property values a and b (see handlerValue()) are the same.
// Arrays are the same if they have the same length (like a regular update, their elements are separate properties).
// It covers the types the field decoders produce, values of other types count as changed.
func sameHandlerValue(a, b any) bool {
	switch a := a.(type) {
	case []any:
		b, ok := b.([]any)

		return ok && len(a) == len(b)
	case []float32:
		b, ok := b.([]float32)

		return ok && slices.Equal(a, b)
	case []byte:
		b, ok := b.([]byte)

		return ok && bytes.Equal(a, b)
	case nil, bool, int32, uint32, uint64, float32, string, [3]float32:
		return a == b
	}

	return false
}

// leavePVS marks the entity as not in the PVS and triggers all via OnLeavePVS() registered functions.
func (e *Entity) leavePVS() {
	e.inPVS = false

	for _, delegate := range e.onLeavePVS {
		(*delegate)()
	}
}

// OnUpdateFinished registers a function to be called once all property updates of the entity
// in an entity packet have been applied and their update handlers fired.
//
// Update handlers fire per property in field-path order while the entity's data is read, so a
// handler can see some of the packet's updates of the entity but not others yet.
// Use this to act on the entity's consistent state.
//
// For updated entities it is called right after the entity's data is read - before entities
// later in the packet are read and, for an update that brings the entity back into the PVS,
// before the parser's entity handlers run for this entity.
// For created entities it is called after the initial firing of all update handlers, which
// happens after the parser's entity handlers. The same applies to entities that re-enter the PVS
// as a re-create (reported as an update, see OnEnterPVS). It isn't called when an entity leaves the PVS
// or is deleted, for skipped updates, or if the packet fails to parse.
//
// The parser of package demoinfocs applies player controllers' changes (e.g. Player.Name(), SteamID64(), UserID())
// here too, so inside a controller's own update handlers the bound Player isn't updated yet.
//
// The returned function unregisters the delegate, see Property.OnUpdate().
func (e *Entity) OnUpdateFinished(delegate func()) (unregister func()) {
	return registerDelegate(&e.onUpdateFinished, delegate)
}

// addOnUpdateFinished is OnUpdateFinished without tagging the delegate's panics as user-code panics.
func (e *Entity) addOnUpdateFinished(delegate func()) {
	e.onUpdateFinished = append(e.onUpdateFinished, &delegate)
}

func (e *Entity) fireUpdateFinished() {
	for _, f := range e.onUpdateFinished {
		(*f)()
	}
}

// OnCreateFinished registers a function to be called once the entity is fully created -
// i.e. once all property updates have been sent out.
//
// The returned function unregisters the delegate, see Property.OnUpdate().
func (e *Entity) OnCreateFinished(delegate func()) (unregister func()) {
	return registerDelegate(&e.onCreateFinished, delegate)
}

// addOnCreateFinished is OnCreateFinished without tagging the delegate's panics as user-code panics.
func (e *Entity) addOnCreateFinished(delegate func()) {
	e.onCreateFinished = append(e.onCreateFinished, &delegate)
}

// newEntity returns a new entity for the given index, serial and class
func newEntity(index, serial int32, class *ServerClass) *Entity {
	// Only allocate the per-entity polySerializers slice for classes that can
	// reach polymorphic pointer fields. A nil slice keeps entities of all other
	// classes on the shared fast paths (cached field-name checks and the
	// class-level field-path-name caches).
	var polySerializers []*serializer
	if class.polyCount > 0 {
		polySerializers = make([]*serializer, class.polyCount)
	}

	return &Entity{
		index:            index,
		serial:           serial,
		class:            class,
		active:           true,
		inPVS:            true,
		state:            newEntityState(class),
		fpCache:          make(map[string]*fieldPath),
		fpNoop:           make(map[string]bool),
		polySerializers:  polySerializers,
		onCreateFinished: nil,
		onDestroy:        nil,
		updateHandlers:   make(map[string][]*PropertyUpdateHandler),
		propCache:        map[string]*Property{},
	}
}

// newEntityState returns the state of a new entity, with room for all fields of the class:
// creating an entity sets almost all of them.
func newEntityState(class *ServerClass) *fieldState {
	if class.serializer == nil {
		return newFieldState() // see parser.OnDemoClassInfo()
	}

	// fieldState.grow() keeps one slot more than it needs
	return &fieldState{state: make([]cell, 0, min(len(class.serializer.fields)+1, maxStateCap))}
}

// String returns a human identifiable string for the Entity
func (e *Entity) String() string {
	paths := e.class.getFieldPaths(newFieldPath(), e.state, e.polySerializers)
	props := make([]string, 0, len(paths))

	for _, fp := range paths {
		props = append(props, fmt.Sprintf("%s: %v", e.class.getNameForFieldPath(&fp, e.polySerializers), e.state.get(&fp)))
	}

	return fmt.Sprintf("%d <%s>\n %s", e.index, e.class.name, strings.Join(props, "\n "))
}

// fieldPathFor returns the field path of the property name under the entity's active polymorphic types,
// nil if the name doesn't resolve. Both answers are cached (fpCache, fpNoop) until the active types change.
// The path returned is the cached one, it must not be modified or released.
func (e *Entity) fieldPathFor(name string) *fieldPath {
	if fp, ok := e.fpCache[name]; ok {
		return fp
	}

	if e.fpNoop[name] {
		return nil
	}

	fp := newFieldPath()
	if !e.class.getFieldPathForName(fp, name, e.polySerializers) {
		e.fpNoop[name] = true

		return nil
	}

	e.fpCache[name] = fp

	return fp
}

// applyBaseline applies b, the instance baseline of e's class if it has one, to the fields of e.
func (e *Entity) applyBaseline(b *decodedBaseline, budget *entityBudget) {
	if b != nil {
		budget.spendBaseline(b.size, e.class.classId)
		e.apply(b.updates, &b.fieldUpdates, budget)
	}
}

// applyDecoded applies ent, the next entity of d, to the fields of e.
// If ent couldn't be decoded completely, it panics afterwards.
func (e *Entity) applyDecoded(d *decodedPackets, ent *decodedEntity, budget *entityBudget) {
	updates := d.updates[d.appliedUpdates:ent.endUpdate]
	d.appliedUpdates = int(ent.endUpdate)

	if len(updates) != 1 || !e.setOwnNumber(updates[0]) {
		e.apply(updates, &d.fieldUpdates, budget)
	}

	if ent.failed {
		panic(d.packets[d.applied-1].failure)
	}
}

// apply sets the fields of e to the values of updates, which are in u, and fires their update handlers.
func (e *Entity) apply(updates []fieldUpdate, u *fieldUpdates, budget *entityBudget) {
	e.changed() // what was read before differs once a value is set, also if corrupt data panics before the end

	if len(e.polySerializers) < e.class.polyCount {
		e.growPolySerializers(budget)
	}

	var (
		fp       = &fieldPath{}
		state    = e.state          // holds the values of the fields next to fp
		handlers = e.handlersOf(fp) // the node above those of these fields
	)

	for i := range updates {
		up := &updates[i]

		if up.kind == kindPath {
			fp = &u.paths[up.value]
			state = e.stateOf(fp, budget)
			handlers = e.handlersOf(fp)

			continue
		}

		if uint(up.index) >= uint(len(state.state)) {
			path := fp.sibling(int32(up.index))
			if allocated, freed := state.grow(int(up.index), &path); allocated > 0 {
				budget.spendState(e, allocated, freed, &path)
			}
		}

		c := &state.state[up.index]

		if up.kind <= kindFloat32 && c.ref == numberTypes[up.kind] {
			c.bits = up.value
		} else {
			if up.kind != kindFields && c.fields() != nil {
				// Only in corrupt data: the fields below aren't replaced by a value, just the handlers get it.
				c = &cell{}
			}

			e.applyOther(c, up, u, fp, budget)

			handlers = e.handlersOf(fp) // a new polymorphic type changes them
		}

		if h := handlers.at(int(up.index)); h != nil {
			if up.kind == kindFields && len(h.handlers) > 0 {
				// The handlers get a copy of all elements, which isn't live: the entity doesn't hold it.
				path, copied := fp.sibling(int32(up.index)), c.fields().size()
				budget.spendState(e, copied, copied, &path)
			}

			e.changed() // for the reads of the handlers
			h.fire(c)
			e.changed() // for the values set after the handlers read them

			handlers = e.handlersOf(fp) // the fired ones may register others
		}
	}
}

// setOwnNumber is apply() for the update of a number among the entity's own fields (half of all entity updates
// only set one, e.g. a controller's m_nTickBase), if it's one that apply() would only set: the field has a number
// of the same type and no update handlers. It's false, and changes nothing, otherwise.
func (e *Entity) setOwnNumber(up fieldUpdate) bool {
	if up.kind > kindFloat32 || uint(up.index) >= uint(len(e.state.state)) || len(e.polySerializers) < e.class.polyCount {
		return false
	}

	c := &e.state.state[up.index]
	if c.ref != numberTypes[up.kind] || e.hasHandlers && e.handlers.at(int(up.index)) != nil {
		return false
	}

	e.changed()

	c.bits = up.value

	return true
}

// changed counts a change of the entity's values, or of the properties its names resolve to: what was read from
// it before may differ now. Handlers that read it (update handlers) must only be called after it.
func (e *Entity) changed() {
	e.version++
}

// applyOther sets c, which is next to the field at fp, to the value of up, of any kind.
func (e *Entity) applyOther(c *cell, up *fieldUpdate, u *fieldUpdates, fp *fieldPath, budget *entityBudget) {
	switch up.kind { //nolint:exhaustive // the others are numbers
	case kindVector:
		c.setVector(u.vectors[up.value])
	case kindOther:
		c.setOther(u.others[up.value])
	case kindFields:
		path := fp.sibling(int32(up.index))
		e.resize(c, int(up.value), &path, budget)
	case kindPoly:
		pu := u.others[up.value].(*polyUpdate)

		e.applyPolyUpdate(pu)
		c.setNumber(kindBool, boolBits(pu.ser != nil))
	default:
		c.setNumber(up.kind, up.value)
	}
}

// stateOf returns the state that holds the value of the field at fp.
func (e *Entity) stateOf(fp *fieldPath, budget *entityBudget) *fieldState {
	state, allocated, freed := e.state.below(fp)
	if allocated > 0 {
		budget.spendState(e, allocated, freed, fp)
	}

	return state
}

// handlersOf returns the node above that of the field at fp, nil if there is none.
func (e *Entity) handlersOf(fp *fieldPath) *handlerNode {
	if !e.hasHandlers {
		return nil
	}

	n := &e.handlers
	for _, z := range fp.path[:fp.last] {
		n = n.at(int(z))
	}

	return n
}

// resize sets the number of elements of the collection c, the field at fp.
func (e *Entity) resize(c *cell, size int, fp *fieldPath, budget *entityBudget) {
	s := c.fields()
	if s == nil {
		capacity := 0 // most collections stay empty
		if size > 0 {
			capacity = grownCap(0, size)
		}

		budget.spendState(e, capacity, 0, fp)
		c.setFields(make([]cell, size, capacity))

		return
	}

	switch {
	case size < len(s.state):
		// the nested field states of the removed elements are dropped
		budget.release(e, slotsOf(s.state[size:]))
		clear(s.state[size:])
	case size > cap(s.state):
		capacity := grownCap(cap(s.state), size)

		budget.spendState(e, capacity, cap(s.state), fp)
		s.state = append(make([]cell, 0, capacity), s.state...)
	}

	s.state = s.state[:size]
}

// growPolySerializers grows e.polySerializers to the polyCount of its class,
// which grows if the class's serializer is replaced by one with more polymorphic fields (see parser.ParsePacket()).
// The live budget is charged for the added slots, the allocated budget for the new slice.
func (e *Entity) growPolySerializers(budget *entityBudget) {
	allocated, freed := polySerializersSlots(e.class.polyCount), polySerializersSlots(len(e.polySerializers))

	if exceeded := budget.spendSlots(e, allocated, freed); exceeded != "" {
		_panicf("entities exceed the budget of %s per byte of entity data (class %d): corrupt demo", exceeded, e.class.classId)
	}

	ps := make([]*serializer, e.class.polyCount)
	copy(ps, e.polySerializers)
	e.polySerializers = ps
}

// dispatchUpdate fires the update handlers of the field at fp.
func (e *Entity) dispatchUpdate(fp *fieldPath) {
	if h := e.handlersOf(fp).at(int(fp.path[fp.last])); h != nil {
		h.fire(e.state.cell(fp))
	}
}

// entityBudget bounds entity decoding relative to the size of the entity data read so far
// (the bytes of the PacketEntities messages, see credit()),
// so a few bits of corrupt or crafted entity data can't make the parser allocate GBs or run for minutes.
// It has two parts, each bounded by base + perByte * (entity data bytes):
//
//   - live: the memory of the entities in parser.entities, in state slots (16 bytes):
//     the capacity of their state (see fieldState.slots()), plus entityFixedSlots and the polySerializers of each entity.
//     Slices that are replaced by larger ones and nested states that are dropped (shrinking collections) are credited back,
//     so an entity's charge (Entity.budgetSlots) is what it holds.
//     It's refunded when an entity is dropped from parser.entities (a new entity is created at its index),
//     so entity churn doesn't add up over long demos. Destroyed entities keep their state and stay in
//     parser.entities until their index is reused, so they're still charged.
//     The decoder's own budget (packetDecoder.budget) charges what it keeps (the decoded baselines it caches
//     and the polySerializers of its entities) as live slots, with its own limit, as it runs ahead of the applier
//     on another goroutine. So what both keep is bounded by twice the limit, besides the decoded messages
//     that wait to be applied (see maxFieldUpdates).
//   - work: what was decoded and allocated in total, never refunded - the instance baselines (in bytes)
//     and the allocated slots (the capacity of every allocation charged to live,
//     and the copies of collections that update handlers get for a new size). It bounds the CPU time:
//     re-creating an entity at the same index costs a few bytes of entity data,
//     but can decode a large baseline and allocate a lot of state each time.
//
// The limits are far above what real demos need, see the constants.
type entityBudget struct {
	liveSlots      int64
	allocatedSlots int64
	baselineBytes  int64

	maxLiveSlots      int64
	maxAllocatedSlots int64
	maxBaselineBytes  int64
}

// The limits, measured across 50 real demos (2023-2026, incl. POV, deathmatch and long matches) at every point of the parse.
// The ratios peak at the first entity message (the full snapshot of ~6 KB of entity data), the base covers that:
//   - live: at most 465,768 slots (~7 MiB), at most 7.6 slots per byte (1.3 after 256 KB of entity data).
//   - allocated: at most 10.1 slots per byte (2.4 after 256 KB), 15.2M slots in total (6381816.dem).
//   - baselines: at most 6.3 bytes per byte (1.4 after 256 KB), 8.7 MB in total.
//
// The allocated slots don't include the copies for update handlers. With handlers of every collection,
// 25 real demos stay at least 26x below the limit.
//
// With these constants, every demo stays at least 16.1x (live), 21.1x (allocated) and 33.5x (baselines)
// below the limit at every point of the parse.
const (
	entityBudgetBaseLiveSlots         = 1 << 20 // 16 MiB
	entityBudgetLiveSlotsPerByte      = 64
	entityBudgetBaseAllocatedSlots    = 1 << 20 // 16 MiB
	entityBudgetAllocatedSlotsPerByte = 128
	entityBudgetBaseBaselineBytes     = 4 << 20
	entityBudgetBaselineBytesPerByte  = 64

	// entityFixedSlots is charged for each entity (the Entity and its maps, without its state), in state slots.
	entityFixedSlots = 48
)

func newEntityBudget() entityBudget {
	return entityBudget{
		maxLiveSlots:      entityBudgetBaseLiveSlots,
		maxAllocatedSlots: entityBudgetBaseAllocatedSlots,
		maxBaselineBytes:  entityBudgetBaseBaselineBytes,
	}
}

// credit adds the budget for n bytes of entity data.
func (b *entityBudget) credit(n int) {
	b.maxLiveSlots += int64(n) * entityBudgetLiveSlotsPerByte
	b.maxAllocatedSlots += int64(n) * entityBudgetAllocatedSlotsPerByte
	b.maxBaselineBytes += int64(n) * entityBudgetBaselineBytesPerByte
}

// spendState records that allocated state slots were allocated (or are about to be) for e's update at fp,
// replacing slices with freed slots.
func (b *entityBudget) spendState(e *Entity, allocated, freed int, fp *fieldPath) {
	if exceeded := b.spendSlots(e, allocated, freed); exceeded != "" {
		_panicf("entity state exceeds the budget of %s per byte of entity data (path %v): corrupt or desynced demo bitstream",
			exceeded, fp.components())
	}
}

// spendEntity records the allocation of the entity e (see entityFixedSlots), incl. its new state
// and its polySerializers of the given length.
func (b *entityBudget) spendEntity(e *Entity, polySerializers int) {
	if exceeded := b.spendSlots(e, entityFixedSlots+cap(e.state.state)+polySerializersSlots(polySerializers), 0); exceeded != "" {
		_panicf("entities exceed the budget of %s per byte of entity data (class %d): corrupt demo", exceeded, e.class.classId)
	}
}

// polySerializersSlots returns the size of a polySerializers slice of length n in state slots (rounded up).
func polySerializersSlots(n int) int {
	return (n + 1) / 2
}

// spendSlots charges the allocated slots to the allocated slots,
// and to e (live) without the freed slots of the slices they replace.
// It returns which of them exceeds the budget, or "".
func (b *entityBudget) spendSlots(e *Entity, allocated, freed int) (exceeded string) {
	e.budgetSlots += int64(allocated - freed)
	b.liveSlots += int64(allocated - freed)
	b.allocatedSlots += int64(allocated)

	switch {
	case b.liveSlots > b.maxLiveSlots:
		return "live slots"
	case b.allocatedSlots > b.maxAllocatedSlots:
		return "allocated slots"
	}

	return ""
}

// release credits n live slots of e that were freed.
func (b *entityBudget) release(e *Entity, n int) {
	e.budgetSlots -= int64(n)
	b.liveSlots -= int64(n)
}

// refund releases the live slots of e, which was dropped from parser.entities.
func (b *entityBudget) refund(e *Entity) {
	b.liveSlots -= e.budgetSlots
	e.budgetSlots = 0
}

// spendBaseline records that a baseline of n bytes is decoded.
func (b *entityBudget) spendBaseline(n int, classID int32) {
	b.baselineBytes += int64(n)

	if b.baselineBytes > b.maxBaselineBytes {
		_panicf("decoded instance baselines exceed the budget of %d bytes per byte of entity data (class %d): corrupt demo",
			entityBudgetBaselineBytesPerByte, classID)
	}
}

// spendDecoded records that the decoder keeps n more live slots of what (of the class), see packetDecoder.budget:
// the decoded baselines it caches, one per class, so crafted baselines of many classes are bounded
// like the entities' state (#908), and the polySerializers of its entities.
// Across 92 real demos (2023-2026) the cache holds at most 33,907 slots (530 KiB), 118x below the limit at every point.
func (b *entityBudget) spendDecoded(n int64, what string, classID int32) {
	if b.liveSlots+n > b.maxLiveSlots {
		_panicf("%s exceed the budget of live slots per byte of entity data (class %d): corrupt demo", what, classID)
	}

	b.liveSlots += n
}

// ApplyPacketEntities applies the next message of decoded (see DecodePacketEntities()) to the entities.
//
// It returns an error if the message couldn't be decoded (e.g. corrupt data or a missing property,
// see PropertyNotFoundError). Panics of user callbacks (e.g. OnEntityCreated handlers) propagate,
// also if they are a PropertyNotFoundError of the callback's own lookups.
// The entities may be partially updated in both cases.
//
//nolint:gocognit,funlen
func (p *parser) ApplyPacketEntities(decoded any) (err error) {
	defer panics.RecoverDecode(&err)

	d := decoded.(*decodedPackets) //nolint:forcetypeassert

	packet, entities := d.next()
	if packet.ignored {
		return nil
	}

	if packet.full {
		p.appliedFullPackets++
	}

	p.entityBudget.credit(packet.size)

	p.tuplesCache = p.tuplesCache[:0]

	for i := range entities {
		var (
			ent = &entities[i]
			e   = p.entities.at(ent.index)
			op  stbridge.EntityOp
			re  *reentry
		)

		// The decoder knows all entities. One can only be missing here (or be the one before) if applying an earlier message
		// failed and parsing went on, see demoinfocs.WithIgnorePacketEntitiesPanic().
		if ent.cmd != entityCreate && (e == nil || e.class.classId != ent.classID) {
			_panicf("unable to find existing entity %d", ent.index)
		}

		switch ent.cmd {
		case entityCreate:
			// The server may reuse the index of an entity for a new one (new serial) without sending
			// a delete for the old one first (e.g. on round restarts). The old entity is gone either way -
			// destroy it so its OnDestroy handlers run and consumers don't keep using state bound to it
			// (e.g. a weapon's unique id, #601).
			old, create := e, d.nextCreate()
			if old != nil {
				if old.active && old.serial != create.serial {
					old.replaced = true
					old.destroy()

					p.tuplesCache = append(p.tuplesCache, tuple{ent: old, op: stbridge.EntityOpLeft | stbridge.EntityOpDeleted})
				}

				p.entityBudget.refund(old)
			}

			// The same serial means the same entity re-enters the PVS, also if no leave op was sent for it
			// (POV demos): keep the object, so everything bound to it stays (e.g. a weapon's Equipment), see OnEnterPVS.
			if old != nil && old.active && old.serial == create.serial && old.class == create.class {
				re = old.reenter(d, ent, create, &p.entityBudget)
				op = stbridge.EntityOpUpdated | stbridge.EntityOpEntered
			} else {
				e = p.createEntity(d, ent, create)
				op = stbridge.EntityOpCreated | stbridge.EntityOpEntered
			}
		case entityUpdate:
			op = stbridge.EntityOpUpdated

			// The entity left the PVS or was destroyed (destroy() clears inPVS too).
			if !e.inPVS {
				e.active = true
				e.inPVS = true
				op |= stbridge.EntityOpEntered
			}

			e.applyDecoded(d, ent, &p.entityBudget)

			if op&stbridge.EntityOpEntered != 0 {
				e.fireEnterPVS()
			}

			e.fireUpdateFinished()

			if op == stbridge.EntityOpUpdated {
				continue // the entity handlers don't get updates in the PVS, see OnEntity()
			}
		case entityDelete:
			if !e.active {
				continue // entity has already been destroyed
			}

			// also if the entity already left the PVS, the delete still destroys it
			op = stbridge.EntityOpLeft | stbridge.EntityOpDeleted

			e.destroy()
		case entityLeave:
			if !e.active || !e.inPVS {
				continue // entity has already been destroyed or left the PVS
			}

			op = stbridge.EntityOpLeft

			// the entity isn't destroyed, it may re-enter the PVS (see OnLeavePVS)
			e.leavePVS()
		}

		p.tuplesCache = append(p.tuplesCache, tuple{ent: e, op: op, reentry: re})
	}

	if packet.failure != nil {
		panic(packet.failure)
	}

	for _, t := range p.tuplesCache {
		e := t.ent

		for _, h := range p.entityHandlers {
			if err := h(e, t.op); err != nil {
				return err
			}
		}

		switch {
		case t.op&stbridge.EntityOpCreated != 0:
			e.fireInitialUpdateHandlers()
			e.fireUpdateFinished()
		case t.reentry != nil:
			e.fireReentry(t.reentry)
		}
	}

	return nil
}

// createEntity creates the entity of ent, which is in d, and fires the class's created-handlers
// and the entity's OnCreateFinished delegates. The caller refunded the live budget of the entity it replaces.
func (p *parser) createEntity(d *decodedPackets, ent *decodedEntity, create *decodedCreate) *Entity {
	e := newEntity(ent.index, create.serial, create.class)
	p.entities.set(ent.index, e)

	p.entityBudget.spendEntity(e, len(e.polySerializers))

	e.applyBaseline(create.baseline, &p.entityBudget)
	e.applyDecoded(d, ent, &p.entityBudget)

	// Fire created-handlers so update-handlers can be registered
	for _, h := range create.class.createdHandlers {
		(*h)(e)
	}

	// Fire all post-creation actions
	for _, f := range e.onCreateFinished {
		(*f)()
	}

	return e
}

// OnEntity registers a handler that will be called when an entity is created, enters or leaves the PVS
// or is deleted, also for the updates of an entity that (re-)enters the PVS. Not for the other updates
// (most entity updates): the parser's handler doesn't use them.
func (p *parser) OnEntity(h func(*Entity, stbridge.EntityOp) error) {
	p.entityHandlers = append(p.entityHandlers, h)
}
