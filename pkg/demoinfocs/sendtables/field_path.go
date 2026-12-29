package sendtables

import (
	"slices"
	"strconv"
	"strings"
)

// fieldPath is the path of a field in the tree of an entity's fields, one component per level.
type fieldPath struct {
	path [7]int
	last int
}

// Field path operations, the symbols of the huffman code the field paths are sent in.
// Each changes the previous path to the next one, see fieldPath.apply().
const (
	fpOpPlusOne = iota
	fpOpPlusTwo
	fpOpPlusThree
	fpOpPlusFour
	fpOpPlusN
	fpOpPushOneLeftDeltaZeroRightZero
	fpOpPushOneLeftDeltaZeroRightNonZero
	fpOpPushOneLeftDeltaOneRightZero
	fpOpPushOneLeftDeltaOneRightNonZero
	fpOpPushOneLeftDeltaNRightZero
	fpOpPushOneLeftDeltaNRightNonZero
	fpOpPushOneLeftDeltaNRightNonZeroPack6Bits
	fpOpPushOneLeftDeltaNRightNonZeroPack8Bits
	fpOpPushTwoLeftDeltaZero
	fpOpPushTwoPack5LeftDeltaZero
	fpOpPushThreeLeftDeltaZero
	fpOpPushThreePack5LeftDeltaZero
	fpOpPushTwoLeftDeltaOne
	fpOpPushTwoPack5LeftDeltaOne
	fpOpPushThreeLeftDeltaOne
	fpOpPushThreePack5LeftDeltaOne
	fpOpPushTwoLeftDeltaN
	fpOpPushTwoPack5LeftDeltaN
	fpOpPushThreeLeftDeltaN
	fpOpPushThreePack5LeftDeltaN
	fpOpPushN
	fpOpPushNAndNonTopological
	fpOpPopOnePlusOne
	fpOpPopOnePlusN
	fpOpPopAllButOnePlusOne
	fpOpPopAllButOnePlusN
	fpOpPopAllButOnePlusNPack3Bits
	fpOpPopAllButOnePlusNPack6Bits
	fpOpPopNPlusOne
	fpOpPopNPlusN
	fpOpPopNAndNonTopographical
	fpOpNonTopoComplex
	fpOpNonTopoPenultimatePlusOne
	fpOpNonTopoComplexPack4Bits
	fpOpFieldPathEncodeFinish
)

type fieldPathOp struct {
	name   string
	weight int
}

// fieldPathTable has the weights of the operations, which determine their huffman codes.
var fieldPathTable = [...]fieldPathOp{
	fpOpPlusOne:                                {"PlusOne", 36271},
	fpOpPlusTwo:                                {"PlusTwo", 10334},
	fpOpPlusThree:                              {"PlusThree", 1375},
	fpOpPlusFour:                               {"PlusFour", 646},
	fpOpPlusN:                                  {"PlusN", 4128},
	fpOpPushOneLeftDeltaZeroRightZero:          {"PushOneLeftDeltaZeroRightZero", 35},
	fpOpPushOneLeftDeltaZeroRightNonZero:       {"PushOneLeftDeltaZeroRightNonZero", 3},
	fpOpPushOneLeftDeltaOneRightZero:           {"PushOneLeftDeltaOneRightZero", 521},
	fpOpPushOneLeftDeltaOneRightNonZero:        {"PushOneLeftDeltaOneRightNonZero", 2942},
	fpOpPushOneLeftDeltaNRightZero:             {"PushOneLeftDeltaNRightZero", 560},
	fpOpPushOneLeftDeltaNRightNonZero:          {"PushOneLeftDeltaNRightNonZero", 471},
	fpOpPushOneLeftDeltaNRightNonZeroPack6Bits: {"PushOneLeftDeltaNRightNonZeroPack6Bits", 10530},
	fpOpPushOneLeftDeltaNRightNonZeroPack8Bits: {"PushOneLeftDeltaNRightNonZeroPack8Bits", 251},
	fpOpPushTwoLeftDeltaZero:                   {"PushTwoLeftDeltaZero", 0},
	fpOpPushTwoPack5LeftDeltaZero:              {"PushTwoPack5LeftDeltaZero", 0},
	fpOpPushThreeLeftDeltaZero:                 {"PushThreeLeftDeltaZero", 0},
	fpOpPushThreePack5LeftDeltaZero:            {"PushThreePack5LeftDeltaZero", 0},
	fpOpPushTwoLeftDeltaOne:                    {"PushTwoLeftDeltaOne", 0},
	fpOpPushTwoPack5LeftDeltaOne:               {"PushTwoPack5LeftDeltaOne", 0},
	fpOpPushThreeLeftDeltaOne:                  {"PushThreeLeftDeltaOne", 0},
	fpOpPushThreePack5LeftDeltaOne:             {"PushThreePack5LeftDeltaOne", 0},
	fpOpPushTwoLeftDeltaN:                      {"PushTwoLeftDeltaN", 0},
	fpOpPushTwoPack5LeftDeltaN:                 {"PushTwoPack5LeftDeltaN", 0},
	fpOpPushThreeLeftDeltaN:                    {"PushThreeLeftDeltaN", 0},
	fpOpPushThreePack5LeftDeltaN:               {"PushThreePack5LeftDeltaN", 0},
	fpOpPushN:                                  {"PushN", 0},
	fpOpPushNAndNonTopological:                 {"PushNAndNonTopological", 310},
	fpOpPopOnePlusOne:                          {"PopOnePlusOne", 2},
	fpOpPopOnePlusN:                            {"PopOnePlusN", 0},
	fpOpPopAllButOnePlusOne:                    {"PopAllButOnePlusOne", 1837},
	fpOpPopAllButOnePlusN:                      {"PopAllButOnePlusN", 149},
	fpOpPopAllButOnePlusNPack3Bits:             {"PopAllButOnePlusNPack3Bits", 300},
	fpOpPopAllButOnePlusNPack6Bits:             {"PopAllButOnePlusNPack6Bits", 634},
	fpOpPopNPlusOne:                            {"PopNPlusOne", 0},
	fpOpPopNPlusN:                              {"PopNPlusN", 0},
	fpOpPopNAndNonTopographical:                {"PopNAndNonTopographical", 1},
	fpOpNonTopoComplex:                         {"NonTopoComplex", 76},
	fpOpNonTopoPenultimatePlusOne:              {"NonTopoPenultimatePlusOne", 271},
	fpOpNonTopoComplexPack4Bits:                {"NonTopoComplexPack4Bits", 99},
	fpOpFieldPathEncodeFinish:                  {"FieldPathEncodeFinish", 25474},
}

// apply changes fp by the operation op, reading its operands from r.
// readFieldPaths handles the operations that change only the last component, and the end of the paths.
//
//nolint:gocyclo,funlen
func (fp *fieldPath) apply(op int, r *reader) {
	switch op {
	case fpOpPushOneLeftDeltaZeroRightZero:
		fp.last++
		fp.path[fp.last] = 0
	case fpOpPushOneLeftDeltaZeroRightNonZero:
		fp.last++
		fp.path[fp.last] = r.readUBitVarFieldPath()
	case fpOpPushOneLeftDeltaOneRightZero:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] = 0
	case fpOpPushOneLeftDeltaOneRightNonZero:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] = r.readUBitVarFieldPath()
	case fpOpPushOneLeftDeltaNRightZero:
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] = 0
	case fpOpPushOneLeftDeltaNRightNonZero:
		fp.path[fp.last] += r.readUBitVarFieldPath() + 2
		fp.last++
		fp.path[fp.last] = r.readUBitVarFieldPath() + 1
	case fpOpPushOneLeftDeltaNRightNonZeroPack6Bits:
		fp.path[fp.last] += int(r.readBits(3)) + 2
		fp.last++
		fp.path[fp.last] = int(r.readBits(3)) + 1
	case fpOpPushOneLeftDeltaNRightNonZeroPack8Bits:
		fp.path[fp.last] += int(r.readBits(4)) + 2
		fp.last++
		fp.path[fp.last] = int(r.readBits(4)) + 1
	case fpOpPushTwoLeftDeltaZero:
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushTwoPack5LeftDeltaZero:
		fp.last++
		fp.path[fp.last] = int(r.readBits(5))
		fp.last++
		fp.path[fp.last] = int(r.readBits(5))
	case fpOpPushThreeLeftDeltaZero:
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushThreePack5LeftDeltaZero:
		fp.last++
		fp.path[fp.last] = int(r.readBits(5))
		fp.last++
		fp.path[fp.last] = int(r.readBits(5))
		fp.last++
		fp.path[fp.last] = int(r.readBits(5))
	case fpOpPushTwoLeftDeltaOne:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushTwoPack5LeftDeltaOne:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
	case fpOpPushThreeLeftDeltaOne:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushThreePack5LeftDeltaOne:
		fp.path[fp.last]++
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
	case fpOpPushTwoLeftDeltaN:
		fp.path[fp.last] += int(r.readUBitVar()) + 2
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushTwoPack5LeftDeltaN:
		fp.path[fp.last] += int(r.readUBitVar()) + 2
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
	case fpOpPushThreeLeftDeltaN:
		fp.path[fp.last] += int(r.readUBitVar()) + 2
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
		fp.last++
		fp.path[fp.last] += r.readUBitVarFieldPath()
	case fpOpPushThreePack5LeftDeltaN:
		fp.path[fp.last] += int(r.readUBitVar()) + 2
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
		fp.last++
		fp.path[fp.last] += int(r.readBits(5))
	case fpOpPushN:
		n := int(r.readUBitVar())

		fp.path[fp.last] += int(r.readUBitVar())
		for i := 0; i < n; i++ {
			fp.last++
			fp.path[fp.last] += r.readUBitVarFieldPath()
		}
	case fpOpPushNAndNonTopological:
		for i := 0; i <= fp.last; i++ {
			if r.readBoolean() {
				fp.path[i] += int(r.readVarInt32()) + 1
			}
		}

		count := int(r.readUBitVar())
		for i := 0; i < count; i++ {
			fp.last++
			fp.path[fp.last] = r.readUBitVarFieldPath()
		}
	case fpOpPopOnePlusOne:
		fp.pop(1)
		fp.path[fp.last]++
	case fpOpPopOnePlusN:
		fp.pop(1)
		fp.path[fp.last] += r.readUBitVarFieldPath() + 1
	case fpOpPopAllButOnePlusOne:
		fp.pop(fp.last)
		fp.path[0]++
	case fpOpPopAllButOnePlusN:
		fp.pop(fp.last)
		fp.path[0] += r.readUBitVarFieldPath() + 1
	case fpOpPopAllButOnePlusNPack3Bits:
		fp.pop(fp.last)
		fp.path[0] += int(r.readBits(3)) + 1
	case fpOpPopAllButOnePlusNPack6Bits:
		fp.pop(fp.last)
		fp.path[0] += int(r.readBits(6)) + 1
	case fpOpPopNPlusOne:
		fp.pop(r.readUBitVarFieldPath())
		fp.path[fp.last]++
	case fpOpPopNPlusN:
		fp.pop(r.readUBitVarFieldPath())
		fp.path[fp.last] += int(r.readVarInt32())
	case fpOpPopNAndNonTopographical:
		fp.pop(r.readUBitVarFieldPath())

		for i := 0; i <= fp.last; i++ {
			if r.readBoolean() {
				fp.path[i] += int(r.readVarInt32())
			}
		}
	case fpOpNonTopoComplex:
		for i := 0; i <= fp.last; i++ {
			if r.readBoolean() {
				fp.path[i] += int(r.readVarInt32())
			}
		}
	case fpOpNonTopoPenultimatePlusOne:
		fp.path[fp.last-1]++
	case fpOpNonTopoComplexPack4Bits:
		for i := 0; i <= fp.last; i++ {
			if r.readBoolean() {
				fp.path[i] += int(r.readBits(4)) - 7
			}
		}
	}
}

// pop reduces the last element by n, zeroing values in the popped path
func (fp *fieldPath) pop(n int) {
	for i := 0; i < n; i++ {
		fp.path[fp.last] = 0
		fp.last--
	}
}

// components returns a copy of the components, for messages.
func (fp *fieldPath) components() []int {
	return slices.Clone(fp.path[:fp.last+1])
}

// String returns a string representing the fieldPath
func (fp *fieldPath) String() string {
	ss := make([]string, fp.last+1)
	for i := 0; i <= fp.last; i++ {
		ss[i] = strconv.Itoa(fp.path[i])
	}

	return strings.Join(ss, "/")
}

// newFieldPath returns a new fieldPath ready for use
func newFieldPath() *fieldPath {
	return &fieldPath{path: [7]int{-1}}
}

// fieldUpdates are the field paths of an entity update, in the order of the values that follow them.
// Successive paths mostly differ in their last component only, so the others are kept once.
type fieldUpdates struct {
	// index has the last component of each path (maxFieldIndex+1 if it's out of range),
	// with newParent set if the other components differ from those of the previous path.
	index []uint32
	// paths are the full paths of the updates with newParent set.
	paths []fieldPath
}

const newParent = 1 << 31

// maxFieldPaths bounds the field paths of one entity update, which are all read before their values,
// so crafted paths with indices in range can't allocate GBs (#903).
// The most across 92 real demos (2023-2026) is 3,482, in the first entity message.
const maxFieldPaths = 1 << 16

// readFieldPaths reads the field paths of an entity update into u.
func readFieldPaths(r *reader, u *fieldUpdates) {
	var (
		index  = u.index[:0]
		paths  = u.paths[:0]
		fp     = fieldPath{path: [7]int{-1}}
		last   = -1 // last component of fp, fp itself is only up to date when it's in paths
		parent = uint32(newParent)
	)

	for {
		x := r.peek()

		code := fpHuffLUT[x&(1<<fpHuffBits-1)]
		if code.op == fpOpLong {
			code = longFieldPathOp(x)
		}

		size := uint(code.bits)

		switch op := int(code.op); op {
		case fpOpPlusOne, fpOpPlusTwo, fpOpPlusThree, fpOpPlusFour:
			last += op + 1 - fpOpPlusOne
		case fpOpPlusN:
			n, nSize := uBitVarFP(x >> (size & 63))
			last += int(n) + 5
			size += nSize
		case fpOpFieldPathEncodeFinish:
			r.skip(size)

			u.index, u.paths = index, paths

			return
		default:
			r.skip(size)

			size = 0
			fp.path[fp.last] = last
			fp.apply(op, r)
			last = fp.path[fp.last]
			parent = newParent
		}

		r.skip(size)

		if len(index) == maxFieldPaths {
			_panicf("more than %d field paths in an entity update: corrupt or desynced demo bitstream", maxFieldPaths)
		}

		if parent != 0 {
			fp.path[fp.last] = last
			paths = append(paths, fp)
		}

		index = append(index, uint32(min(uint(last), maxFieldIndex+1))|parent)
		parent = 0
	}
}

// newHuffmanTree creates a new huffmanTree from the field path table
func newHuffmanTree() huffmanTree {
	freqs := make([]int, len(fieldPathTable))
	for i, op := range fieldPathTable {
		freqs[i] = op.weight
	}

	return buildHuffmanTree(freqs)
}
