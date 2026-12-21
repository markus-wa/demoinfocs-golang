package demoinfocs

import "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"

// ApplyPacketEntities feeds m to the parser's own PacketEntities handler, as if it came from the demo.
func ApplyPacketEntities(p *Parser, m *msg.CSVCMsg_PacketEntities) {
	p.resetDecoder() // m isn't queued, so it isn't decoded ahead
	p.handlePacketEntities(m)
}
