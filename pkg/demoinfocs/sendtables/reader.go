package sendtables

import (
	"encoding/binary"
	"math"
	"math/bits"
	"sync"
)

// f32CacheEntry caches a pre-boxed any for a given float32 bit pattern.
type f32CacheEntry struct {
	bits  uint32
	boxed any
}

// reader performs read operations against a buffer
type reader struct {
	buf      []byte
	size     uint32
	pos      uint32
	bitVal   uint64 // the next bitCount stream bits, LSB first; bits above bitCount are zero
	bitCount uint32 // number of buffered bits in bitVal; the stream position is pos*8 - bitCount
	strBuf   []byte // reusable buffer for readString
	// f32Cache is a direct-mapped cache of pre-boxed float32 any values.
	// Indexed by (bits & f32CacheMask); same bits == same float32 value so reuse is safe.
	// Retained across pool reuse to maximise hit rate; no reset needed on newReader.
	f32Cache [4096]f32CacheEntry
	// v3Cache is a direct-mapped cache of pre-boxed [3]float32 any values,
	// keyed by the three IEEE-754 bit patterns. Angles repeat heavily across
	// ticks (stationary players), so a hit avoids the array boxing allocation.
	v3Cache [1024]v3CacheEntry
	// polyScratch is reused by polymorphic pointer base decoders to return
	// *polyUpdate without allocating. Safe because readFields consumes the
	// returned value synchronously before the next decode on the same reader.
	polyScratch polyUpdate
}

const f32CacheMask = uint32(4096 - 1) // must match f32Cache array size
const v3CacheMask = uint32(1024 - 1)  // must match v3Cache array size

// v3CacheEntry caches a pre-boxed [3]float32 for a given bit-pattern triple.
type v3CacheEntry struct {
	bits  [3]uint32
	boxed any
}

// cachedVec3 returns a pre-boxed any for the given [3]float32, allocating and
// caching on miss. See f32Cache for the rationale of direct-mapped reuse.
func (r *reader) cachedVec3(v [3]float32) any {
	xb := math.Float32bits(v[0])
	yb := math.Float32bits(v[1])
	zb := math.Float32bits(v[2])

	idx := (xb ^ (xb >> 16) ^ yb ^ (yb >> 16) ^ zb ^ (zb >> 16)) & v3CacheMask

	e := &r.v3Cache[idx]
	if e.boxed != nil && e.bits == [3]uint32{xb, yb, zb} {
		return e.boxed
	}

	b := any(v)
	e.bits = [3]uint32{xb, yb, zb}
	e.boxed = b

	return b
}

// cachedFloat32 returns a pre-boxed any for the given float32 bit pattern,
// allocating and caching on miss. Zero is handled by the caller where possible.
func (r *reader) cachedFloat32(bits uint32) any {
	// Mix high bits (exponent+sign) into the index to reduce collisions for
	// clusters of similar values (e.g., nearby positions, velocities).
	idx := (bits ^ (bits >> 16)) & f32CacheMask

	e := &r.f32Cache[idx]
	if e.bits == bits && e.boxed != nil {
		return e.boxed
	}

	v := any(math.Float32frombits(bits))
	e.bits = bits
	e.boxed = v

	return v
}

var readerPool = sync.Pool{
	New: func() any { return &reader{} },
}

// newReader returns a reader for buf, reusing pooled instances where possible.
func newReader(buf []byte) *reader {
	r := readerPool.Get().(*reader)
	r.buf = buf
	r.size = uint32(len(buf))
	r.pos = 0
	r.bitVal = 0
	r.bitCount = 0
	// strBuf is intentionally kept to reuse its backing array
	return r
}

// release returns the reader to the pool for reuse.
func (r *reader) release() {
	r.buf = nil
	readerPool.Put(r)
}

// remBytes calculates the number of unread whole bytes, including those buffered in bitVal
func (r *reader) remBytes() uint32 {
	return r.size - r.pos + r.bitCount>>3
}

// nextByte reads the next byte from the buffer.
// The panic is in a separate noinline function so this hot path can be inlined.
func (r *reader) nextByte() byte {
	if r.pos >= r.size {
		r.nextBytePanic()
	}

	x := r.buf[r.pos]
	r.pos++

	return x
}

//go:noinline
func (r *reader) nextBytePanic() {
	_panicf("nextByte: insufficient buffer (%d of %d)", r.pos, r.size)
}

// refillWord tops bitVal up to 56-63 bits with a single 64-bit load.
// Preconditions: r.bitCount < 56 and at least 8 bytes remain in buf.
func (r *reader) refillWord() {
	r.bitVal |= binary.LittleEndian.Uint64(r.buf[r.pos:]) << r.bitCount
	k := (63 - r.bitCount) >> 3
	r.pos += k
	r.bitCount += k << 3
	r.bitVal &= 1<<r.bitCount - 1 // drop the partial byte that didn't fit
}

// readBits returns the uint32 value for the given number of sequential bits
func (r *reader) readBits(n uint32) uint32 {
	if n > r.bitCount {
		if r.size-r.pos >= 8 {
			r.refillWord()
		} else {
			for n > r.bitCount {
				r.bitVal |= uint64(r.nextByte()) << r.bitCount
				r.bitCount += 8
			}
		}
	}

	x := (r.bitVal & ((1 << n) - 1))
	r.bitVal >>= n
	r.bitCount -= n

	return uint32(x)
}

// peekBits returns the next n bits (n <= 32) without consuming them.
// Bits beyond the end of the stream read as zero; callers must treat the
// peeked value as speculative until skipBits has consumed a valid prefix.
// Unlike readBits this never panics, so peek + skip is safe for LUT-driven
// decoding near the end of the stream.
func (r *reader) peekBits(n uint32) uint32 {
	if r.bitCount < n {
		r.peekRefill(n)
	}

	return uint32(r.bitVal & ((1 << n) - 1))
}

// peekRefill buffers at least n bits, or all remaining ones, without panicking.
// Kept out of peekBits so that stays inlinable.
func (r *reader) peekRefill(n uint32) {
	if r.size-r.pos >= 8 {
		r.refillWord()

		return
	}

	for r.bitCount < n && r.pos < r.size {
		r.bitVal |= uint64(r.buf[r.pos]) << r.bitCount
		r.pos++
		r.bitCount += 8
	}
}

// skipBits consumes n bits previously returned by peekBits.
// Precondition: n bits are available in the stream.
func (r *reader) skipBits(n uint32) {
	if n > r.bitCount {
		_panicf("skipBits: insufficient bits (%d > %d)", n, r.bitCount)
	}

	r.bitVal >>= n
	r.bitCount -= n
}

// readByte reads a single byte
func (r *reader) readByte() byte {
	// Fast path if we're byte aligned
	if r.bitCount == 0 {
		return r.nextByte()
	}

	return byte(r.readBits(8))
}

// readBytes reads the given number of bytes.
// The bounds are checked before any allocation: n is often decoded from the
// bitstream and an unbounded make() could allocate GBs on a corrupt demo.
func (r *reader) readBytes(n uint32) []byte {
	if n > r.remBytes() {
		_panicf("readBytes: insufficient buffer (%d of %d)", uint64(r.pos)+uint64(n), r.size)
	}

	// Fast path if we're byte aligned: hand back buffered whole bytes to buf and slice it
	if r.bitCount&7 == 0 {
		r.pos -= r.bitCount >> 3
		r.bitVal, r.bitCount = 0, 0
		r.pos += n

		return r.buf[r.pos-n : r.pos]
	}

	buf := make([]byte, n)

	for i := uint32(0); i < n; i++ {
		buf[i] = byte(r.readBits(8))
	}

	return buf
}

// readLeUint32 reads an little-endian uint32
func (r *reader) readLeUint32() uint32 {
	// Fast path if we're byte aligned
	if r.bitCount == 0 {
		return binary.LittleEndian.Uint32(r.readBytes(4))
	}

	return r.readBits(32)
}

// readLeUint64 reads a little-endian uint64
func (r *reader) readLeUint64() uint64 {
	return binary.LittleEndian.Uint64(r.readBytes(8))
}

// readVarUint32 reads an unsigned 32-bit varint of at most 5 bytes.
// With 40 bits buffered it decodes them branch-free: the first byte with
// a clear high bit ends the varint, then the 7-bit groups are compacted.
func (r *reader) readVarUint32() uint32 {
	if r.bitCount < 40 && r.size-r.pos >= 8 {
		r.refillWord()
	}

	if r.bitCount < 40 {
		return r.readVarUint32Slow()
	}

	x := r.bitVal
	n := uint32(min(bits.TrailingZeros64(^x&0x80_8080_8080)+1, 40)) // bits in the varint

	r.bitVal >>= n
	r.bitCount -= n
	x &= 1<<n - 1

	return uint32(x&0x7f | x>>1&0x3f80 | x>>2&0x1f_c000 | x>>3&0xfe0_0000 | x>>4&0x7_f000_0000)
}

// readVarUint32Slow reads a varint byte by byte, for the tail of the buffer.
func (r *reader) readVarUint32Slow() uint32 {
	var x, s uint32

	for {
		b := uint32(r.readByte())
		x |= (b & 0x7F) << s

		s += 7
		if ((b & 0x80) == 0) || (s == 35) {
			break
		}
	}

	return x
}

// readVarInt64 reads a signed 32-bit varint
func (r *reader) readVarInt32() int32 {
	ux := r.readVarUint32()

	x := int32(ux >> 1)
	if ux&1 != 0 {
		x = ^x
	}

	return x
}

// readVarUint64 reads an unsigned 64-bit varint
func (r *reader) readVarUint64() uint64 {
	var x, s uint64

	for i := 0; ; i++ {
		b := r.readByte()
		if b < 0x80 {
			if i > 9 || i == 9 && b > 1 {
				_panicf("read overflow: varint overflows uint64")
			}

			return x | uint64(b)<<s
		}

		x |= uint64(b&0x7f) << s
		s += 7
	}
}

// readBoolean reads and interprets a single bit as true or false.
// Implemented as a direct bit extraction rather than calling readBits(1)
// so that this hot function can be inlined by the compiler.
// The refill is extracted into a noinline helper to keep the budget low.
func (r *reader) readBoolean() bool {
	if r.bitCount == 0 {
		r.refill()
	}

	b := r.bitVal&1 == 1
	r.bitVal >>= 1
	r.bitCount--

	return b
}

//go:noinline
func (r *reader) refill() {
	if r.size-r.pos >= 8 {
		r.refillWord()

		return
	}

	if r.pos >= r.size {
		r.nextBytePanic()
	}

	r.bitVal = uint64(r.buf[r.pos])
	r.pos++
	r.bitCount = 8
}

// readUBitVar reads a variable length uint32 with encoding in last to bits of 6 bit group
func (r *reader) readUBitVar() uint32 {
	ret := r.readBits(6)

	switch ret & 0x30 {
	case 16:
		ret = (ret & 15) | (r.readBits(4) << 4)

	case 32:
		ret = (ret & 15) | (r.readBits(8) << 4)

	case 48:
		ret = (ret & 15) | (r.readBits(28) << 4)
	}

	return ret
}

// readUBitVarFP reads a variable length uint32 encoded using fieldpath encoding
func (r *reader) readUBitVarFP() uint32 {
	if r.readBoolean() {
		return r.readBits(2)
	}

	if r.readBoolean() {
		return r.readBits(4)
	}

	if r.readBoolean() {
		return r.readBits(10)
	}

	if r.readBoolean() {
		return r.readBits(17)
	}

	return r.readBits(31)
}

func (r *reader) readUBitVarFieldPath() int {
	return int(r.readUBitVarFP())
}

// readString reads a null terminated string
func (r *reader) readString() string {
	r.strBuf = r.strBuf[:0]
	for {
		b := r.readByte()
		if b == 0 {
			break
		}

		r.strBuf = append(r.strBuf, b)
	}

	return string(r.strBuf)
}

// readCoord reads a coord as a float32
func (r *reader) readCoord() float32 {
	value := float32(0.0)

	intval := r.readBits(1)
	fractval := r.readBits(1)
	signbit := false

	if intval != 0 || fractval != 0 {
		signbit = r.readBoolean()

		if intval != 0 {
			intval = r.readBits(14) + 1
		}

		if fractval != 0 {
			fractval = r.readBits(5)
		}

		value = float32(intval) + float32(float32(fractval)*(1.0/(1<<5)))

		// Fixup the sign if negative.
		if signbit {
			value = -value
		}
	}

	return value
}

// readAngle reads a bit angle of the given size
func (r *reader) readAngle(n uint32) float32 {
	return float32(r.readBits(n)) * float32(360.0) / float32(int(1<<n))
}

// readNormal reads a normalized float vector
func (r *reader) readNormal() float32 {
	isNeg := r.readBoolean()
	len := r.readBits(11) //nolint:revive
	ret := float32(len) * float32(1.0/(float32(1<<11)-1.0))

	if isNeg {
		return -ret
	} else { //nolint:revive
		return ret
	}
}

// read3BitNormal reads a normalized float vector
func (r *reader) read3BitNormal() [3]float32 {
	var ret [3]float32

	hasX := r.readBoolean()
	hasY := r.readBoolean()

	if hasX {
		ret[0] = r.readNormal()
	}

	if hasY {
		ret[1] = r.readNormal()
	}

	negZ := r.readBoolean()
	prodsum := float32(ret[0]*ret[0]) + float32(ret[1]*ret[1])

	if prodsum < 1.0 {
		ret[2] = float32(math.Sqrt(float64(1.0 - prodsum)))
	} else {
		ret[2] = 0.0
	}

	if negZ {
		ret[2] = -ret[2]
	}

	return ret
}
