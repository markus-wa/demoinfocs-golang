package demoinfocs

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"slices"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// ApplyPacketEntities feeds m to the parser's own PacketEntities handler, as if it came from the demo.
func ApplyPacketEntities(p *Parser, m *msg.CSVCMsg_PacketEntities) {
	p.resetDecoder() // m isn't queued, so it isn't decoded ahead
	p.handlePacketEntities(m)
}

// WithSections sets the most sections ParseSections() parses, instead of the default (it depends on the cores).
func WithSections(n int) Option {
	return func(c *config) { c.sections = n }
}

// SectionOffsets returns the offsets of the full packets that ParseSections() starts the sections at
// with WithSections(n), but the first.
func SectionOffsets(r io.ReaderAt, n int) (offsets []int64) {
	for _, fp := range indexDemo(r).boundaries(n) {
		offsets = append(offsets, fp.offset)
	}

	return offsets
}

// FrameOffsets returns the offsets of the demo's frames, and whether they're DEM_FullPacket frames.
func FrameOffsets(r io.ReaderAt) (offsets []int64, fullPacket []bool) {
	br := bufio.NewReader(io.NewSectionReader(r, 16, math.MaxInt64-16)) // after the header

	for offset := int64(16); ; {
		h, ok := readFrameHeader(br)
		if !ok || h.cmd == msg.EDemoCommands_DEM_Stop {
			return offsets, fullPacket
		}

		offsets = append(offsets, offset)
		fullPacket = append(fullPacket, h.cmd == msg.EDemoCommands_DEM_FullPacket)

		_, _ = br.Discard(int(h.size))
		offset += int64(h.headerSize) + int64(h.size)
	}
}

// CorruptEntityData returns demo with the entity data of the CSVCMsg_PacketEntities of the (full) packet frame at offset
// set to ones. The frame stays one that can be decoded, only its entities can't be.
func CorruptEntityData(demo []byte, offset int64) []byte {
	h, _ := readFrameHeader(bufio.NewReader(bytes.NewReader(demo[offset:])))
	start := offset + int64(h.headerSize)
	payload := bytes.Clone(demo[start : start+int64(h.size)])

	if h.compressed {
		payload, _ = snappy.Decode(nil, payload)
	}

	var m proto.Message

	if h.cmd == msg.EDemoCommands_DEM_FullPacket {
		fp := new(msg.CDemoFullPacket)
		_ = proto.Unmarshal(payload, fp)
		corruptEntityData(fp.GetPacket().GetData())
		m = fp
	} else {
		packet := new(msg.CDemoPacket)
		_ = proto.Unmarshal(payload, packet)
		corruptEntityData(packet.GetData())
		m = packet
	}

	payload, _ = proto.Marshal(m)

	cmd := h.cmd

	if h.compressed {
		payload = snappy.Encode(nil, payload)
		cmd |= msg.EDemoCommands_DEM_IsCompressed
	}

	frame := binary.AppendUvarint(nil, uint64(cmd))
	frame = binary.AppendUvarint(frame, uint64(uint32(h.tick)))
	frame = binary.AppendUvarint(frame, uint64(len(payload)))
	frame = append(frame, payload...)

	return slices.Concat(demo[:offset], frame, demo[start+int64(h.size):])
}

// corruptEntityData sets the bits of the entity data of the CSVCMsg_PacketEntities in the net-messages data to ones.
func corruptEntityData(data []byte) {
	for r := (netMsgReader{data: data}); r.more(); {
		t, size, _ := r.readHeader()
		body := r.pos
		buf := make([]byte, size)
		r.read(buf)

		if t != int32(msg.SVC_Messages_svc_PacketEntities) {
			continue
		}

		for b := buf; len(b) > 0; {
			num, typ, n := protowire.ConsumeTag(b)
			v := protowire.ConsumeFieldValue(num, typ, b[n:])

			if num == 7 && typ == protowire.BytesType { // entity_data
				_, prefix := protowire.ConsumeVarint(b[n:])
				first := uint64(len(buf)-len(b)+n+prefix) << 3

				for bit := first; bit < first+uint64(v-prefix)<<3; bit++ {
					data[(body+bit)>>3] |= 1 << ((body + bit) & 7)
				}
			}

			b = b[n+v:]
		}
	}
}
