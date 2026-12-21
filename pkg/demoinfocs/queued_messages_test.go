package demoinfocs

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/markus-wa/demoinfocs-golang/v6/internal/bitread"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// allNetMsgTypes returns the types of all known net-messages.
func allNetMsgTypes() (types []*msgType) {
	p := &Parser{netMsgTypes: make(map[int32]*msgType)}

	for t := range int32(1000) {
		if typ := p.netMsgType(t); typ != nil {
			types = append(types, typ)
		}
	}

	return types
}

// randomEncoded returns an encoded message with random fields, some of which have a wrong type or are unknown.
func randomEncoded(r *rand.Rand, descriptor protoreflect.MessageDescriptor, depth int) []byte {
	var b []byte

	fields := descriptor.Fields()

	for range r.IntN(6) {
		num, typ := protowire.Number(1+r.IntN(40)), protowire.VarintType

		var sub protoreflect.MessageDescriptor

		if fields.Len() > 0 && r.IntN(8) > 0 {
			field := fields.Get(r.IntN(fields.Len()))
			num = field.Number()
			sub = field.Message()

			switch field.Kind() { //nolint:exhaustive // others are varints
			case protoreflect.MessageKind, protoreflect.StringKind, protoreflect.BytesKind:
				typ = protowire.BytesType
			case protoreflect.FloatKind, protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind:
				typ = protowire.Fixed32Type
			case protoreflect.DoubleKind, protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind:
				typ = protowire.Fixed64Type
			}
		}

		if r.IntN(16) == 0 {
			typ = protowire.Type(r.IntN(8))
		}

		b = protowire.AppendTag(b, num, typ)

		switch typ { //nolint:exhaustive // groups have no value
		case protowire.VarintType:
			b = protowire.AppendVarint(b, r.Uint64()>>r.IntN(64))
		case protowire.Fixed32Type:
			b = protowire.AppendFixed32(b, r.Uint32())
		case protowire.Fixed64Type:
			b = protowire.AppendFixed64(b, r.Uint64())
		case protowire.BytesType:
			if sub != nil && depth < 4 {
				b = protowire.AppendBytes(b, randomEncoded(r, sub, depth+1))
			} else {
				b = protowire.AppendBytes(b, []byte{0xff, 0xfe, byte(r.IntN(256))}[:r.IntN(4)])
			}
		}
	}

	if len(b) > 0 && r.IntN(8) == 0 {
		b[r.IntN(len(b))] ^= 1 << r.IntN(8)
	}

	return b
}

func assertValidMessage(t *testing.T, b []byte, typ *msgType) bool {
	t.Helper()

	valid := validMessage(b, typ.descriptor)

	if _, err := typ.decode(b); err != nil {
		require.False(t, valid, "%v: %x: %v", typ.goType, b, err)
	}

	return valid
}

// Messages that can't be decoded are never valid, also if they're unusual.
func TestValidMessage(t *testing.T) {
	t.Parallel()

	r := rand.New(rand.NewPCG(1, 2))
	valid, total := 0, 0

	for _, typ := range allNetMsgTypes() {
		for range 2000 {
			total++

			if assertValidMessage(t, randomEncoded(r, typ.descriptor, 0), typ) {
				valid++
			}
		}
	}

	assert.Greater(t, valid, total/3)
	assert.Less(t, valid, total*9/10)
}

func FuzzValidMessage(f *testing.F) {
	types := allNetMsgTypes()
	r := rand.New(rand.NewPCG(1, 2))

	for i, typ := range types {
		f.Add(uint16(i), randomEncoded(r, typ.descriptor, 0))
	}

	f.Fuzz(func(t *testing.T, i uint16, b []byte) {
		assertValidMessage(t, b, types[int(i)%len(types)])
	})
}

// packetEntities has the same fields as the message, for the ones the parser uses.
func TestPacketEntities_Decode(t *testing.T) {
	t.Parallel()

	var (
		typ     = newMsgType(func() proto.Message { return new(msg.CSVCMsg_PacketEntities) })
		r       = rand.New(rand.NewPCG(1, 2))
		e       packetEntities // reused
		decoded int
	)

	for range 100000 {
		b := randomEncoded(r, typ.descriptor, 0)

		if !e.decode(b, typ.descriptor) {
			require.False(t, validMessage(b, typ.descriptor))

			continue
		}

		decoded++

		m, err := typ.decode(b)
		require.NoError(t, err)

		want := m.(*msg.CSVCMsg_PacketEntities)

		require.True(t, proto.Equal(&msg.CSVCMsg_PacketEntities{
			UpdatedEntries:          want.UpdatedEntries,
			LegacyIsDelta:           want.LegacyIsDelta,
			EntityData:              want.EntityData,
			ServerTick:              want.ServerTick,
			HasPvsVisBitsDeprecated: want.HasPvsVisBitsDeprecated,
		}, &e.msg), "%x", b)
	}

	assert.Greater(t, decoded, 10000)
}

// netMsgReader reads the same as bitread.BitReader, and fails where it does.
func TestNetMsgReader(t *testing.T) {
	t.Parallel()

	rnd := rand.New(rand.NewPCG(1, 2))

	for range 20000 {
		data := make([]byte, 8+rnd.IntN(700))

		for i := range data {
			if rnd.IntN(4) == 0 { // mostly zeros, so there are many small messages
				data[i] = byte(rnd.Uint32())
			}
		}

		var (
			r   = netMsgReader{data: data}
			old = bitread.NewSmallBitReader(bytes.NewReader(data))
		)

		for r.more() {
			require.Less(t, old.ActualPosition()+7, len(data)*8)

			gotT, gotSize, err := r.readHeader()

			var (
				wantT    int32
				wantSize uint32
			)

			if func() (failed bool) {
				defer func() { failed = recover() != nil }()

				wantT = int32(old.ReadUBitInt())
				wantSize = old.ReadVarInt32()

				return false
			}() {
				require.ErrorContains(t, err, "unexpected EOF")

				break
			}

			if uint64(wantSize)*8 > remainingBits(old, uint64(len(data))*8) {
				require.ErrorContains(t, err, "exceeds the remaining")

				break
			}

			require.NoError(t, err)
			require.Equal(t, wantT, gotT)
			require.Equal(t, wantSize, gotSize)

			got := make([]byte, gotSize)
			r.read(got)
			require.Equal(t, old.ReadBytes(int(wantSize)), got)
		}
	}
}

// A net-message handler gets the messages that are dispatched after its registration,
// also those the parser has read (and not decoded) already, e.g. of the same packet.
func TestOnNetMessage_RegisteredWhileParsing(t *testing.T) {
	t.Parallel()

	entities := &msg.CSVCMsg_PacketEntities{MaxEntries: proto32(7), LegacyIsDelta: new(bool), EntityData: []byte{1, 2, 3}}

	p := NewParser(bytes.NewReader(handmadeDemo(
		fileHeaderFrame(t),
		packetFrame(t, 1, nested(t, int32(msg.SVC_Messages_svc_SetPause), &msg.CSVCMsg_SetPause{Paused: new(bool)})),
		packetFrame(t, 2, netTick(t, 2), nested(t, int32(msg.SVC_Messages_svc_PacketEntities), entities)),
		stopFrame(),
	)))

	var (
		ticks      []uint32
		packets    int
		received   []*msg.CSVCMsg_PacketEntities
		unregister func()
	)

	unregister = p.OnNetMessage(func(*msg.CDemoFileHeader) {
		unregister()
		p.OnNetMessage(func(m *msg.CDemoPacket) {
			packets++

			assert.NotEmpty(t, m.GetData())
		})
		p.OnNetMessage(func(m *msg.CNETMsg_Tick) { ticks = append(ticks, m.GetTick()) })
		p.OnNetMessage(func(m *msg.CSVCMsg_PacketEntities) { received = append(received, m) })
	})

	require.NoError(t, p.ParseToEnd(t.Context()))

	assert.Equal(t, 2, packets)
	assert.Equal(t, []uint32{2}, ticks)
	require.Len(t, received, 1)
	assert.True(t, proto.Equal(entities, received[0]), "handlers get the complete message")
}

func TestConsumeField(t *testing.T) {
	t.Parallel()

	r := rand.New(rand.NewPCG(1, 2))

	for range 200000 {
		b := make([]byte, r.IntN(12))
		for i := range b {
			b[i] = byte(r.Uint32() >> r.IntN(8))
		}

		num, typ, n := consumeTag(b)
		wantNum, wantTyp, wantN := protowire.ConsumeTag(b)
		require.Equal(t, []any{wantNum, wantTyp, wantN}, []any{num, typ, n}, "%x", b)

		if n > 0 {
			require.Equal(t, protowire.ConsumeFieldValue(num, typ, b[n:]), consumeFieldValue(num, typ, b[n:]), "%x", b)
		}
	}
}

// consumeFieldValue() ends values where protowire does, also those its fast paths take (varints of up to 8 bytes,
// lengths of 2 bytes) and those it cuts short, with and without bytes after them.
func TestConsumeFieldValue_Boundaries(t *testing.T) {
	t.Parallel()

	values := map[protowire.Type][][]byte{}

	for _, v := range []uint64{0, 1, 127, 128, 300, 16383, 16384, 1<<49 - 1, 1 << 49, 1<<56 - 1, 1 << 56, 1<<64 - 1} {
		values[protowire.VarintType] = append(values[protowire.VarintType], protowire.AppendVarint(nil, v))
		values[protowire.Fixed32Type] = append(values[protowire.Fixed32Type], protowire.AppendFixed32(nil, uint32(v)))
		values[protowire.Fixed64Type] = append(values[protowire.Fixed64Type], protowire.AppendFixed64(nil, v))
	}

	for _, n := range []int{0, 1, 127, 128, 129, 300, 16383, 16384} {
		values[protowire.BytesType] = append(values[protowire.BytesType], protowire.AppendBytes(nil, make([]byte, n)))
	}

	for typ, encoded := range values {
		for _, b := range encoded {
			for _, cut := range []int{0, 1, 2, 3, len(b) - 2, len(b) - 1, len(b)} {
				if cut < 0 || cut > len(b) {
					continue
				}

				for _, after := range [][]byte{nil, {0xff}, bytes.Repeat([]byte{0xff}, 8), make([]byte, 8)} {
					in := slices.Concat(b[:cut], after)
					require.Equal(t, protowire.ConsumeFieldValue(1, typ, in), consumeFieldValue(1, typ, in), "type %d: %x", typ, in)
				}
			}
		}
	}
}

func TestNetMsgType_OnlyKeepsKnown(t *testing.T) {
	t.Parallel()

	p := NewParser(bytes.NewReader(nil))

	known := int32(msg.SVC_Messages_svc_PacketEntities)

	for range 2 {
		assert.Equal(t, packetEntitiesType, p.netMsgType(known).goType)
		assert.Nil(t, p.netMsgType(1_000_000))
	}

	assert.Len(t, p.netMsgTypes, 1)
	assert.Contains(t, p.netMsgTypes, known)
}
