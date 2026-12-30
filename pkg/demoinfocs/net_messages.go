package demoinfocs

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/markus-wa/go-unassert"
	"github.com/markus-wa/ice-cipher-go/pkg/ice"
	"google.golang.org/protobuf/proto"

	bit "github.com/markus-wa/demoinfocs-golang/v6/internal/bitread"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func (p *Parser) onEntity(e *sendtables.Entity, op stbridge.EntityOp) error {
	if op&stbridge.EntityOpCreated > 0 {
		p.gameState.setEntity(e.ID(), e)
		p.gameState.entitiesVersion++
	} else if op&stbridge.EntityOpDeleted > 0 {
		p.gameState.deleteEntity(e.ID())
		p.gameState.entitiesVersion++
	}

	if op != stbridge.EntityOpUpdated {
		p.gameState.markInventoriesChanged() // of a player, pawn or weapon that comes, goes or (re-)enters the PVS
	}

	return nil
}

func (p *Parser) handleSetConVar(setConVar *msg.CNETMsg_SetConVar) {
	if p.aborted() {
		return
	}

	updated := make(map[string]string)
	for _, cvar := range setConVar.Convars.Cvars {
		updated[cvar.GetName()] = cvar.GetValue()
		p.gameState.rules.conVars[cvar.GetName()] = cvar.GetValue()
	}

	p.eventDispatcher.Dispatch(events.ConVarsUpdated{
		UpdatedConVars: updated,
	})
}

func (p *Parser) handleServerInfo(srvInfo *msg.CSVCMsg_ServerInfo) {
	if p.aborted() {
		return
	}

	_ = p.stParser.OnServerInfo(srvInfo)

	// srvInfo.MapCrc might be interesting as well
	p.tickInterval = srvInfo.GetTickInterval()

	p.eventDispatcher.Dispatch(events.TickRateInfoAvailable{
		TickRate: p.TickRate(),
		TickTime: p.TickTime(),
	})
}

func (p *Parser) handleMessageSayText(msg *msg.CUserMessageSayText) {
	if p.aborted() {
		return
	}

	p.eventDispatcher.Dispatch(events.SayText{
		PlayerIndex: int(msg.GetPlayerindex()),
		IsChat:      msg.GetChat(),
		IsChatAll:   false,
		Text:        msg.GetText(),
	})
}

func (p *Parser) handleMessageSayText2(msg *msg.CUserMessageSayText2) {
	if p.aborted() {
		return
	}

	p.eventDispatcher.Dispatch(events.SayText2{
		EntityIndex: int(msg.GetEntityindex()),
		IsChat:      msg.GetChat(),
		IsChatAll:   false,
		MsgName:     msg.GetMessagename(),
		Params:      []string{msg.GetParam1(), msg.GetParam2(), msg.GetParam3(), msg.GetParam4()},
	})

	switch msg.GetMessagename() {
	case "Cstrike_Chat_All", "Cstrike_Chat_AllSpec":
		fallthrough
	case "Cstrike_Chat_AllDead":
		sender := p.gameState.playersByEntityID[int(msg.GetEntityindex())]

		p.eventDispatcher.Dispatch(events.ChatMessage{
			Sender:    sender,
			Text:      msg.GetParam2(),
			IsChatAll: false,
		})

	case "#CSGO_Coach_Join_T": // Ignore these
	case "#CSGO_Coach_Join_CT":
	case "#CSGO_No_Longer_Coach":
	case "#Cstrike_Name_Change":
	case "Cstrike_Chat_T_Loc":
	case "Cstrike_Chat_CT_Loc":
	case "Cstrike_Chat_T_Dead":
	case "Cstrike_Chat_CT_Dead":

	default:
		errMsg := fmt.Sprintf("skipped sending ChatMessageEvent for SayText2 with unknown MsgName %q", msg.GetMessagename())

		p.eventDispatcher.Dispatch(events.ParserWarn{Type: events.WarnTypeUnknownSayText2MsgName, Message: errMsg})
		unassert.Error(errMsg)
	}
}

func (p *Parser) handleServerRankUpdate(msg *msg.CCSUsrMsg_ServerRankUpdate) {
	if p.aborted() {
		return
	}

	for _, v := range msg.RankUpdate {
		steamID32 := uint32(v.GetAccountId())

		player, ok := p.gameState.playersBySteamID32[steamID32]
		if !ok {
			errMsg := fmt.Sprintf("rank update for unknown player with SteamID32=%d", steamID32)

			p.eventDispatcher.Dispatch(events.ParserWarn{Type: events.WarnTypeRankUpdateUnknownPlayer, Message: errMsg})
			unassert.Error(errMsg)
		}

		p.eventDispatcher.Dispatch(events.RankUpdate{
			SteamID32:  steamID32,
			RankOld:    int(v.GetRankOld()),
			RankNew:    int(v.GetRankNew()),
			WinCount:   int(v.GetNumWins()),
			RankChange: v.GetRankChange(),
			Player:     player,
		})
	}
}

// encryptedNetMessageKeyType is the only key type the parser can decrypt,
// it corresponds to the public key found in `match730_*.dem.info` files.
const encryptedNetMessageKeyType = 2

// decryptNetMessage decrypts an encrypted net-message payload and returns a
// bit reader positioned at the start of the inner message, plus the number of
// payload bytes. ok is false if the message could not be decrypted, in which
// case a ParserWarn has been dispatched and the reader is nil.
// The caller is responsible for pooling the returned reader.
func (p *Parser) decryptNetMessage(keyType int32, encrypted []byte) (br *bit.BitReader, nBytesWritten int, ok bool) {
	if keyType != encryptedNetMessageKeyType {
		return nil, 0, false
	}

	if p.decryptionKey == nil {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Type:    events.WarnTypeMissingNetMessageDecryptionKey,
			Message: "received encrypted net-message but no decryption key is set",
		})

		return nil, 0, false
	}

	k := ice.NewKey(encryptedNetMessageKeyType, p.decryptionKey)
	b := k.DecryptAll(encrypted)

	const (
		byteLenPadding = 1
		byteLenWritten = 4
	)

	if len(b) <= byteLenPadding+byteLenWritten {
		p.warnCantReadEncryptedNetMessage("encrypted net-message is too short")

		return nil, 0, false
	}

	br = bit.NewSmallBitReader(bytes.NewReader(b))

	paddingBytes := br.ReadSingleByte()

	if int(paddingBytes) >= len(b)-byteLenPadding-byteLenWritten {
		p.warnCantReadEncryptedNetMessage("encrypted net-message has invalid number of padding bytes")

		poolBitReader(br)

		return nil, 0, false
	}

	br.Skip(int(paddingBytes) << 3)

	bBytesWritten := br.ReadBytes(byteLenWritten)
	nBytesWritten = int(binary.BigEndian.Uint32(bBytesWritten))

	if len(b) != byteLenPadding+byteLenWritten+int(paddingBytes)+nBytesWritten {
		p.warnCantReadEncryptedNetMessage("encrypted net-message has invalid length")

		poolBitReader(br)

		return nil, 0, false
	}

	return br, nBytesWritten, true
}

// handleEncryptedData decrypts encrypted net-messages (e.g. chat messages in Valve matchmaking demos)
// and dispatches the inner message as if it had been received in plain text.
// The inner message uses the same framing as CDemoPacket data:
// a UBitInt message type followed by a varint size and the protobuf bytes.
//
// Anything that doesn't decode (most likely a wrong WithNetMessageDecryptionKey() key)
// is reported as a ParserWarn and skipped - it never aborts parsing.
func (p *Parser) handleEncryptedData(m *msg.CSVCMsg_EncryptedData) {
	t, data, ok := p.decryptedNetMessage(m)
	if !ok {
		return
	}

	msgCreator := msgCreatorForType(t)
	if msgCreator == nil {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("unknown encrypted message type: %d", t),
			Type:    events.WarnTypeUnknownProtobufMessage,
		})

		return
	}

	inner := msgCreator()

	err := proto.Unmarshal(data, inner)
	if err != nil {
		p.warnCantReadEncryptedNetMessage(fmt.Sprintf("failed to unmarshal encrypted net-message of type %d: %v", t, err))

		return
	}

	p.msgDispatcher.Dispatch(inner)
}

// decryptedNetMessage returns the type and data of the net-message that m contains.
// ok is false if it can't be decrypted, in which case a ParserWarn has been dispatched.
func (p *Parser) decryptedNetMessage(m *msg.CSVCMsg_EncryptedData) (t int32, data []byte, ok bool) {
	br, nBytesWritten, ok := p.decryptNetMessage(m.GetKeyType(), m.GetEncrypted())
	if !ok {
		return 0, nil, false
	}

	defer poolBitReader(br)

	totalBits := len(m.GetEncrypted()) << 3

	t, size, ok := readEncryptedInnerHeader(br, totalBits)
	if !ok || size > nBytesWritten {
		p.warnCantReadEncryptedNetMessage("encrypted net-message has invalid inner message header")

		return 0, nil, false
	}

	return t, br.ReadBytes(size), true
}

// readEncryptedInnerHeader reads the message type and size of a decrypted net-message.
// ok is false if the header runs past the end of the payload or the size exceeds
// the remaining bits - both happen when the payload was decrypted with the wrong key.
func readEncryptedInnerHeader(br *bit.BitReader, totalBits int) (t int32, size int, ok bool) {
	defer func() {
		// The bit reader panics when reading past the end of its underlying reader.
		// Recovering everything is fine here: br only reads the in-memory payload and no user code is called.
		if recover() != nil {
			ok = false
		}
	}()

	t = int32(br.ReadUBitInt())
	size = int(br.ReadVarInt32())

	remainingBits := totalBits - br.ActualPosition()
	if size<<3 > remainingBits {
		return t, size, false
	}

	return t, size, true
}

func (p *Parser) warnCantReadEncryptedNetMessage(message string) {
	p.eventDispatcher.Dispatch(events.ParserWarn{
		Message: message,
		Type:    events.WarnTypeCantReadEncryptedNetMessage,
	})
}
