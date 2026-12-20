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

			assert.Equal(t, want, fieldPathCode(x), o.name)

			switch run := fpRuns[x&(1<<fpRunBits-1)]; {
			case want.bits > fpRunBits:
				assert.Equal(t, fpRun{op: fpOpNone}, run, o.name)
				assert.Equal(t, want, fpLongCodes[x>>fpLongPrefixBits&uint64(len(fpLongCodes)-1)], o.name)
			case op > fpOpPlusFour:
				assert.Equal(t, fpRun{op: want.op, bits: want.bits}, run, o.name)
			default:
				assert.Positive(t, run.count, o.name)
				assert.Equal(t, uint8(op-fpOpPlusOne+1), run.last[0], o.name)
			}
		}
	}
}

// refFieldPaths reads field paths like readPaths, one bit and one path at a time.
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

	for _, up := range u.updates {
		if up.kind == kindPath {
			fp = u.paths[up.value]
		} else {
			paths = append(paths, fp.sibling(int(up.index)))
		}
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
		gotPanic := recoverPanic(func() { u.reset(); u.readPaths(newReader(w.buf)) })

		require.Equal(t, wantPanic == nil, gotPanic == nil, "seed %d: %v vs. %v", seed, wantPanic, gotPanic)

		if wantPanic != nil {
			continue
		}

		for i := range want {
			z := &want[i].path[want[i].last]
			*z = int(uint32(*z)) // as in fieldUpdate.index
		}

		require.Equal(t, want, u.expand(), "seed %d", seed)

		decoded += len(want)
	}

	assert.Greater(t, decoded, 10_000)
}
