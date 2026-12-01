package sendtables

import (
	"testing"
)

// huffmanCodes derives the LSB-first huffman codes of every op in
// fieldPathTable from the flat tree built at init.
func huffmanCodes() []struct {
	op   int16
	code uint32
	bits int
} {
	type codeT = struct {
		op   int16
		code uint32
		bits int
	}

	codes := make([]codeT, 0, len(fieldPathTable))

	var walk func(node int16, code uint32, depth int)
	walk = func(node int16, code uint32, depth int) {
		n := fpHuffNodes[node]
		if n.left < 0 {
			codes = append(codes, codeT{n.value, code, depth})

			return
		}

		// the reader's bit order is LSB-first: left (0) leaves the bit unset,
		// right (1) sets bit `depth`
		walk(n.left, code, depth+1)
		walk(n.right, code|1<<uint(depth), depth+1)
	}
	walk(0, 0, 0)

	return codes
}

// TestFpHuffLUTMatchesTree verifies, for every possible fpHuffBits-bit peek
// value, that the LUT entry agrees with walking the tree bit-by-bit: a leaf
// entry must carry the same op and consumed-bit count; an internal entry must
// name the tree node reached after fpHuffBits bits.
func TestFpHuffLUTMatchesTree(t *testing.T) {
	for idx := uint32(0); idx < 1<<fpHuffBits; idx++ {
		node := int16(0)
		consumed := 0
		leafOp := int16(-1)

		for bit := uint(0); bit < fpHuffBits; bit++ { // LSB-first: bit i = idx bit i
			next := fpHuffNodes[node].left
			if (idx>>bit)&1 == 1 {
				next = fpHuffNodes[node].right
			}

			consumed++

			if fpHuffNodes[next].left < 0 {
				leafOp = fpHuffNodes[next].value

				break
			}

			node = next
		}

		lut := fpHuffLUT[idx]

		if leafOp < 0 {
			if lut.node != node {
				t.Fatalf("idx %#x: node mismatch: got %d, want %d", idx, lut.node, node)
			}

			if lut.consumed != fpHuffBits {
				t.Fatalf("idx %#x: internal entry must consume %d bits, got %d", idx, fpHuffBits, lut.consumed)
			}

			continue
		}

		if lut.node >= 0 {
			t.Fatalf("idx %#x: expected leaf entry, got node %d", idx, lut.node)
		}

		if got := ^lut.node; got != leafOp {
			t.Fatalf("idx %#x: op mismatch: got %d, want %d", idx, got, leafOp)
		}

		if lut.consumed != uint32(consumed) {
			t.Fatalf("idx %#x: consumed mismatch: got %d, want %d", idx, lut.consumed, consumed)
		}
	}
}

const nDifferentialSymbols = 200000

// TestReadFieldPathsLUTDifferential encodes a weighted-random sequence of
// huffman codes into a bitstream and verifies that the LUT decode loop of
// readFieldPaths (mirrored in decodeOpsLUT) yields the exact same op sequence
// as the per-bit tree walk. This exercises the continuation path for codes
// longer than fpHuffBits.
func TestReadFieldPathsLUTDifferential(t *testing.T) {
	bits := randomHuffmanStream(nDifferentialSymbols)

	ra := newReader(bits)
	opsWalk := decodeOpsWalk(ra, nDifferentialSymbols)
	ra.release()

	rb := newReader(bits)
	opsLUT := decodeOpsLUT(rb, nDifferentialSymbols)
	rb.release()

	for i := range opsWalk {
		if opsWalk[i] != opsLUT[i] {
			t.Fatalf("op mismatch at %d: walk %d, LUT %d", i, opsWalk[i], opsLUT[i])
		}
	}
}

func opWeight(op int16) int {
	return max(fieldPathTable[op].weight, 1)
}

// randomHuffmanStream returns n weighted-random op codes, LSB-first.
// Ops are not executed, since many read further bits from the stream.
func randomHuffmanStream(n int) []byte {
	codes := huffmanCodes()

	totalWeight := 0
	for _, c := range codes {
		totalWeight += opWeight(c.op)
	}

	state := uint32(0x12345678) // xorshift32, deterministic

	var (
		bits   []byte
		bitPos int
	)

	for range n {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		r := int(state % uint32(totalWeight))

		chosen := codes[0]
		for _, c := range codes {
			r -= opWeight(c.op)
			if r < 0 {
				chosen = c

				break
			}
		}

		for i := range chosen.bits {
			if bitPos/8 >= len(bits) {
				bits = append(bits, 0)
			}

			bits[bitPos/8] |= byte((chosen.code>>uint(i))&1) << uint(bitPos%8)
			bitPos++
		}
	}

	return bits
}

func decodeOpsWalk(r *reader, n int) []int16 {
	ops := make([]int16, 0, n)
	node := int16(0)

	for len(ops) < n {
		next := fpHuffNodes[node].left
		if r.readBoolean() {
			next = fpHuffNodes[node].right
		}

		if fpHuffNodes[next].left < 0 {
			ops = append(ops, fpHuffNodes[next].value)
			node = 0
		} else {
			node = next
		}
	}

	return ops
}

// decodeOpsLUT is a verbatim copy of the op decode in readFieldPaths, which
// can't be called directly as it executes ops; keep the two in sync.
func decodeOpsLUT(r *reader, n int) []int16 {
	ops := make([]int16, 0, n)

	for len(ops) < n {
		lut := &fpHuffLUT[r.peekBits(fpHuffBits)]
		node := lut.node
		r.skipBits(lut.consumed)

		op := int16(-1)
		for op < 0 {
			if node < 0 {
				op = ^node

				break
			}

			var next int16
			if r.readBoolean() {
				next = fpHuffNodes[node].right
			} else {
				next = fpHuffNodes[node].left
			}

			if fpHuffNodes[next].left < 0 {
				op = fpHuffNodes[next].value

				break
			}

			node = next
		}

		ops = append(ops, op)
	}

	return ops
}

// TestReaderPeekSkip checks peekBits/skipBits accounting against readBits.
func TestReaderPeekSkip(t *testing.T) {
	buf := make([]byte, 128)
	for i := range buf {
		buf[i] = byte(i * 37)
	}

	ra := newReader(buf)
	rb := newReader(buf)

	for _, n := range []uint32{1, 3, 7, 10, 17, 31, 32} {
		want := ra.readBits(n)

		got := rb.peekBits(n)
		rb.skipBits(n)

		if got != want {
			t.Fatalf("peekBits(%d) = %d, want %d", n, got, want)
		}
	}

	// both readers must now be perfectly in sync
	for i := 0; i < 100; i++ {
		a := ra.readBits(5)
		b := rb.readBits(5)

		if a != b {
			t.Fatalf("diverged after peek/skip: readBits(5) = %d, want %d", b, a)
		}
	}
}
