package sendtables

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// all returns the E of all entities by index.
func (t *entityTable[E]) all() map[int32]*E {
	all := make(map[int32]*E)

	for i, e := range t.dense {
		if e != nil {
			all[int32(i)] = e
		}
	}

	for i, e := range t.other {
		all[i] = e
	}

	return all
}

func TestEntityTable(t *testing.T) {
	t.Parallel()

	var table entityTable[Entity]

	assert.Nil(t, table.at(0))
	assert.Nil(t, table.at(-1))

	want := make(map[int32]*Entity)

	// corrupt data can have any index, so large ones must not allocate a slice of that size
	for _, i := range []int32{3, 0, maxDenseIndex - 1, maxDenseIndex, math.MaxInt32, -1, math.MinInt32, 3} {
		want[i] = new(Entity)
		table.set(i, want[i])
	}

	assert.Len(t, table.all(), len(want))
	assert.Len(t, table.dense, maxDenseIndex)

	for i, e := range want {
		assert.Same(t, e, table.at(i))
	}

	assert.Nil(t, table.at(1))
	assert.Nil(t, table.at(maxDenseIndex+1))
}
