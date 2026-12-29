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

// An entity update may have exactly maxFieldPaths paths.
func TestReadFieldPaths_MaxFieldPaths(t *testing.T) {
	t.Parallel()

	plusOne, plusOneBits := fieldPathOpCode(t, "PlusOne")

	read := func(n int) (u fieldUpdates, panicked any) {
		w := &bitWriter{}
		for range n {
			w.bits(plusOne, plusOneBits)
		}

		w.fieldPathOp(t, "FieldPathEncodeFinish")

		panicked = recoverPanic(func() { readFieldPaths(newReader(w.buf), &u) })

		return u, panicked
	}

	u, panicked := read(maxFieldPaths)
	assert.Nil(t, panicked)
	assert.Len(t, u.index, maxFieldPaths)

	_, panicked = read(maxFieldPaths + 1)
	assert.Contains(t, panicked, "more than 65536 field paths")
}

// Every operation that apply() handles changes the path and reads its operands as expected.
func TestFieldPathApply(t *testing.T) {
	t.Parallel()

	type operand func(w *bitWriter)

	bits := func(x uint64, n int) operand { return func(w *bitWriter) { w.bits(x, n) } }
	fpVar := func(x uint64) operand { return bits(x<<1|1, 3) } // up to 3
	uBitVar := func(x uint32) operand { return func(w *bitWriter) { w.uBitVar(x) } }
	yes, no := bits(1, 1), bits(0, 1)
	plus5, minus5 := bits(10, 8), bits(9, 8) // zigzag varints

	tests := []struct {
		op       int
		operands []operand
		want     *fieldPath
	}{
		{fpOpPushOneLeftDeltaZeroRightZero, nil, pathOf(10, 20, 30, 0)},
		{fpOpPushOneLeftDeltaZeroRightNonZero, []operand{fpVar(3)}, pathOf(10, 20, 30, 3)},
		{fpOpPushOneLeftDeltaOneRightZero, nil, pathOf(10, 20, 31, 0)},
		{fpOpPushOneLeftDeltaOneRightNonZero, []operand{fpVar(3)}, pathOf(10, 20, 31, 3)},
		{fpOpPushOneLeftDeltaNRightZero, []operand{fpVar(2)}, pathOf(10, 20, 32, 0)},
		{fpOpPushOneLeftDeltaNRightNonZero, []operand{fpVar(2), fpVar(3)}, pathOf(10, 20, 34, 4)},
		{fpOpPushOneLeftDeltaNRightNonZeroPack6Bits, []operand{bits(5, 3), bits(6, 3)}, pathOf(10, 20, 37, 7)},
		{fpOpPushOneLeftDeltaNRightNonZeroPack8Bits, []operand{bits(9, 4), bits(10, 4)}, pathOf(10, 20, 41, 11)},
		{fpOpPushTwoLeftDeltaZero, []operand{fpVar(1), fpVar(2)}, pathOf(10, 20, 30, 1, 2)},
		{fpOpPushTwoPack5LeftDeltaZero, []operand{bits(17, 5), bits(18, 5)}, pathOf(10, 20, 30, 17, 18)},
		{fpOpPushThreeLeftDeltaZero, []operand{fpVar(1), fpVar(2), fpVar(3)}, pathOf(10, 20, 30, 1, 2, 3)},
		{fpOpPushThreePack5LeftDeltaZero, []operand{bits(17, 5), bits(18, 5), bits(19, 5)}, pathOf(10, 20, 30, 17, 18, 19)},
		{fpOpPushTwoLeftDeltaOne, []operand{fpVar(1), fpVar(2)}, pathOf(10, 20, 31, 1, 2)},
		{fpOpPushTwoPack5LeftDeltaOne, []operand{bits(17, 5), bits(18, 5)}, pathOf(10, 20, 31, 17, 18)},
		{fpOpPushThreeLeftDeltaOne, []operand{fpVar(1), fpVar(2), fpVar(3)}, pathOf(10, 20, 31, 1, 2, 3)},
		{fpOpPushThreePack5LeftDeltaOne, []operand{bits(17, 5), bits(18, 5), bits(19, 5)}, pathOf(10, 20, 31, 17, 18, 19)},
		{fpOpPushTwoLeftDeltaN, []operand{uBitVar(4), fpVar(1), fpVar(2)}, pathOf(10, 20, 36, 1, 2)},
		{fpOpPushTwoPack5LeftDeltaN, []operand{uBitVar(4), bits(17, 5), bits(18, 5)}, pathOf(10, 20, 36, 17, 18)},
		{fpOpPushThreeLeftDeltaN, []operand{uBitVar(4), fpVar(1), fpVar(2), fpVar(3)}, pathOf(10, 20, 36, 1, 2, 3)},
		{fpOpPushThreePack5LeftDeltaN, []operand{uBitVar(4), bits(17, 5), bits(18, 5), bits(19, 5)}, pathOf(10, 20, 36, 17, 18, 19)},
		{fpOpPushN, []operand{uBitVar(2), uBitVar(4), fpVar(1), fpVar(2)}, pathOf(10, 20, 34, 1, 2)},
		{fpOpPushNAndNonTopological, []operand{yes, plus5, no, yes, minus5, uBitVar(2), fpVar(1), fpVar(2)}, pathOf(16, 20, 26, 1, 2)},
		{fpOpPopOnePlusOne, nil, pathOf(10, 21)},
		{fpOpPopOnePlusN, []operand{fpVar(2)}, pathOf(10, 23)},
		{fpOpPopAllButOnePlusOne, nil, pathOf(11)},
		{fpOpPopAllButOnePlusN, []operand{fpVar(2)}, pathOf(13)},
		{fpOpPopAllButOnePlusNPack3Bits, []operand{bits(5, 3)}, pathOf(16)},
		{fpOpPopAllButOnePlusNPack6Bits, []operand{bits(40, 6)}, pathOf(51)},
		{fpOpPopNPlusOne, []operand{fpVar(2)}, pathOf(11)},
		{fpOpPopNPlusN, []operand{fpVar(1), minus5}, pathOf(10, 15)},
		{fpOpPopNAndNonTopographical, []operand{fpVar(1), yes, plus5, no}, pathOf(15, 20)},
		{fpOpNonTopoComplex, []operand{yes, plus5, no, yes, minus5}, pathOf(15, 20, 25)},
		{fpOpNonTopoPenultimatePlusOne, nil, pathOf(10, 21, 30)},
		{fpOpNonTopoComplexPack4Bits, []operand{yes, bits(9, 4), no, yes, bits(0, 4)}, pathOf(12, 20, 23)},
	}

	// readFieldPaths handles PlusOne to PlusN and FieldPathEncodeFinish
	assert.Len(t, tests, len(fieldPathTable)-6)

	for _, test := range tests {
		w := &bitWriter{}
		for _, write := range test.operands {
			write(w)
		}

		r := newReader(w.buf)
		fp := pathOf(10, 20, 30)
		fp.apply(test.op, r)

		assert.Equal(t, test.want, fp, fieldPathTable[test.op].name)
		assert.Equal(t, uint(w.n), r.pos, fieldPathTable[test.op].name)
	}
}
