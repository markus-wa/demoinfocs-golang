package sendtables

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A corrupt or crafted baseline can have one field path per bit, they mustn't all be read before the parse fails (#873, #903).
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestCorruptBaseline_FailsWithoutReadingAllPaths(t *testing.T) {
	const size = 4 << 20

	for _, tc := range []struct {
		name     string
		baseline func(t *testing.T) []byte
	}{
		{"zeros", func(*testing.T) []byte { return make([]byte, size) }},
		{"indices in range", inRangePathsBaseline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := budgetTestParser(t)
			p.SetInstanceBaseline(0, tc.baseline(t))

			m := entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true})

			var before, after runtime.MemStats

			runtime.ReadMemStats(&before)
			err := p.OnPacketEntities(m)
			runtime.ReadMemStats(&after)

			assertBudgetExceeded(t, err, "more than 65536 field paths")
			assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(100), "MB allocated")
		})
	}
}

// inRangePathsBaseline returns a 4 MB baseline of field paths that keep their index in [0, maxFieldIndex]:
// PlusOne up to maxFieldIndex, then back to 0 with NonTopoComplex, repeated.
func inRangePathsBaseline(t *testing.T) []byte {
	t.Helper()

	const size = 4 << 20

	plusOne, nonTopoComplex := opCode(t, "PlusOne"), opCode(t, "NonTopoComplex")

	w := &bitWriter{}
	w.bits(plusOne.v, plusOne.n) // the index starts at -1

	for len(w.buf) < size-16 {
		for range maxFieldIndex {
			w.bits(plusOne.v, plusOne.n)
		}

		w.bits(nonTopoComplex.v, nonTopoComplex.n)
		w.bits(1, 1)                   // the index changes
		w.varUint(2*maxFieldIndex - 1) // zigzag of -maxFieldIndex
	}

	return w.buf[:size]
}

type code struct {
	v uint64
	n int
}

// opCode returns the huffman code of the field path op with the given name, see bitWriter.fieldPathOp().
func opCode(t *testing.T, name string) code {
	t.Helper()

	w := &bitWriter{}
	w.fieldPathOp(t, name)

	var v uint64
	for i, b := range w.buf {
		v |= uint64(b) << (8 * i)
	}

	return code{v, w.n}
}
