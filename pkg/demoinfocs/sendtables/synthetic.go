package sendtables

import (
	"fmt"
	"slices"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// Synthetic entities are real *Entity values whose class has a flat serializer of simple fields,
// each named with the full (dotted) property name. Names resolve through the exact-name lookup of
// serializer.getFieldPathForName, so all Entity methods work unchanged.
// They are only used by tests, via internal/stfake, which also keeps track of each entity's parser.

func init() {
	stbridge.NewSyntheticParser = func(classes []string) any {
		return newSyntheticParser(classes)
	}
	stbridge.NewEntity = func(p any, class string, id, serial int, names []string, values []any) any {
		return newSyntheticEntity(parserOrNil(p), class, id, serial, names, values)
	}
	stbridge.Create = func(entity, p any) {
		syntheticCreate(entity.(*Entity), parserOrNil(p))
	}
	stbridge.Set = func(entity, p any, names []string, values []any, fire, finish bool) {
		syntheticSet(entity.(*Entity), parserOrNil(p), names, values, fire, finish)
	}
	stbridge.Destroy = func(entity, p any, replaced bool) {
		syntheticDestroy(entity.(*Entity), parserOrNil(p), replaced)
	}
	stbridge.Leave = func(entity, p any) {
		syntheticLeave(entity.(*Entity), parserOrNil(p))
	}
}

// parserOrNil returns p as *parser, nil if p is nil. It panics if p is a non-nil value of another type.
func parserOrNil(p any) *parser {
	if p == nil {
		return nil
	}

	return p.(*parser)
}

// syntheticPositionProps are declared by every synthetic entity, Position() needs them.
var syntheticPositionProps = []string{propCellX, propCellY, propCellZ, propVecX, propVecY, propVecZ}

func newSyntheticClass(id int32, name string) *ServerClass {
	return &ServerClass{
		classId:     id,
		name:        name,
		serializer:  newSerializer(name, 0),
		fpNameCache: &fpNameTreeCache{},
		fpFlatCache: make(map[uint64]string),
	}
}

func newSyntheticParser(classes []string) *parser {
	p := newParser()

	for i, name := range classes {
		if p.classesByName[name] != nil {
			_panicf("synthetic parser: duplicate server-class %q", name)
		}

		c := newSyntheticClass(int32(i), name)
		p.classesById[c.classId] = c
		p.classesByName[name] = c
	}

	return p
}

// newSyntheticEntity returns a new synthetic entity. p may be nil.
func newSyntheticEntity(p *parser, className string, id, serial int, names []string, values []any) *Entity {
	classID := int32(-1)

	if p != nil {
		registered := p.classesByName[className]
		if registered == nil {
			_panicf("synthetic entity: unknown server-class %q", className)
		}

		classID = registered.classId
	}

	// Each entity gets its own copy of the class: all props must be declared before the first lookup,
	// lookups cache negative results (serializer.fieldNameChecks, Entity.fpNoop).
	c := newSyntheticClass(classID, className)

	for _, name := range names {
		c.addSyntheticField(name)
	}

	for _, name := range syntheticPositionProps {
		if c.serializer.fieldIndexes[name] == nil {
			c.addSyntheticField(name)
		}
	}

	e := newEntity(int32(id), int32(serial), c)

	syntheticSet(e, nil, names, values, false, false)

	return e
}

func (c *ServerClass) addSyntheticField(name string) {
	if c.serializer.fieldIndexes[name] != nil {
		_panicf("synthetic entity: property %q declared twice", name)
	}

	c.serializer.addField(&field{
		varName:          name,
		name:             name,
		model:            fieldModelSimple,
		polySerializerID: -1,
	})
}

func fireSyntheticEntityHandlers(p *parser, e *Entity, op stbridge.EntityOp) {
	if p == nil {
		return
	}

	for _, h := range p.entityHandlers {
		if err := h(e, op); err != nil {
			panic(fmt.Sprintf("entity handler returned an error for entity %d (%v): %v", e.index, op, err))
		}
	}
}

// syntheticCreate mirrors parser.OnPacketEntities for a newly created entity.
// The created-handlers of p's class (if p isn't nil) fire, not those of the entity's own class copy.
func syntheticCreate(e *Entity, p *parser) {
	createdHandlers := e.class.createdHandlers
	if p != nil {
		createdHandlers = p.classesByName[e.class.name].createdHandlers
	}

	for _, h := range createdHandlers {
		(*h)(e)
	}

	for _, f := range e.onCreateFinished {
		(*f)()
	}

	fireSyntheticEntityHandlers(p, e, stbridge.EntityOpCreated|stbridge.EntityOpEntered)

	e.fireInitialUpdateHandlers()
	e.fireUpdateFinished()
}

// syntheticSet sets the given values in field-path order, like Entity.readFields does.
// With finish, it mirrors parser.OnPacketEntities for an updated entity.
func syntheticSet(e *Entity, p *parser, names []string, values []any, fire, finish bool) {
	if len(names) != len(values) {
		_panicf("synthetic entity: %d property names but %d values", len(names), len(values))
	}

	type update struct {
		index int
		value any
	}

	updates := make([]update, 0, len(names))

	for i, name := range names {
		fi := e.class.serializer.fieldIndexes[name]
		if fi == nil {
			_panicf("synthetic entity %d: property %q isn't declared", e.index, name)
		}

		updates = append(updates, update{index: fi.index, value: values[i]})
	}

	// stable: the last value wins if a property is set more than once
	slices.SortStableFunc(updates, func(a, b update) int {
		return a.index - b.index
	})

	// Like parser.OnPacketEntities, an update re-activates a destroyed entity and brings back an entity that left
	// the PVS before its fields are read, also without finish (so Destroy and Leave work again afterwards).
	// Only finish fires the entity handlers (Entered).
	op := stbridge.EntityOpUpdated

	if !e.inPVS { // destroy() clears inPVS too
		e.active = true
		e.inPVS = true
		op |= stbridge.EntityOpEntered
	}

	fp := newFieldPath()
	defer fp.release()

	for _, u := range updates {
		fp.path[0] = u.index
		_, _ = e.state.set(fp, u.value)

		if fire && e.hasHandlers {
			e.dispatchUpdate(fp, u.value)
		}
	}

	if !finish {
		return
	}

	e.fireUpdateFinished()

	fireSyntheticEntityHandlers(p, e, op)
}

// syntheticDestroy mirrors parser.OnPacketEntities for a deleted entity,
// with replaced for one whose index is reused for a new entity (see Entity.Replaced()).
func syntheticDestroy(e *Entity, p *parser, replaced bool) {
	if !e.active {
		return // entity has already been destroyed
	}

	e.replaced = replaced
	e.destroy()
	fireSyntheticEntityHandlers(p, e, stbridge.EntityOpLeft|stbridge.EntityOpDeleted)
}

// syntheticLeave mirrors parser.OnPacketEntities for an entity that leaves the PVS without being deleted.
func syntheticLeave(e *Entity, p *parser) {
	if !e.active || !e.inPVS {
		return // entity has already been destroyed or left the PVS
	}

	e.leavePVS()
	fireSyntheticEntityHandlers(p, e, stbridge.EntityOpLeft)
}
