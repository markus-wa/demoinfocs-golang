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

// inRangePathsBaseline returns a 4 MB baseline of field paths that keep their index in [0, 1000]:
// PlusOne up to 1000, then back to 0 with NonTopoComplex, repeated.
func inRangePathsBaseline(t *testing.T) []byte {
	t.Helper()

	const top = 1000

	plusOne, plusOneBits := fieldPathOpCode(t, "PlusOne")

	w := &bitWriter{}
	w.bits(plusOne, plusOneBits) // the index starts at -1

	for len(w.buf) < corruptBaselineSize {
		for range top {
			w.bits(plusOne, plusOneBits)
		}

		w.fieldPathOp(t, "NonTopoComplex")
		w.bits(1, 1)         // the index changes
		w.varUint(2*top - 1) // zigzag of -top
	}

	return w.buf[:corruptBaselineSize]
}
