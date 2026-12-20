package sendtables

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every operation is decoded from its code, whatever bits follow.
func TestFieldPathCodes(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewPCG(1, 2))

	for op, o := range fieldPathTable {
		w := &bitWriter{}
		w.fieldPathOp(t, o.name)

		for range 100 {
			w := &bitWriter{buf: append([]byte{}, w.buf...), n: w.n}
			w.bits(rng.Uint64(), 64)

			want := fpHuffCode{op: uint8(op), bits: uint8(w.n - 64)}
			x := newReader(w.buf).peek()

			assert.Equal(t, want, longFieldPathOp(x), o.name)

			if want.bits > fpHuffBits {
				want = fpHuffCode{op: fpOpLong}
			}

			assert.Equal(t, want, fpHuffLUT[x&(1<<fpHuffBits-1)], o.name)
		}
	}
}

// refFieldPaths reads field paths like readFieldPaths, one bit and one path at a time.
func refFieldPaths(r *reader) (paths []fieldPath) {
	fp := newFieldPath()

	for {
		node := fpHuffNodes[0]
		for node.left >= 0 {
			if r.readBoolean() {
				node = fpHuffNodes[node.right]
			} else {
				node = fpHuffNodes[node.left]
			}
		}

		switch op := int(node.value); op {
		case fpOpPlusOne:
			fp.path[fp.last]++
		case fpOpPlusTwo:
			fp.path[fp.last] += 2
		case fpOpPlusThree:
			fp.path[fp.last] += 3
		case fpOpPlusFour:
			fp.path[fp.last] += 4
		case fpOpPlusN:
			fp.path[fp.last] += r.readUBitVarFieldPath() + 5
		case fpOpFieldPathEncodeFinish:
			return paths
		default:
			fp.apply(op, r)

			_ = fp.path[fp.last] // panics if all components were popped
		}

		paths = append(paths, *fp)
	}
}

// expand returns the full paths of u.
func (u *fieldUpdates) expand() (paths []fieldPath) {
	var fp fieldPath

	next := 0

	for _, index := range u.index {
		if index&newParent != 0 {
			fp = u.paths[next]
			next++
		}

		fp.path[fp.last] = int(index &^ newParent)
		paths = append(paths, fp)
	}

	return paths
}

// Random operations with random operands are decoded like by refFieldPaths, up to corrupt ones.
func TestReadFieldPaths_MatchesReference(t *testing.T) {
	t.Parallel()

	var (
		u       fieldUpdates
		decoded int
	)

	for seed := range uint64(20_000) {
		rng := rand.New(rand.NewPCG(seed, 799))
		w := &bitWriter{}

		for range rng.IntN(20) {
			// mostly the operations that don't change the depth, so the paths don't get too deep
			op := rng.IntN(fpOpPlusN + 1)
			if rng.IntN(4) == 0 {
				op = rng.IntN(len(fieldPathTable))
			}

			w.fieldPathOp(t, fieldPathTable[op].name)
			w.bits(rng.Uint64(), rng.IntN(30))
		}

		var want []fieldPath

		wantPanic := recoverPanic(func() { want = refFieldPaths(newReader(w.buf)) })
		gotPanic := recoverPanic(func() { readFieldPaths(newReader(w.buf), &u) })

		require.Equal(t, wantPanic == nil, gotPanic == nil, "seed %d: %v vs. %v", seed, wantPanic, gotPanic)

		if wantPanic != nil {
			continue
		}

		for i := range want {
			if z := &want[i].path[want[i].last]; *z < 0 || *z > maxFieldIndex {
				*z = maxFieldIndex + 1
			}
		}

		require.Equal(t, want, u.expand(), "seed %d", seed)

		decoded += len(want)
	}

	assert.Greater(t, decoded, 10_000)
}
