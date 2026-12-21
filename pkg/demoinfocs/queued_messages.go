package demoinfocs

import (
	"encoding/binary"
	"fmt"
	"io"
	"math/bits"
	"reflect"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// queuedMsg is an object for the handlers of Parser.msgDispatcher.
type queuedMsg struct {
	msg any // nil for encoded messages, or their *packetEntities

	// Encoded messages are only decoded if they have a handler once it's their turn, see Parser.handleMsg().
	typ     *msgType // nil unless the message is encoded
	encoded []byte   // in the arena of the frameBatch
}

// msgType is a type of protobuf message.
type msgType struct {
	goType     reflect.Type // of the pointer to the message
	descriptor protoreflect.MessageDescriptor
	decode     func([]byte) (proto.Message, error)
}

func newMsgType(create func() proto.Message) *msgType {
	m := create()

	return &msgType{
		goType:     reflect.TypeOf(m),
		descriptor: m.ProtoReflect().Descriptor(),
		decode: func(b []byte) (proto.Message, error) {
			m := create()

			return m, proto.Unmarshal(b, m)
		},
	}
}

var (
	packetType = newMsgType(func() proto.Message { return new(msg.CDemoPacket) })

	// cstvPacketType is the type of the packets of CSTV broadcasts, which are only the data.
	cstvPacketType = &msgType{
		goType: packetType.goType,
		decode: func(b []byte) (proto.Message, error) { return &msg.CDemoPacket{Data: append([]byte{}, b...)}, nil },
	}

	packetEntitiesType = reflect.TypeFor[*msg.CSVCMsg_PacketEntities]()
)

// netMsgType returns the type of the net-messages of type t, or nil if it's unknown.
func (p *Parser) netMsgType(t int32) *msgType {
	typ, ok := p.netMsgTypes[t]
	if !ok {
		create := msgCreatorForType(t)
		if create == nil {
			return nil // not kept, a corrupt demo can contain any number of unknown types
		}

		typ = newMsgType(create)
		p.netMsgTypes[t] = typ
	}

	return typ
}

// handleMsg calls the handlers of m, it's called on the message-handling goroutine.
func (p *Parser) handleMsg(m *queuedMsg) {
	if m.typ == nil {
		p.msgDispatcher.Dispatch(m.msg)

		return
	}

	if entities, ok := m.msg.(*packetEntities); ok && !p.msgDispatcher.HasUserHandlersOf(m.typ.goType) {
		p.handlePacketEntities(&entities.msg)

		return
	}

	if !p.msgDispatcher.HasHandlersOf(m.typ.goType) {
		return
	}

	decoded, err := m.typ.decode(m.encoded)
	if err != nil {
		panic(fmt.Errorf("failed to unmarshal %v: %w", m.typ.goType, err))
	}

	p.msgDispatcher.Dispatch(decoded)
}

// packetEntities is a message with only the fields the parser uses. It's reused, and so are its bytes.
type packetEntities struct {
	msg msg.CSVCMsg_PacketEntities

	// The values of the message's fields.
	updatedEntries   int32
	isDelta          bool
	serverTick       uint32
	hasPvsVisBitsDep uint32
}

// Field numbers of CSVCMsg_PacketEntities.
const (
	packetEntitiesFieldUpdatedEntries = 2
	packetEntitiesFieldLegacyIsDelta  = 3
	packetEntitiesFieldEntityData     = 7
	packetEntitiesFieldServerTick     = 12
	packetEntitiesFieldHasPvsVisBits  = 16
)

// decode sets the fields to those of the encoded message b, whose bytes are used by the message.
// It's false if proto.Unmarshal() may fail for b, see validMessage().
func (e *packetEntities) decode(b []byte, descriptor protoreflect.MessageDescriptor) bool {
	m := &e.msg
	m.UpdatedEntries, m.LegacyIsDelta, m.EntityData, m.ServerTick, m.HasPvsVisBitsDeprecated = nil, nil, nil, nil, nil

	for len(b) > 0 {
		num, typ, n := consumeTag(b)
		if n < 0 {
			return false
		}

		b = b[n:]

		n = consumeValidField(num, typ, b, descriptor)
		if n < 0 {
			return false
		}

		value := b[:n]
		b = b[n:]

		switch {
		case typ == protowire.BytesType && num == packetEntitiesFieldEntityData:
			m.EntityData, _ = protowire.ConsumeBytes(value)

		case typ == protowire.VarintType:
			v, _ := protowire.ConsumeVarint(value)

			switch num { //nolint:exhaustive // its constants are no fields
			case packetEntitiesFieldUpdatedEntries:
				e.updatedEntries = int32(v)
				m.UpdatedEntries = &e.updatedEntries
			case packetEntitiesFieldLegacyIsDelta:
				e.isDelta = protowire.DecodeBool(v)
				m.LegacyIsDelta = &e.isDelta
			case packetEntitiesFieldServerTick:
				e.serverTick = uint32(v)
				m.ServerTick = &e.serverTick
			case packetEntitiesFieldHasPvsVisBits:
				e.hasPvsVisBitsDep = uint32(v)
				m.HasPvsVisBitsDeprecated = &e.hasPvsVisBitsDep
			}
		}
	}

	return true
}

// validMessage reports whether proto.Unmarshal() succeeds for the encoded message b.
// It may be false for valid messages that use features that are rare in net-messages (e.g. groups and extensions).
func validMessage(b []byte, descriptor protoreflect.MessageDescriptor) bool {
	if descriptor.RequiredNumbers().Len() > 0 {
		return false
	}

	for len(b) > 0 {
		num, typ, n := consumeTag(b)
		if n < 0 {
			return false
		}

		b = b[n:]

		n = consumeValidField(num, typ, b, descriptor)
		if n < 0 {
			return false
		}

		b = b[n:]
	}

	return true
}

// consumeValidField returns the length of the value of field num at the beginning of b,
// or a negative number if validMessage() is false for the message.
func consumeValidField(num protowire.Number, typ protowire.Type, b []byte, message protoreflect.MessageDescriptor) int {
	const invalid = -1

	if num > protowire.MaxValidNumber {
		return invalid
	}

	n := consumeFieldValue(num, typ, b)
	if n < 0 || typ == protowire.VarintType || typ == protowire.Fixed32Type || typ == protowire.Fixed64Type {
		return n
	}

	if typ != protowire.BytesType || message.ExtensionRanges().Has(num) {
		return invalid
	}

	field := message.Fields().ByNumber(num)
	if field == nil {
		return n
	}

	switch field.Kind() { //nolint:exhaustive // numbers have a default
	case protoreflect.MessageKind:
		value, _ := protowire.ConsumeBytes(b)
		if field.IsMap() || !validMessage(value, field.Message()) {
			return invalid
		}

	case protoreflect.StringKind:
		if field.ParentFile().Syntax() != protoreflect.Proto2 { // others have to be valid UTF-8
			return invalid
		}

	case protoreflect.BytesKind:

	default:
		if field.IsList() { // packed
			return invalid
		}
	}

	return n
}

// demoPacketData returns the data of an encoded CDemoPacket.
func demoPacketData(b []byte) ([]byte, error) {
	const fieldData = 3

	if !validMessage(b, packetType.descriptor) {
		m := new(msg.CDemoPacket)

		err := proto.Unmarshal(b, m)

		return m.GetData(), err
	}

	var data []byte

	for len(b) > 0 {
		num, typ, n := consumeTag(b)
		b = b[n:]

		if num == fieldData && typ == protowire.BytesType {
			data, _ = protowire.ConsumeBytes(b)
		}

		b = b[consumeFieldValue(num, typ, b):]
	}

	return data, nil
}

// netMsgReader reads the encoded net-messages of a packet.
type netMsgReader struct {
	data []byte
	pos  uint64 // in bits
}

// more reports whether there may be another message, the last bits are padding.
func (r *netMsgReader) more() bool {
	return r.pos+7 < uint64(len(r.data))<<3
}

// peek returns the next bits (at least 57), they're 0 after the end of the data.
func (r *netMsgReader) peek() uint64 {
	i := r.pos >> 3
	if i+8 <= uint64(len(r.data)) {
		return binary.LittleEndian.Uint64(r.data[i:]) >> (r.pos & 7)
	}

	var b [8]byte

	if i < uint64(len(r.data)) {
		copy(b[:], r.data[i:])
	}

	return binary.LittleEndian.Uint64(b[:]) >> (r.pos & 7)
}

// readHeader reads the type and size of the next message.
func (r *netMsgReader) readHeader() (t int32, size uint32, err error) {
	// see bitread.BitReader.ReadUBitInt()
	bits := r.peek()
	v := bits & 15
	more := bits >> 6

	switch bits >> 4 & 3 {
	case 0:
		r.pos += 6
	case 1:
		v |= more & (1<<4 - 1) << 4
		r.pos += 6 + 4
	case 2:
		v |= more & (1<<8 - 1) << 4
		r.pos += 6 + 8
	case 3:
		v |= more & (1<<28 - 1) << 4
		r.pos += 6 + 28
	}

	// see bitread.BitReader.ReadVarInt32()
	bits = r.peek()

	for shift := 0; shift < 5*7; shift += 7 {
		size |= uint32(bits&0x7f) << shift
		last := bits&0x80 == 0
		bits >>= 8
		r.pos += 8

		if last {
			break
		}
	}

	total := uint64(len(r.data)) << 3
	if r.pos > total {
		return 0, 0, panics.NewFailure(io.ErrUnexpectedEOF)
	}

	if remaining := total - r.pos; uint64(size)<<3 > remaining {
		//nolint:err113 // only used as cause of a DecodeError
		return 0, 0, fmt.Errorf("size %d of net-message of type %d exceeds the remaining %d bytes of the packet",
			size, int32(v), remaining>>3)
	}

	return int32(v), size, nil
}

// read reads a message of size len(dst) into dst, see readHeader().
func (r *netMsgReader) read(dst []byte) {
	src := r.data[r.pos>>3:]
	shift := r.pos & 7
	r.pos += uint64(len(dst)) << 3

	if shift == 0 {
		copy(dst, src)

		return
	}

	src = src[:len(dst)+1] // the last bits are in the byte after
	i := 0

	if len(src) >= 16 {
		w := binary.LittleEndian.Uint64(src)

		for ; i+16 <= len(src); i += 8 {
			next := binary.LittleEndian.Uint64(src[i+8 : i+16])
			binary.LittleEndian.PutUint64(dst[i:i+8], w>>shift|next<<(64-shift))
			w = next
		}
	}

	for ; i < len(dst); i++ {
		dst[i] = src[i]>>shift | src[i+1]<<(8-shift)
	}
}

func (r *netMsgReader) skip(size uint32) {
	r.pos += uint64(size) << 3
}

// consumeTag is protowire.ConsumeTag() without a call for field numbers below 16.
func consumeTag(b []byte) (protowire.Number, protowire.Type, int) {
	if len(b) > 0 && b[0] >= 1<<3 && b[0] < 1<<7 {
		return protowire.Number(b[0] >> 3), protowire.Type(b[0] & 7), 1
	}

	return protowire.ConsumeTag(b)
}

// consumeFieldValue is protowire.ConsumeFieldValue(), but without a call for varints of up to 8 bytes,
// fixed-size values and lengths of up to 2 bytes.
func consumeFieldValue(num protowire.Number, typ protowire.Type, b []byte) int {
	switch typ { //nolint:exhaustive // groups aren't faster
	case protowire.VarintType:
		if len(b) >= 8 {
			// the first byte without the continuation bit ends the varint
			if end := ^binary.LittleEndian.Uint64(b) & 0x8080808080808080; end != 0 {
				return bits.TrailingZeros64(end)>>3 + 1
			}
		} else if len(b) > 0 && b[0] < 1<<7 {
			return 1
		}
	case protowire.Fixed32Type:
		if len(b) >= 4 {
			return 4
		}
	case protowire.Fixed64Type:
		if len(b) >= 8 {
			return 8
		}
	case protowire.BytesType:
		if len(b) > 0 && b[0] < 1<<7 {
			if n := 1 + int(b[0]); n <= len(b) {
				return n
			}
		} else if len(b) > 1 && b[1] < 1<<7 {
			if n := 2 + (int(b[0]&(1<<7-1)) | int(b[1])<<7); n <= len(b) {
				return n
			}
		}
	}

	return protowire.ConsumeFieldValue(num, typ, b)
}
