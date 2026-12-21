package sendtables

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A corrupt baseline of zeros has one field path per bit, they mustn't all be read before the parse fails (#873).
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestCorruptBaseline_ZerosFailWithoutReadingAllPaths(t *testing.T) {
	p := budgetTestParser(t)
	p.SetInstanceBaseline(0, make([]byte, 4<<20))

	m := entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true})

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	err := p.OnPacketEntities(m)
	runtime.ReadMemStats(&after)

	assertBudgetExceeded(t, err, "out of range [0, 65536]")
	assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(100), "MB allocated")
}
