package sendtables

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

const corruptBaselineSize = 4 << 20

// A corrupt or crafted baseline can have one field path per bit, they mustn't all be read before the parse fails (#873, #903, #907).
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestCorruptBaseline_FailsWithoutReadingAllPaths(t *testing.T) {
	for _, tc := range []struct {
		name     string
		baseline func(t *testing.T) []byte
		contains string
	}{
		{"zeros", func(*testing.T) []byte { return make([]byte, corruptBaselineSize) }, "out of range [0, 65536]"},
		{"indices in range", inRangePathsBaseline, fmt.Sprintf("limit of %d field updates", maxFieldUpdates)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := budgetTestParser(t)
			p.SetInstanceBaseline(0, tc.baseline(t))

			m := entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true})

			var before, after runtime.MemStats

			runtime.ReadMemStats(&before)
			err := p.OnPacketEntities(m)
			runtime.ReadMemStats(&after)

			assertBudgetExceeded(t, err, tc.contains)
			assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(100), "MB allocated")
		})
	}
}

// inRangePathsBaseline returns a 4 MB baseline of field paths that keep their index in [0, 1000), see inRangePaths().
func inRangePathsBaseline(t *testing.T) []byte {
	t.Helper()

	const top = 1000

	w := &bitWriter{}
	w.inRangePaths(t, 8*corruptBaselineSize, top) // at least 1 bit each

	return w.buf[:corruptBaselineSize]
}

// inRangePaths writes n field paths of depth 1 with indices in [0, top): 0, 1, …, top-1, 0, 1, …
// PlusOne counts up (the first path's index is 0 as it starts at -1), NonTopoComplex goes back to 0.
func (w *bitWriter) inRangePaths(t *testing.T, n, top int) {
	t.Helper()

	plusOne, plusOneBits := fieldPathOpCode(t, "PlusOne")

	for i := range n {
		if i > 0 && i%top == 0 {
			w.fieldPathOp(t, "NonTopoComplex")
			w.bits(1, 1)                 // the index changes
			w.varUint(uint64(2*top - 3)) // zigzag of -(top-1)
		} else {
			w.bits(plusOne, plusOneBits)
		}
	}
}

// Decoded baselines are cached per class, crafted ones of many classes mustn't keep GBs (#908).
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestDecodedBaselines_AreCharged(t *testing.T) {
	const (
		classes = 64
		fields  = 1000
		updates = 500_000 // in a baseline of 125 KB, 8 MiB decoded
	)

	ser := newSerializer("CBools", 0)

	for i := range fields {
		f := &field{varName: fmt.Sprint("m_b", i), varType: "bool", fieldType: newFieldType("bool"), polySerializerID: -1}
		f.setModel(fieldModelSimple)
		ser.addField(f)
	}

	w := &bitWriter{}
	w.inRangePaths(t, updates, fields)
	w.fieldPathOp(t, "FieldPathEncodeFinish")

	for range updates {
		w.bits(0, 1)
	}

	p := budgetTestParser(t)
	ops := make([]entityOp, classes)

	for i := range ops {
		id := int32(2 + i)
		p.classesById[id] = &ServerClass{
			classId:     id,
			name:        fmt.Sprint("CBools", i),
			serializer:  ser,
			fpNameCache: &fpNameTreeCache{},
			fpFlatCache: make(map[uint64]string),
		}
		p.SetInstanceBaseline(int(id), w.buf)
		ops[i] = entityOp{index: int32(i), serial: 1, classID: uint64(id), noArr: true}
	}

	m := entitiesMsg(t, 1024, ops...)

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	err := p.OnPacketEntities(m)
	runtime.ReadMemStats(&after)

	assertBudgetExceeded(t, err, "decoded instance baselines exceed the budget of live slots")
	assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(100), "MB allocated")
}
