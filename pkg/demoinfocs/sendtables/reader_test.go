package sendtables

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReader_ReadBytes_Aligned covers the byte-aligned fast path, including
// reading exactly the remaining bytes and the bounds panic past them.
func TestReader_ReadBytes_Aligned(t *testing.T) {
	t.Parallel()

	data := []byte{0x12, 0x34, 0x56, 0x78, 0x9A}
	r := newReader(data)

	assert.Equal(t, []byte{0x12, 0x34}, r.readBytes(2))
	assert.Equal(t, []byte{0x56, 0x78, 0x9A}, r.readBytes(3))

	// Exact boundary: reading the remaining bytes must not panic.
	assert.Equal(t, []byte{}, r.readBytes(0))

	assert.Panics(t, func() {
		r.readBytes(1)
	})
}

// TestReader_ReadBytes_Unaligned covers the bit-packed path, including the
// exact boundary and bit-correct output after an initial misalignment.
func TestReader_ReadBytes_Unaligned(t *testing.T) {
	t.Parallel()

	// Consume the low 4 bits of the first byte, shifting the stream by 4 bits.
	assert.Equal(t, uint32(0x2), newReader([]byte{0x12}).readBits(4))

	data := []byte{0x12, 0x34, 0x56, 0x78, 0x9A}
	r := newReader(data)

	assert.Equal(t, uint32(0x2), r.readBits(4))
	assert.Equal(t, []byte{0x41, 0x63, 0x85}, r.readBytes(3))
	// The remaining stream still lines up correctly.
	assert.Equal(t, uint32(0xA7), r.readBits(8))

	assert.Panics(t, func() {
		r.readBytes(1)
	})
}

// TestReader_ReadBytes_CorruptLength ensures a wire-decoded length that
// exceeds the remaining buffer is rejected before any allocation.
// Before the bounds check was hoisted, the unaligned path allocated up to
// uint32-max bytes (OOM) before panicking.
func TestReader_ReadBytes_CorruptLength(t *testing.T) {
	t.Parallel()

	aligned := newReader(make([]byte, 8))
	requirePanicContaining(t, "readBytes: insufficient buffer", func() {
		aligned.readBytes(0xFFFFFFFF)
	})

	unaligned := newReader(make([]byte, 8))
	unaligned.readBits(3)
	requirePanicContaining(t, "readBytes: insufficient buffer", func() {
		unaligned.readBytes(0xFFFFFFFF)
	})
}

func requirePanicContaining(t *testing.T, contains string, f func()) {
	t.Helper()

	defer func() {
		r := recover()
		require.NotNil(t, r)
		msg, ok := r.(string)
		require.True(t, ok)
		assert.Contains(t, msg, contains)
	}()

	f()
}

// refReader is a bit-at-a-time reference for reader: stream bit i is bit i%8 of byte i/8.
type refReader struct {
	buf []byte
	pos int // stream bit position
}

func (r *refReader) left() int { return len(r.buf)*8 - r.pos }

// peek returns the next n bits without consuming them; bits past the end read as zero.
func (r *refReader) peek(n int) uint64 {
	var x uint64

	for i := range n {
		p := r.pos + i
		if p < len(r.buf)*8 && r.buf[p>>3]>>(p&7)&1 == 1 {
			x |= 1 << i
		}
	}

	return x
}

func (r *refReader) read(n int) (uint64, bool) {
	if n > r.left() {
		return 0, false
	}

	x := r.peek(n)
	r.pos += n

	return x, true
}

func (r *refReader) varUint32() (uint32, bool) {
	var x uint32

	for s := uint32(0); s < 35; s += 7 {
		b, ok := r.read(8)
		if !ok {
			return 0, false
		}

		x |= uint32(b&0x7F) << s

		if b&0x80 == 0 {
			break
		}
	}

	return x, true
}

func (r *refReader) uBitVar() (uint32, bool) {
	x, ok := r.read(6)
	if !ok {
		return 0, false
	}

	hi, ok := r.read([]int{0, 4, 8, 28}[x>>4])

	return uint32(x&15 | hi<<4), ok
}

func (r *refReader) uBitVarFP() (uint32, bool) {
	for _, n := range []int{2, 4, 10, 17} {
		x, ok := r.read(1)
		if !ok {
			return 0, false
		}

		if x == 1 {
			x, ok = r.read(n)

			return uint32(x), ok
		}
	}

	x, ok := r.read(31)

	return uint32(x), ok
}

// TestReader_MatchesReference runs random op sequences on random buffers against refReader,
// covering loads near the end of the buffer, mixed alignments and end-of-buffer panics.
func TestReader_MatchesReference(t *testing.T) {
	t.Parallel()

	for seed := range uint64(3000) {
		rng := rand.New(rand.NewPCG(seed, 799))
		buf := make([]byte, rng.IntN(48))

		for i := range buf {
			buf[i] = byte(rng.Uint32())
		}

		r := newReader(buf)
		ref := &refReader{buf: buf}

		for step := 0; ; step++ {
			require.Equal(t, uint32(ref.left()/8), r.remBytes(), "seed %d step %d: remBytes", seed, step)

			op, want, ok, got := refStep(rng, r, ref)

			if !ok {
				require.Panics(t, func() { got() }, "seed %d step %d: %s", seed, step, op)

				break
			}

			var res any

			require.NotPanics(t, func() { res = got() }, "seed %d step %d: %s", seed, step, op)
			require.Equal(t, want, res, "seed %d step %d: %s", seed, step, op)
		}
	}
}

// refStep picks a random op, applies it to ref and returns its name, the expected result,
// whether it must succeed, and a func applying it to r.
func refStep(rng *rand.Rand, r *reader, ref *refReader) (string, any, bool, func() any) {
	switch rng.IntN(10) {
	case 0:
		n := 1 + rng.IntN(32)
		x, ok := ref.read(n)

		return fmt.Sprintf("readBits(%d)", n), uint32(x), ok, func() any { return r.readBits(uint32(n)) }
	case 1:
		x, ok := ref.read(1)

		return "readBoolean", x == 1, ok, func() any { return r.readBoolean() }
	case 2:
		x, ok := ref.read(8)

		return "readByte", byte(x), ok, func() any { return r.readByte() }
	case 3:
		x, ok := ref.varUint32()

		return "readVarUint32", x, ok, func() any { return r.readVarUint32() }
	case 4:
		n := rng.IntN(12)
		ok := n*8 <= ref.left()
		want := make([]byte, n)

		for i := range want {
			x, _ := ref.read(8)
			want[i] = byte(x)
		}

		return fmt.Sprintf("readBytes(%d)", n), want, ok, func() any { return append([]byte{}, r.readBytes(uint32(n))...) }
	case 5:
		k := rng.IntN(peekedBits + 1)
		x := ref.peek(peekedBits)
		_, ok := ref.read(k)

		return fmt.Sprintf("peek+skip(%d)", k), x, ok, func() any {
			x := r.peek() & (1<<peekedBits - 1)
			r.skip(uint(k))

			return x
		}
	case 6:
		x, ok := ref.uBitVar()

		return "readUBitVar", x, ok, func() any { return r.readUBitVar() }
	case 7:
		x, ok := ref.uBitVarFP()

		return "readUBitVarFP", x, ok, func() any { return r.readUBitVarFP() }
	case 8:
		x, ok := ref.varUint32()

		want := int32(x >> 1)
		if x&1 == 1 {
			want = ^want
		}

		return "readVarInt32", want, ok, func() any { return r.readVarInt32() }
	default:
		x, ok := ref.read(32)

		return "readLeUint32", uint32(x), ok, func() any { return r.readLeUint32() }
	}
}

// Sizes come from the demo's schema and may be anything. With 32-bit ints, skipping some of them
// must not overflow the position, which would move the reader back.
func TestSkip_HugeSize(t *testing.T) {
	t.Parallel()

	for _, n := range []uint{25, 1 << 31, math.MaxUint32, math.MaxUint} {
		r := newReader([]byte{1, 2, 3, 4})
		r.skip(8)

		assert.Panics(t, func() { r.skip(n) }, n)
		assert.Equal(t, uint(8), r.pos)
	}

	// e.g. a QAngle with a BitCount of -1
	assert.Panics(t, func() { newReader(make([]byte, 100)).readBits(math.MaxUint32) })
}
