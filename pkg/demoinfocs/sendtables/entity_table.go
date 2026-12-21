package sendtables

// maxDenseIndex bounds the indexes entityTable keeps in a slice. Entity handles have 14 bits for the index,
// so only corrupt data has larger ones (or negative ones).
const maxDenseIndex = 1 << 14

// entityTable holds an E per entity index. The zero value is empty.
type entityTable[E any] struct {
	dense []*E
	other map[int32]*E
}

// at returns the E of the entity at index, nil if there is none.
func (t *entityTable[E]) at(index int32) *E {
	if uint32(index) < uint32(len(t.dense)) {
		return t.dense[index]
	}

	return t.other[index]
}

func (t *entityTable[E]) set(index int32, e *E) {
	if uint32(index) >= maxDenseIndex {
		if t.other == nil {
			t.other = make(map[int32]*E)
		}

		t.other[index] = e

		return
	}

	for int(index) >= len(t.dense) {
		t.dense = append(t.dense, nil)
	}

	t.dense[index] = e
}
