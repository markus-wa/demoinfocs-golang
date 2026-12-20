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
	buf    []byte
	pos    uint   // position in the stream, in bits
	strBuf []byte // reusable buffer for readString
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
	r.pos = 0
	// strBuf is intentionally kept to reuse its backing array
	return r
}

// release returns the reader to the pool for reuse.
func (r *reader) release() {
	r.buf = nil
	readerPool.Put(r)
}

// remBytes calculates the number of unread whole bytes
func (r *reader) remBytes() uint32 {
	return uint32(uint(len(r.buf)) - (r.pos+7)>>3)
}

// peekedBits is the number of bits peek returns at least.
const peekedBits = 57

// peek returns the next bits (at least peekedBits) without consuming them.
// Bits beyond the end of the stream read as zero, skip() panics if they're consumed.
func (r *reader) peek() uint64 {
	if i := r.pos >> 3; i+8 <= uint(len(r.buf)) {
		return binary.LittleEndian.Uint64(r.buf[i:]) >> (r.pos & 7)
	}

	return r.peekTail()
}

// peekTail is peek for the last bytes of buf.
//
//go:noinline
func (r *reader) peekTail() uint64 {
	var tail [8]byte

	copy(tail[:], r.buf[min(r.pos>>3, uint(len(r.buf))):])

	return binary.LittleEndian.Uint64(tail[:]) >> (r.pos & 7)
}

// skip consumes n bits.
func (r *reader) skip(n uint) {
	if n > uint(len(r.buf))*8-r.pos {
		r.overrun(n)
	}

	r.pos += n
}

//go:noinline
func (r *reader) overrun(n uint) {
	_panicf("insufficient buffer (%d bits at %d of %d)", n, r.pos, uint(len(r.buf))*8)
}

// readBits returns the uint32 value for the given number (at most 32) of sequential bits
func (r *reader) readBits(n uint32) uint32 {
	x := r.peek() & (1<<n - 1)
	r.skip(uint(n))

	return uint32(x)
}

// readByte reads a single byte
func (r *reader) readByte() byte {
	return byte(r.readBits(8))
}

// readBytes reads the given number of bytes.
// The bounds are checked before any allocation: n is often decoded from the
// bitstream and an unbounded make() could allocate GBs on a corrupt demo.
func (r *reader) readBytes(n uint32) []byte {
	if n > r.remBytes() {
		_panicf("readBytes: insufficient buffer (%d of %d)", uint64((r.pos+7)>>3)+uint64(n), len(r.buf))
	}

	// Fast path if we're byte aligned: slice buf
	if r.pos&7 == 0 {
		i := r.pos >> 3
		r.pos += uint(n) << 3

		return r.buf[i : i+uint(n)]
	}

	buf := make([]byte, n)

	for i := range buf {
		buf[i] = r.readByte()
	}

	return buf
}

// readLeUint32 reads an little-endian uint32
func (r *reader) readLeUint32() uint32 {
	return r.readBits(32)
}

// readLeUint64 reads a little-endian uint64
func (r *reader) readLeUint64() uint64 {
	return binary.LittleEndian.Uint64(r.readBytes(8))
}

// readVarUint32 reads an unsigned 32-bit varint of at most 5 bytes.
func (r *reader) readVarUint32() uint32 {
	x, n := varUint32(r.peek())
	r.skip(n)

	return x
}

// varUint32 decodes the varint at the start of x branch-free, it returns its value and size in bits:
// the first byte with a clear high bit ends the varint, then the 7-bit groups are compacted.
func varUint32(x uint64) (v uint32, n uint) {
	n = min(uint(bits.TrailingZeros64(^x&0x80_8080_8080))+1, 40)
	x &= 1<<n - 1

	return uint32(x&0x7f | x>>1&0x3f80 | x>>2&0x1f_c000 | x>>3&0xfe0_0000 | x>>4&0x7_f000_0000), n
}

// readVarInt32 reads a signed 32-bit varint
func (r *reader) readVarInt32() int32 {
	x := r.readVarUint32()

	return int32(x>>1) ^ -int32(x&1)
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
func (r *reader) readBoolean() bool {
	return r.readBits(1) == 1
}

// uBitVarBits has the number of bits that follow the 6 bit group of a ubitvar, one byte per value of the group's upper bits.
const uBitVarBits = 28<<24 | 8<<16 | 4<<8

// readUBitVar reads a variable length uint32 with encoding in last to bits of 6 bit group
func (r *reader) readUBitVar() uint32 {
	x := r.peek()
	n := uint(uBitVarBits >> (x >> 4 & 3 * 8) & 0xff)
	r.skip(6 + n)

	return uint32(x&15 | x>>6&(1<<n-1)<<4)
}

// readUBitVarFP reads a variable length uint32 encoded using fieldpath encoding
func (r *reader) readUBitVarFP() uint32 {
	x, n := uBitVarFP(r.peek())
	r.skip(n)

	return x
}

// uBitVarFP decodes the value of readUBitVarFP at the start of x, it returns its value and size in bits.
func uBitVarFP(x uint64) (v uint32, n uint) {
	switch {
	case x&1 != 0:
		return uint32(x >> 1 & (1<<2 - 1)), 1 + 2
	case x&2 != 0:
		return uint32(x >> 2 & (1<<4 - 1)), 2 + 4
	case x&4 != 0:
		return uint32(x >> 3 & (1<<10 - 1)), 3 + 10
	case x&8 != 0:
		return uint32(x >> 4 & (1<<17 - 1)), 4 + 17
	}

	return uint32(x >> 4 & (1<<31 - 1)), 4 + 31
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
