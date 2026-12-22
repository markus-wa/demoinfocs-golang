package sendtables

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Corrupt data can update a field of a field with a value, and then the value.
func TestApply_ValueOfFieldWithFieldsBelow(t *testing.T) {
	value := &field{decoder: fieldDecoder{kind: decodeBits, bits: 32, typ: kindUint64}}
	e := &Entity{
		class: &ServerClass{serializer: &serializer{fields: []*field{value}}},
		state: newFieldState(),
	}

	var got []any

	onUpdate := PropertyUpdateHandler(func(v PropertyValue) { got = append(got, v.Any) })
	e.handlers.add([]int32{0}, &onUpdate)
	e.hasHandlers = true

	budget := newEntityBudget()
	updates := fieldUpdates{paths: []fieldPath{*pathOf(0, 3), *pathOf(0)}}
	e.apply([]fieldUpdate{
		{kind: kindPath, value: 0},
		{kind: kindUint64, index: 3, value: 5},
		{kind: kindPath, value: 1},
		{kind: kindUint64, index: 0, value: 7},
	}, &updates, &budget)

	assert.Equal(t, []any{uint64(7)}, got)
	assert.Equal(t, []any{nil, nil, nil, uint64(5), nil, nil, nil, nil}, e.state.get(pathOf(0)))
}

// readPaths adds to the updates before it, there may be any number of free slots behind those.
func TestReadPaths_AnyCapacity(t *testing.T) {
	t.Parallel()

	w := &bitWriter{}
	for range 3 {
		w.fieldPathOp(t, "PlusOne")
	}

	w.fieldPathOp(t, "PushOneLeftDeltaNRightNonZeroPack6Bits")
	w.bits(0, 6)
	w.fieldPathOp(t, "FieldPathEncodeFinish")

	read := func(u *fieldUpdates) []fieldUpdate {
		first := len(u.updates)

		r := newReader(append(w.buf, make([]byte, 8)...))
		defer r.release()

		u.readPaths(r)

		return u.updates[first:]
	}

	want := read(&fieldUpdates{})
	require.Len(t, want, 5, "3 fields, one below the last, and its path")

	for free := range 20 {
		assert.Equal(t, want, read(&fieldUpdates{updates: make([]fieldUpdate, 100, 100+free)}), "%d free slots", free)
	}
}

// If the first value below a field can't be read, nothing is stored below it.
func TestDecode_FailureAfterNewParent(t *testing.T) {
	t.Parallel()

	w := &bitWriter{}
	w.fieldPathOp(t, "PlusOne") // [0], the number of elements
	w.fieldPathOp(t, "PushTwoPack5LeftDeltaZero")
	w.bits(0, 5)
	w.bits(vecElemField, 5) // [0 0 vecElemField]
	w.fieldPathOp(t, "FieldPathEncodeFinish")
	w.varUint(3)

	e := newEntity(1, 1, vecTestClass(t))
	budget := newEntityBudget()

	requirePanicContaining(t, "insufficient buffer", func() {
		readFields(e, newReader(w.buf), &fieldUpdates{}, &budget)
	})

	assert.Equal(t, []any{nil, nil, nil}, e.state.get(pathOf(0)))
}

func TestUnreadPath(t *testing.T) {
	t.Parallel()

	u := fieldUpdates{
		paths: []fieldPath{*pathOf(0), *pathOf(4, 5, 0)},
		updates: []fieldUpdate{
			{kind: kindPath, value: 0},
			{kind: kindUint64, index: 3},
			{kind: kindPath, value: 1},
			{kind: kindUint64, index: 1},
			{kind: kindUnread, index: 2},
			{kind: kindUnread, index: 3},
		},
	}

	assert.Equal(t, []int32{4, 5, 2}, u.unreadPath())

	u.first = 5
	assert.Equal(t, []int32{3}, u.unreadPath(), "the paths of the entity before don't count")
}

// apply() counts a change of the entity before it sets values, and before and after each update handler it calls: a
// read in a handler, or after apply(), is never of the version of an earlier read with other values (see
// stbridge.Version).
func TestApply_ChangedBeforeHandlersAndAfter(t *testing.T) {
	value := &field{decoder: fieldDecoder{kind: decodeBits, bits: 32, typ: kindUint64}}
	e := &Entity{
		class: &ServerClass{serializer: &serializer{fields: []*field{value, value, value}}},
		state: newFieldState(),
	}

	var seen []uint64

	onUpdate := PropertyUpdateHandler(func(PropertyValue) { seen = append(seen, e.version) })
	e.handlers.add([]int32{0}, &onUpdate)
	e.handlers.add([]int32{2}, &onUpdate)
	e.hasHandlers = true

	budget := newEntityBudget()
	e.apply([]fieldUpdate{
		{kind: kindUint64, index: 0, value: 5},
		{kind: kindUint64, index: 1, value: 6},
		{kind: kindUint64, index: 2, value: 7},
	}, &fieldUpdates{}, &budget)

	require.Len(t, seen, 2)
	assert.Positive(t, seen[0])
	assert.Greater(t, seen[1], seen[0])
	assert.Greater(t, e.version, seen[1])
}

// apply() also counts the change when corrupt data makes it panic after a handler read the entity:
// with IgnorePacketEntitiesPanic, parsing goes on, and a read then must not be of the handler's version.
func TestApply_ChangedWhenItPanics(t *testing.T) {
	value := &field{decoder: fieldDecoder{kind: decodeBits, bits: 32, typ: kindUint64}}
	e := &Entity{
		class: &ServerClass{serializer: &serializer{fields: []*field{value, value}}},
		state: newFieldState(),
	}

	var seen uint64

	onUpdate := PropertyUpdateHandler(func(PropertyValue) { seen = e.version })
	e.handlers.add([]int32{0}, &onUpdate)
	e.hasHandlers = true

	budget := entityBudget{} // the state growing for index 100 exceeds it
	assert.Panics(t, func() {
		e.apply([]fieldUpdate{
			{kind: kindUint64, index: 0, value: 5},
			{kind: kindUint64, index: 1, value: 6},
			{kind: kindUint64, index: 100, value: 7},
		}, &fieldUpdates{}, &budget)
	})

	assert.Positive(t, seen)
	assert.Greater(t, e.version, seen)
}

// setOwnNumber() changes an entity like apply() with the same update does, or, if it's false, not at all.
func TestSetOwnNumber_LikeApply(t *testing.T) {
	t.Parallel()

	number := &field{decoder: fieldDecoder{kind: decodeBits, bits: 32, typ: kindUint32}}

	type handler struct {
		path       []int32
		unregister bool
	}

	newTestEntity := func(polyCount int, handlers []handler, log *[]string) *Entity {
		e := &Entity{
			class: &ServerClass{serializer: &serializer{fields: []*field{number, number, number}}},
			state: newFieldState(),
		}

		budget := newEntityBudget()
		e.apply([]fieldUpdate{{kind: kindUint32, index: 0, value: 1}, {kind: kindFloat32, index: 1, value: 2}}, &fieldUpdates{}, &budget)
		e.class.polyCount = polyCount // a later schema added polymorphic fields

		for _, h := range handlers {
			onUpdate := PropertyUpdateHandler(func(v PropertyValue) { *log = append(*log, fmt.Sprint(h.path, v.Any)) })
			e.handlers.add(h.path, &onUpdate)
			e.hasHandlers = true

			if h.unregister {
				e.handlers.remove(&onUpdate, func(PropertyValue) {})
			}
		}

		return e
	}

	tests := []struct {
		name      string
		up        fieldUpdate
		polyCount int
		handlers  []handler
		set       bool
	}{
		{name: "number", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, set: true},
		{name: "float", up: fieldUpdate{kind: kindFloat32, index: 1, value: 8}, set: true},
		{name: "handler of another field", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, handlers: []handler{{path: []int32{1}}}, set: true},
		{name: "other type", up: fieldUpdate{kind: kindInt32, index: 0, value: 7}},
		{name: "no value yet", up: fieldUpdate{kind: kindUint32, index: 2, value: 7}},
		{name: "after the state", up: fieldUpdate{kind: kindUint32, index: 5, value: 7}},
		{name: "not a number", up: fieldUpdate{kind: kindFields, index: 0, value: 2}},
		{name: "handler", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, handlers: []handler{{path: []int32{0}}}},
		{name: "handler below", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, handlers: []handler{{path: []int32{0, 1}}}},
		{name: "unregistered handler", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, handlers: []handler{{path: []int32{0}, unregister: true}}},
		{name: "new polymorphic fields", up: fieldUpdate{kind: kindUint32, index: 0, value: 7}, polyCount: 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var fastLog, applyLog []string

			fast, applied, before := newTestEntity(tc.polyCount, tc.handlers, &fastLog),
				newTestEntity(tc.polyCount, tc.handlers, &applyLog), newTestEntity(tc.polyCount, nil, nil)

			set := fast.setOwnNumber(tc.up)
			require.Equal(t, tc.set, set)

			if !set {
				assert.Equal(t, before.state.values(), fast.state.values())
				assert.Equal(t, before.version, fast.version)

				budget := newEntityBudget()
				fast.apply([]fieldUpdate{tc.up}, &fieldUpdates{}, &budget)
			}

			budget := newEntityBudget()
			applied.apply([]fieldUpdate{tc.up}, &fieldUpdates{}, &budget)

			assert.Equal(t, applied.state.values(), fast.state.values())
			assert.Equal(t, applied.version, fast.version)
			assert.Equal(t, applyLog, fastLog)
		})
	}
}
