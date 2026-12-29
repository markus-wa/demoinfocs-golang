package sendtables

import "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"

// maxDenseIndex bounds the indexes entityTable keeps in a slice. Entity handles have
// constants.MaxEdictBitsSource2 bits for the index, so only corrupt data has larger ones (or negative ones).
const maxDenseIndex = 1 << constants.MaxEdictBitsSource2

// entityTable holds the entities by index. The zero value is empty.
type entityTable struct {
	dense []*Entity
	other map[int32]*Entity
}

// at returns the entity at index, nil if there is none.
func (t *entityTable) at(index int32) *Entity {
	if uint32(index) < uint32(len(t.dense)) {
		return t.dense[index]
	}

	return t.other[index]
}

func (t *entityTable) set(index int32, e *Entity) {
	if uint32(index) >= maxDenseIndex {
		if t.other == nil {
			t.other = make(map[int32]*Entity)
		}

		t.other[index] = e

		return
	}

	if n := int(index) + 1; n > len(t.dense) {
		t.dense = append(t.dense, make([]*Entity, n-len(t.dense))...)
	}

	t.dense[index] = e
}
