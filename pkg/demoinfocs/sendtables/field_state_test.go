package sendtables

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFieldStateSetGetRoundTrip(t *testing.T) {
	s := newFieldState()

	leaf := pathOf(45)
	s.set(leaf, "leaf")

	assert.Equal(t, "leaf", s.get(leaf))

	nested := pathOf(3, 129, 7)
	s.set(nested, 42)

	assert.Equal(t, 42, s.get(nested))
}

// Real values observed on a desynced CS2 bitstream; unguarded, the first one
// makes set() allocate ~32 GB in a single call.
func TestFieldStateSetRejectsCorruptIndex(t *testing.T) {
	paths := [][]int{
		{2142459506},
		{3, 2142459506},
		{0, 7, 1829614422},
		{-1},
	}

	for _, path := range paths {
		fp := pathOf(path...)

		assert.Panics(t, func() {
			newFieldState().set(fp, "x")
		}, "set(%v) should panic", path)
	}
}

// pathOf returns the field path with the given components.
func pathOf(path ...int) *fieldPath {
	fp := &fieldPath{last: int32(len(path) - 1)}
	for i, z := range path {
		fp.path[i] = int32(z)
	}

	return fp
}
