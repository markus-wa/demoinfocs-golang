package sendtables

import "math"

// fieldState holds the values of one level of an entity's fields: those of a serializer's fields or an array's elements.
// It's indexed by the component of the field path at that level.
type fieldState struct {
	state []cell
}

// cell holds the value of a field. Numbers are held as bits, so updating them doesn't allocate.
type cell struct {
	// bits of a number.
	bits uint64
	// ref is the type of a number (one of numberTypes) or holds the value of another type. Nil if there's no value.
	ref *valueRef
}

// valueKind is the type of a field's value.
type valueKind uint8

const (
	kindBool valueKind = iota
	kindInt32
	kindUint32
	kindUint64
	kindFloat32
	kindVector // valueRef.vector
	kindOther  // valueRef.other: string, []byte, []float32
	kindFields // valueRef.fields

	// Only for updates, see fieldUpdate.

	kindPoly   // *polyUpdate in fieldUpdates.others
	kindUnread // no value yet
	kindPath   // not a value: the next updates are those of fields next to that at a path in fieldUpdates.paths
)

// numberTypes are the refs of cells with numbers.
var numberTypes = [...]*valueRef{
	kindBool:    {kind: kindBool},
	kindInt32:   {kind: kindInt32},
	kindUint32:  {kind: kindUint32},
	kindUint64:  {kind: kindUint64},
	kindFloat32: {kind: kindFloat32},
}

// valueRef is the type of a cell's value, and the value if it isn't a number.
type valueRef struct {
	kind   valueKind
	vector [3]float32
	other  any
	fields fieldState
}

// value returns the value as properties expose it, nil if there is none.
// That of fields below (e.g. an array) is a []any with a copy of their values.
func (c cell) value() any {
	if c.ref == nil {
		return nil
	}

	switch c.ref.kind { //nolint:exhaustive // the others are only for updates
	case kindBool:
		return c.bits != 0
	case kindInt32:
		return int32(c.bits)
	case kindUint32:
		return uint32(c.bits)
	case kindUint64:
		return c.bits
	case kindFloat32:
		return math.Float32frombits(uint32(c.bits))
	case kindVector:
		return c.ref.vector
	case kindOther:
		return c.ref.other
	case kindFields:
		return c.ref.fields.values()
	}

	return nil
}

// uint64Value is c.value().(uint64) without boxing the value, false if there is none (also if c is nil).
// Like PropertyValue.Uint64() it panics if the value is of another type.
func (c *cell) uint64Value() (uint64, bool) {
	if c != nil && c.ref == numberTypes[kindUint64] {
		return c.bits, true
	}

	return valueAs[uint64](c)
}

// float32Value is c.value().(float32) without boxing the value, see uint64Value().
func (c *cell) float32Value() (float32, bool) {
	if c != nil && c.ref == numberTypes[kindFloat32] {
		return math.Float32frombits(uint32(c.bits)), true
	}

	return valueAs[float32](c)
}

// valueAs is c.value().(T), false if c is nil or has no value.
func valueAs[T any](c *cell) (T, bool) {
	var v any
	if c != nil {
		v = c.value()
	}

	if v == nil {
		var zero T

		return zero, false
	}

	return v.(T), true
}

// values returns the values of the fields in s, see cell.value().
func (s *fieldState) values() []any {
	values := make([]any, len(s.state))
	for i, c := range s.state {
		values[i] = c.value()
	}

	return values
}

// size returns the number of values that values() copies.
func (s *fieldState) size() int {
	n := len(s.state)

	for i := range s.state {
		if nested := s.state[i].fields(); nested != nil {
			n += nested.size()
		}
	}

	return n
}

// fields returns the state of the fields below the cell, nil if there are none.
func (c *cell) fields() *fieldState {
	if c.ref == nil || c.ref.kind != kindFields {
		return nil
	}

	return &c.ref.fields
}

// setFields replaces the value by the state of the fields below the cell.
func (c *cell) setFields(state []cell) *fieldState {
	c.ref = &valueRef{kind: kindFields, fields: fieldState{state: state}}

	return &c.ref.fields
}

func (c *cell) setNumber(kind valueKind, bits uint64) {
	c.ref = numberTypes[kind]
	c.bits = bits
}

func (c *cell) setVector(v [3]float32) {
	if c.ref == nil || c.ref.kind != kindVector {
		c.ref = &valueRef{kind: kindVector}
	}

	c.ref.vector = v
}

func (c *cell) setOther(v any) {
	if c.ref == nil || c.ref.kind != kindOther {
		c.ref = &valueRef{kind: kindOther}
	}

	c.ref.other = v
}

// set sets a value of any type, nil removes it. It doesn't replace the state of fields below the cell.
func (c *cell) set(v any) {
	if c.fields() != nil {
		return
	}

	switch v := v.(type) {
	case nil:
		*c = cell{}
	case bool:
		c.setNumber(kindBool, boolBits(v))
	case int32:
		c.setNumber(kindInt32, uint64(uint32(v)))
	case uint32:
		c.setNumber(kindUint32, uint64(v))
	case uint64:
		c.setNumber(kindUint64, v)
	case float32:
		c.setNumber(kindFloat32, uint64(math.Float32bits(v)))
	case [3]float32:
		c.setVector(v)
	default:
		c.setOther(v)
	}
}

func boolBits(b bool) uint64 {
	if b {
		return 1
	}

	return 0
}

// newFieldStateSlots is the number of slots newFieldState() allocates.
const newFieldStateSlots = 16

func newFieldState() *fieldState {
	return &fieldState{state: make([]cell, 8, newFieldStateSlots)}
}

// maxFieldIndex bounds decoded field-path components and variable-collection sizes,
// so a single update allocates at most 1 MiB of state (see also entityBudget).
// Anything larger means a corrupt or desynced bitstream.
// The largest index / size across 50 real demos is ~3k (CSmokeGrenadeProjectile.m_VoxelFrameData),
// the limit leaves room for larger voxel data.
const maxFieldIndex = 1 << 16

func validateFieldIndex(z int, fp *fieldPath) {
	if z < 0 || z > maxFieldIndex {
		_panicf("field path component %d out of range [0, %d] (path %v): corrupt or desynced demo bitstream", z, maxFieldIndex, fp.components())
	}
}

// cell returns the cell at fp, nil if there is none.
func (s *fieldState) cell(fp *fieldPath) *cell {
	for i := 0; ; i++ {
		z := int(fp.path[i])
		if z >= len(s.state) {
			return nil
		}

		c := &s.state[z]
		if i == int(fp.last) {
			return c
		}

		s = c.fields()
		if s == nil {
			return nil
		}
	}
}

// get returns the value at fp, nil if there is none, see cell.value().
func (s *fieldState) get(fp *fieldPath) any {
	c := s.cell(fp)
	if c == nil {
		return nil
	}

	return c.value()
}

// set sets the value at fp.
// It returns the number of slots it allocated (incl. nested field states) and the number of slots
// of the slices it replaced (which are freed), see entityBudget.
// It never replaces nested field states: a value isn't stored where one is already.
func (s *fieldState) set(fp *fieldPath, v any) (allocated, freed int) {
	parent, allocated, freed := s.below(fp)
	z := int(fp.path[fp.last])

	if z >= len(parent.state) {
		a, f := parent.grow(z, fp)
		allocated += a
		freed += f
	}

	parent.state[z].set(v)

	return allocated, freed
}

// below returns the state that holds the last component of fp, creating the ones on the way, which replaces values there.
// See set() for allocated and freed.
func (s *fieldState) below(fp *fieldPath) (parent *fieldState, allocated, freed int) {
	for _, component := range fp.path[:fp.last] {
		z := int(component)
		if uint(z) >= uint(len(s.state)) {
			a, f := s.grow(z, fp)
			allocated += a
			freed += f
		}

		c := &s.state[z]

		s = c.fields()
		if s == nil {
			// a value has no slots of its own
			s = c.setFields(newFieldState().state)
			allocated += newFieldStateSlots
		}
	}

	return s, allocated, freed
}

// grow makes z, a component of fp, a valid index of s. See set() for allocated and freed.
func (s *fieldState) grow(z int, fp *fieldPath) (allocated, freed int) {
	validateFieldIndex(z, fp)

	if z+2 <= cap(s.state) {
		// Re-slice to update the length without allocating new memory
		s.state = s.state[:z+1]

		return 0, 0
	}

	newSlice := make([]cell, z+1, grownCap(cap(s.state), z+2))
	copy(newSlice, s.state)
	allocated, freed = cap(newSlice), cap(s.state)
	s.state = newSlice

	return allocated, freed
}

// slots returns the number of slots of s, incl. its nested field states, see entityBudget.
func (s *fieldState) slots() int {
	return cap(s.state) + slotsOf(s.state)
}

// slotsOf returns the number of slots of the field states in cells, see fieldState.slots().
func slotsOf(cells []cell) (n int) {
	for i := range cells {
		if nested := cells[i].fields(); nested != nil {
			n += nested.slots()
		}
	}

	return n
}

// Len, Uint64 and Bool implement stbridge.Array.

func (s *fieldState) Len() int {
	return len(s.state)
}

// Uint64 returns element i of an array of uint64, false if it has no value. It panics if it has another type.
func (s *fieldState) Uint64(i int) (uint64, bool) {
	c := &s.state[i]
	if c.ref == nil {
		return 0, false
	}

	if c.ref != numberTypes[kindUint64] {
		_panicf("array element %d isn't a uint64: %v", i, c.value())
	}

	return c.bits, true
}

// Bool reports whether element i is true, false if it has no value or another type.
func (s *fieldState) Bool(i int) bool {
	c := &s.state[i]

	return c.ref == numberTypes[kindBool] && c.bits != 0
}

// maxStateCap bounds the capacity grownCap() doubles to: no index or collection size is larger than maxFieldIndex,
// set() needs at most one more slot.
const maxStateCap = maxFieldIndex + 2

// grownCap returns the capacity of a state slice that grows from capacity old and must hold need slots.
// It doubles like append(), so slices that grow one slot at a time are reallocated O(log n) times,
// but not beyond maxStateCap (unless need is larger).
func grownCap(old, need int) int {
	return max(need, 8, min(2*old, maxStateCap))
}
