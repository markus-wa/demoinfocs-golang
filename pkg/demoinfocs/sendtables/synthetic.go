package sendtables

import (
	"fmt"
	"slices"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
)

// Synthetic entities are real *Entity values whose class has a flat serializer of simple fields,
// each named with the full (dotted) property name. Names resolve through the exact-name lookup of
// serializer.getFieldPathForName, so all Entity methods work unchanged.
// A property declared with a []any value is a variable-length array; properties named like its elements
// (e.g. m_hMyWeapons.0000) are those elements, if they're declared after it.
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

	for i, name := range names {
		if fp := newFieldPath(); c.getFieldPathForName(fp, name, nil) && fp.last > 0 {
			continue // an array's element
		}

		_, isArray := values[i].([]any)
		c.addSyntheticField(name, isArray)
	}

	// Every synthetic entity declares the positionProps, Position() needs them.
	for _, name := range positionProps {
		if _, declared := c.serializer.fieldIndexes()[name]; !declared {
			c.addSyntheticField(name, false)
		}
	}

	e := newEntity(int32(id), int32(serial), c)

	syntheticSet(e, nil, names, values, false, false)

	return e
}

func (c *ServerClass) addSyntheticField(name string, isArray bool) {
	if _, declared := c.serializer.fieldIndexes()[name]; declared {
		_panicf("synthetic entity: property %q declared twice", name)
	}

	model := fieldModelSimple
	if isArray {
		model = fieldModelVariableArray
	}

	c.serializer.addField(&field{
		varName:          name,
		name:             name,
		model:            model,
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

// syntheticCreate mirrors parser.ApplyPacketEntities for a newly created entity.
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

// syntheticSet sets the given values in field-path order, like Entity.apply does.
// With finish, it mirrors parser.ApplyPacketEntities for an updated entity.
func syntheticSet(e *Entity, p *parser, names []string, values []any, fire, finish bool) {
	if len(names) != len(values) {
		_panicf("synthetic entity: %d property names but %d values", len(names), len(values))
	}

	type update struct {
		fp    *fieldPath
		value any
	}

	updates := make([]update, 0, len(names))

	for i, name := range names {
		fp := newFieldPath()
		if !e.class.getFieldPathForName(fp, name, nil) {
			_panicf("synthetic entity %d: property %q isn't declared", e.index, name)
		}

		updates = append(updates, update{fp: fp, value: values[i]})
	}

	// stable: the last value wins if a property is set more than once
	slices.SortStableFunc(updates, func(a, b update) int {
		return slices.Compare(a.fp.path[:a.fp.last+1], b.fp.path[:b.fp.last+1])
	})

	// Like parser.ApplyPacketEntities, an update re-activates a destroyed entity and brings back an entity that left
	// the PVS before its fields are read, also without finish (so Destroy and Leave work again afterwards).
	// Only finish fires the entity handlers (Entered).
	op := stbridge.EntityOpUpdated

	if !e.inPVS { // destroy() clears inPVS too
		e.active = true
		e.inPVS = true
		op |= stbridge.EntityOpEntered
	}

	for _, u := range updates {
		if elems, ok := u.value.([]any); ok {
			e.setSyntheticArray(u.fp, elems)
		} else {
			_, _ = e.state.set(u.fp, u.value)
		}

		e.changed()

		if fire && e.hasHandlers {
			e.dispatchUpdate(u.fp)
		}
	}

	if !finish {
		return
	}

	e.fireUpdateFinished()

	if op != stbridge.EntityOpUpdated { // see parser.OnEntity()
		fireSyntheticEntityHandlers(p, e, op)
	}
}

// setSyntheticArray resizes the array at fp to the length of elems and sets its elements that aren't nil,
// like an entity packet that updates the array's length and these elements.
func (e *Entity) setSyntheticArray(fp *fieldPath, elems []any) {
	c := e.state.cell(fp)
	if c == nil || c.fields() == nil {
		_, _ = e.state.set(fp, nil) // makes room for c
		c = e.state.cell(fp)
		c.setFields(nil)
	}

	arr := c.fields()
	resized := make([]cell, len(elems))
	copy(resized, arr.state)

	for i, v := range elems {
		if v != nil {
			resized[i] = cell{}
			resized[i].set(v)
		}
	}

	arr.state = resized
}

// syntheticDestroy mirrors parser.ApplyPacketEntities for a deleted entity,
// with replaced for one whose index is reused for a new entity (see Entity.Replaced()).
func syntheticDestroy(e *Entity, p *parser, replaced bool) {
	if !e.active {
		return // entity has already been destroyed
	}

	e.replaced = replaced
	e.destroy()
	fireSyntheticEntityHandlers(p, e, stbridge.EntityOpLeft|stbridge.EntityOpDeleted)
}

// syntheticLeave mirrors parser.ApplyPacketEntities for an entity that leaves the PVS without being deleted.
func syntheticLeave(e *Entity, p *parser) {
	if !e.active || !e.inPVS {
		return // entity has already been destroyed or left the PVS
	}

	e.leavePVS()
	fireSyntheticEntityHandlers(p, e, stbridge.EntityOpLeft)
}
