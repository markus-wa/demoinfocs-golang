package demoinfocs

import (
	"io"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// ApplyPacketEntities feeds m to the parser's own PacketEntities handler, as if it came from the demo.
func ApplyPacketEntities(p *Parser, m *msg.CSVCMsg_PacketEntities) {
	p.resetDecoder() // m isn't queued, so it isn't decoded ahead
	p.handlePacketEntities(m)
}

// SectionOffsets returns the offsets of the sections ParseSections() would parse with n cores, but the first.
func SectionOffsets(r io.ReaderAt, n int) (offsets []int64) {
	for _, s := range splitDemo(r, newConfig(nil), n/2)[1:] {
		offsets = append(offsets, s.offset)
	}

	return offsets
}
