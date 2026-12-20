package sendtables

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// fieldUpdates are decoded updates of entities. What's decoded doesn't depend on the entities' state.
type fieldUpdates struct {
	updates []fieldUpdate
	// Values that don't fit into a fieldUpdate, it has their position.
	paths   []fieldPath
	vectors [][3]float32
	others  []any
}

// fieldUpdate is the update of a field, without pointers to keep it cheap.
type fieldUpdate struct {
	// value has the bits of a number (see cell), the size of a collection or the position of another value in fieldUpdates.
	value uint64
	// index is the last component of the field's path.
	// The other ones are those of the last path with kindPath: successive updates mostly have the same.
	index uint32
	kind  valueKind
}

func (u *fieldUpdates) reset() {
	clear(u.others) // don't keep the values alive

	u.updates, u.paths, u.vectors, u.others = u.updates[:0], u.paths[:0], u.vectors[:0], u.others[:0]
}

// maxFieldUpdates bounds the field updates of one entity update or one instance baseline (16 MiB of fieldUpdate),
// which are all read before they're applied, so crafted field paths with indices in range can't allocate GBs (#907).
// The most across 92 real demos (2023-2026) is 3,498 (incl. the updates that set the parent of a path).
const maxFieldUpdates = 1 << 20

// readPaths reads the field paths of an entity update and adds an update of kindUnread for each.
//
//nolint:funlen
func (u *fieldUpdates) readPaths(r *reader) {
	var (
		updates   = u.updates[:min(cap(u.updates), maxFieldUpdates)]
		n         = len(u.updates)
		buf, pos  = r.buf, r.pos
		fp        fieldPath
		last      = -1 // last component of fp, only up to date there when fp is added
		newParent = true
	)

	for {
		// Checked while the paths are read, so corrupt data can't make a lot of them (#873). Negative ones fail when applied.
		// All indices added so far are at most last.
		if last > maxFieldIndex {
			failFieldIndex(&fp, last)
		}

		var x uint64

		if i := pos >> 3; i+8 <= uint(len(buf)) {
			x = binary.LittleEndian.Uint64(buf[i:]) >> (pos & 7)
		} else {
			r.skip(pos - r.pos)
			x = r.peek()
		}

		run := &fpRuns[x&(1<<fpRunBits-1)]
		size, op := uint(run.bits), run.op

		if op == fpOpNone && run.count == 0 {
			code := fpLongCodes[x>>fpLongPrefixBits&(1<<(fpLongCodeBits-fpLongPrefixBits)-1)]
			size, op = uint(code.bits), code.op
		}

		// room for 3 Plus operations and the op, each with a new parent
		// len(updates) is at most maxFieldUpdates, so the limit is only checked when the buffer is full, not per path
		if n+6 > len(updates) {
			if n+6 > maxFieldUpdates {
				_panicf("entity data reaches the limit of %d field updates: corrupt or desynced demo bitstream", maxFieldUpdates)
			}

			updates = slices.Grow(updates[:n], 64)
			updates = updates[:min(cap(updates), maxFieldUpdates)]
		}

		if newParent && run.count != 0 {
			fp.path[fp.last] = int32(last + int(run.last[0]))
			updates[n] = fieldUpdate{kind: kindPath, value: uint64(len(u.paths))}
			u.paths = append(u.paths, fp)
			newParent = false
			n++
		}

		// all 3, as that's faster than branching on the count
		next := updates[n : n+3 : n+3]
		next[0] = fieldUpdate{index: uint32(last + int(run.last[0])), kind: kindUnread}
		next[1] = fieldUpdate{index: uint32(last + int(run.last[1])), kind: kindUnread}
		last += int(run.last[2])
		next[2] = fieldUpdate{index: uint32(last), kind: kindUnread}
		n += int(run.count)

		pos += size

		switch op {
		case fpOpNone:
			continue
		case fpOpPlusN:
			v, vSize := uBitVarFP(x >> (size & 63))
			last += int(v) + 5
			pos += vSize
		case fpOpFieldPathEncodeFinish:
			if last > maxFieldIndex {
				failFieldIndex(&fp, last)
			}

			r.skip(pos - r.pos)

			u.updates = updates[:n]

			return
		default:
			r.skip(pos - r.pos)

			fp.path[fp.last] = int32(last)
			fp.apply(int(op), r)
			last = int(fp.path[fp.last])
			pos = r.pos
			newParent = true
		}

		if newParent {
			fp.path[fp.last] = int32(last)
			updates[n] = fieldUpdate{kind: kindPath, value: uint64(len(u.paths))}
			u.paths = append(u.paths, fp)
			newParent = false
			n++
		}

		updates[n] = fieldUpdate{index: uint32(last), kind: kindUnread}
		n++
	}
}

// failFieldIndex panics for the last component z of fp, which is out of range, see readPaths().
func failFieldIndex(fp *fieldPath, z int) {
	fp.path[fp.last] = int32(z)
	validateFieldIndex(z, fp)
}

// decode reads an update of an entity with fields of ser from r and adds its field updates.
// ps are the active serializers of the entity's polymorphic pointers, it changes them if they're updated.
//
// If the data is corrupt, it returns the panic value and adds the updates before the corrupt one.
func (u *fieldUpdates) decode(r *reader, ser *serializer, ps []*serializer) (failure any) {
	first := len(u.updates)

	defer func() {
		if failure = recover(); failure != nil {
			u.dropUnread(first)
		}
	}()

	u.readPaths(r)

	var (
		level    fieldLevel
		buf, pos = r.buf, r.pos
		updates  = u.updates[first:]
	)

	for i := range updates {
		up := &updates[i]

		if up.kind == kindPath {
			level = ser.levelOf(&u.paths[up.value], ps)

			continue
		}

		f := level.field(int(up.index))
		d := &f.decoder

		// Numbers, most of all values, as long as there are enough bytes to not have to check the size.
		if at := pos >> 3; at+8 <= uint(len(buf)) {
			x := binary.LittleEndian.Uint64(buf[at:]) >> (pos & 7)

			if d.kind == decodeBits {
				up.value, up.kind = x&(1<<(d.bits&63)-1), d.typ
				pos += uint(d.bits)

				continue
			}

			if value, size := d.number(x); size != 0 {
				up.value, up.kind = value, d.typ
				pos += size

				continue
			}
		}

		r.pos = pos
		u.decodeOther(up, f, r, ps)
		pos = r.pos
	}

	r.pos = pos

	return nil
}

// dropUnread removes the first update without a value after the ones before first, and all after it.
// Also the path before it, as applying that creates the state of the fields below.
func (u *fieldUpdates) dropUnread(first int) {
	n := slices.IndexFunc(u.updates[first:], func(up fieldUpdate) bool { return up.kind == kindUnread })
	if n < 0 {
		return
	}

	n += first

	if n > first && u.updates[n-1].kind == kindPath {
		n--
	}

	u.updates = u.updates[:n]
}

// unreadPath returns the path of the first field whose value wasn't decoded, for messages.
func (u *fieldUpdates) unreadPath() []int32 {
	var parent uint64

	for _, up := range u.updates {
		if up.kind == kindPath {
			parent = up.value
		}

		if up.kind == kindUnread {
			fp := u.paths[parent].sibling(int32(up.index))

			return fp.components()
		}
	}

	return nil
}

// decodeOther reads the value of the update up of field f, of any kind.
func (u *fieldUpdates) decodeOther(up *fieldUpdate, f *field, r *reader, ps []*serializer) {
	d := &f.decoder

	switch d.kind { //nolint:exhaustive // the others are numbers
	case decodeVarUint64:
		up.value, up.kind = r.readVarUint64(), kindUint64
	case decodeFixed64:
		up.value, up.kind = r.readLeUint64(), kindUint64
	case decodeVector:
		u.addVector(up, [3]float32{d.elem.float(r), d.elem.float(r), d.elem.float(r)})
	case decodeOptVector:
		u.addVector(up, d.optVector(r))
	case decodeNormal:
		u.addVector(up, r.read3BitNormal())
	case decodeString:
		u.addOther(up, kindOther, r.readString())
	case decodeBytes:
		u.addOther(up, kindOther, bytes.Clone(r.readBytes(r.readVarUint32())))
	case decodeFloats:
		v := make([]float32, d.bits)
		for i := range v {
			v[i] = d.elem.float(r)
		}

		u.addOther(up, kindOther, v)
	case decodeCollection:
		size := r.readVarUint32()
		if size > maxFieldIndex {
			_panicf("variable collection size %d out of range [0, %d] (path %v): corrupt or desynced demo bitstream", size, maxFieldIndex, u.unreadPath())
		}

		up.value, up.kind = uint64(size), kindFields
	case decodePoly:
		pu := &polyUpdate{id: f.polySerializerID}
		if r.readBoolean() {
			pu.ser = f.polyTypes[r.readUBitVar()]
		}

		ps[pu.id] = pu.ser
		u.addOther(up, kindPoly, pu)
	default:
		value, size := d.number(r.peek())
		r.skip(size)

		up.value, up.kind = value, d.typ
	}
}

func (u *fieldUpdates) addVector(up *fieldUpdate, v [3]float32) {
	up.value, up.kind = uint64(len(u.vectors)), kindVector
	u.vectors = append(u.vectors, v)
}

func (u *fieldUpdates) addOther(up *fieldUpdate, kind valueKind, v any) {
	up.value, up.kind = uint64(len(u.others)), kind
	u.others = append(u.others, v)
}
