package demoinfocs

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"sync"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// userCmdButtons is what a user command tells about the buttons of the player in slot.
type userCmdButtons struct {
	commandNumber int32
	slot          int32  // negative if the command is to be ignored
	full          bool   // the command doesn't depend on an earlier one
	set           bool   // the command sets buttons, otherwise they're those of the command it depends on (0 if full)
	buttons       uint64 // buttonstate1
	err           error  // the command's payload can't be decoded
}

// newUserCmdButtons returns the command with the given payloads, without its buttons, see decode().
func newUserCmdButtons(commandNumber, slot int32, data, deltaData []byte) userCmdButtons {
	if slot < 0 || len(data) == 0 && len(deltaData) == 0 {
		return userCmdButtons{slot: -1}
	}

	return userCmdButtons{commandNumber: commandNumber, slot: slot, full: len(data) > 0}
}

// decode decodes the buttons of cmd from its payloads.
func (cmd *userCmdButtons) decode(data, deltaData []byte) {
	if cmd.slot < 0 {
		return
	}

	cmd.err = mergeUserCmdButtons(data, cmd)
	if cmd.err == nil {
		cmd.err = mergeUserCmdButtons(deltaData, cmd)
	}
}

// userCmdButtonsOf returns raw's buttons. They aren't decoded in UserCmdParsingFull, where setUserCmd() decodes all of raw.
func userCmdButtonsOf(mode UserCmdParsingMode, raw *msg.CMsgServerUserCmd) userCmdButtons {
	if raw == nil || raw.CmdNumber == nil {
		return userCmdButtons{slot: -1}
	}

	cmd := newUserCmdButtons(raw.GetCmdNumber(), raw.GetPlayerSlot(), raw.GetData(), raw.GetDeltaData())
	if mode != UserCmdParsingFull {
		cmd.decode(raw.GetData(), raw.GetDeltaData())
	}

	return cmd
}

// Field numbers of CSVCMsg_UserCommands and its CMsgServerUserCmd.
const (
	userCmdsFieldCommands = 1

	serverUserCmdFieldData       = 1
	serverUserCmdFieldCmdNumber  = 2
	serverUserCmdFieldPlayerSlot = 3
	serverUserCmdFieldDeltaData  = 6
)

// shortVarintLen returns the length of the varint at the start of b, which has at least 8 bytes.
// It's 9 for all varints of more than 8 bytes, valid or not.
func shortVarintLen(b []byte) int {
	// the first byte without the continuation bit ends the varint
	return bits.TrailingZeros64(^binary.LittleEndian.Uint64(b)&0x8080808080808080)>>3 + 1
}

// readUserCmdButtons is userCmdButtonsOf() for the command of the encoded CSVCMsg_UserCommands buf,
// without unmarshalling it. It's false if buf is malformed or isn't exactly one command, which is what the game sends.
//
//nolint:gocognit,funlen
func readUserCmdButtons(buf []byte) (userCmdButtons, bool) {
	num, typ, tagLen := protowire.ConsumeTag(buf)
	if tagLen < 0 || num != userCmdsFieldCommands || typ != protowire.BytesType {
		return userCmdButtons{}, false
	}

	cmd, cmdLen := protowire.ConsumeBytes(buf[tagLen:])
	if cmdLen < 0 || tagLen+cmdLen != len(buf) {
		return userCmdButtons{}, false
	}

	var (
		hasCommandNumber bool
		commandNumber    int32
		slot             = msg.Default_CMsgServerUserCmd_PlayerSlot
		data, deltaData  []byte
	)

	for len(cmd) > 0 {
		num, typ, tagLen := protowire.Number(cmd[0]>>3), protowire.Type(cmd[0]&7), 1
		if cmd[0] < 1<<3 || cmd[0] >= 1<<7 {
			num, typ, tagLen = protowire.ConsumeTag(cmd)
			if tagLen < 0 || num > protowire.MaxValidNumber {
				return userCmdButtons{}, false
			}
		}

		value := cmd[tagLen:]
		valueLen := 0

		switch {
		case typ == protowire.VarintType && len(value) >= 8:
			if n := shortVarintLen(value); n <= 8 {
				valueLen = n
			}
		case typ == protowire.BytesType && len(value) > 0 && int(value[0]) < min(len(value), 1<<7):
			valueLen = 1 + int(value[0])
		}

		if valueLen == 0 {
			valueLen = protowire.ConsumeFieldValue(num, typ, value)
			if valueLen < 0 {
				return userCmdButtons{}, false
			}
		}

		cmd = value[valueLen:]

		switch {
		case num == serverUserCmdFieldCmdNumber && typ == protowire.VarintType:
			v, _ := protowire.ConsumeVarint(value)
			commandNumber, hasCommandNumber = int32(v), true
		case num == serverUserCmdFieldPlayerSlot && typ == protowire.VarintType:
			v, _ := protowire.ConsumeVarint(value)
			slot = int32(v)
		case num == serverUserCmdFieldData && typ == protowire.BytesType:
			data, _ = protowire.ConsumeBytes(value)
		case num == serverUserCmdFieldDeltaData && typ == protowire.BytesType:
			deltaData, _ = protowire.ConsumeBytes(value)
		}
	}

	if !hasCommandNumber {
		slot = -1
	}

	decoded := newUserCmdButtons(commandNumber, slot, data, deltaData)
	decoded.decode(data, deltaData)

	return decoded, true
}

// queuedUserCmds are consecutive svc_UserCmds of a packet, of which the parser only needs the buttons.
// They're queued together because recent demos have one per player and tick, more than all other net-messages.
type queuedUserCmds struct {
	buttons []userCmdButtons // one per message
	encoded [][]byte         // the messages, for net-message handlers registered after they were read
}

// maxPooledUserCmds is the capacity up to which queuedUserCmds are reused.
const maxPooledUserCmds = 1024

var queuedUserCmdsPool = sync.Pool{New: func() any { return new(queuedUserCmds) }}

// queueUserCmdButtons adds the live svc_UserCmds buf, which is in the arena of b, to b without unmarshalling it.
// It's false if buf has to be unmarshalled, because more than its buttons are needed or it isn't what the game sends.
func (p *Parser) queueUserCmdButtons(b *frameBatch, buf []byte) bool {
	if p.config.UserCmdParsing != UserCmdParsingButtonsOnly || p.userCmdsHandled.Load() {
		return false
	}

	cmd, ok := readUserCmdButtons(buf)
	if !ok {
		return false
	}

	var queued *queuedUserCmds
	if n := len(b.msgs); n > 0 {
		queued, _ = b.msgs[n-1].msg.(*queuedUserCmds)
	}

	if queued == nil {
		queued = queuedUserCmdsPool.Get().(*queuedUserCmds)
		b.msgs = append(b.msgs, queuedMsg{msg: queued})
	}

	queued.buttons = append(queued.buttons, cmd)
	queued.encoded = append(queued.encoded, buf)

	return true
}

func (p *Parser) handleQueuedUserCmds(queued *queuedUserCmds) {
	for i, cmd := range queued.buttons {
		if p.aborted() {
			break
		}

		if p.userCmdsHandled.Load() {
			m := new(msg.CSVCMsg_UserCommands)

			err := proto.Unmarshal(queued.encoded[i], m)
			if err != nil {
				panic(fmt.Errorf("failed to unmarshal user commands: %w", err))
			}

			p.msgDispatcher.Dispatch(m) // also to handleUserCommands()

			continue
		}

		p.hasUserCmdMessages = true
		p.applyUserCmd(cmd, nil)
	}

	if cap(queued.buttons) <= maxPooledUserCmds {
		clear(queued.buttons) // errors
		clear(queued.encoded)
		queued.buttons, queued.encoded = queued.buttons[:0], queued.encoded[:0]
		queuedUserCmdsPool.Put(queued)
	}
}

// userCmdState is the state of the decoder of a player: the current command, which the next delta is relative to.
type userCmdState struct {
	commandNumber int32
	valid         bool   // there's a current command
	seeded        bool   // decoding is based on a full packet's command, see handleFullPacketUserCommands()
	buttons       uint64 // buttonstate1
	// command is only set in UserCmdParsingFull. It's never modified, a delta is applied to a copy of it:
	// it's also dispatched as events.UserCmd.Command, which users must not modify.
	command *msg.CSGOUserCmdPB
}

// dropSeed forgets the full packet's command a decoder is based on after a live command couldn't be decoded
// or didn't match its baseline (e.g. the command numbers started over): the live commands that follow aren't relative to it.
// A decoder based on a live full command keeps its baseline.
func (s *userCmdState) dropSeed() {
	if s.seeded {
		*s = userCmdState{}
	}
}

func (p *Parser) userCmdState(slot int32) *userCmdState {
	state := p.userCmdStates[slot]
	if state == nil {
		state = new(userCmdState)
		p.userCmdStates[slot] = state
	}

	return state
}

// setUserCmd makes cmd the current command of state, which is unchanged if cmd can't be decoded.
// raw is the encoded command, it's only used in UserCmdParsingFull.
func (p *Parser) setUserCmd(state *userCmdState, cmd userCmdButtons, raw *msg.CMsgServerUserCmd) error {
	if p.config.UserCmdParsing == UserCmdParsingFull {
		command, err := decodeUserCmd(state.command, raw)
		if err != nil {
			return err
		}

		state.command = command
		cmd.buttons, cmd.set = command.GetBase().GetButtonsPb().GetButtonstate1(), true
	}

	if cmd.err != nil {
		return cmd.err
	}

	if cmd.full || cmd.set {
		state.buttons = cmd.buttons
	}

	state.commandNumber = cmd.commandNumber
	state.valid = true

	return nil
}

// decodeUserCmd decodes all of raw. baseline is the command raw is relative to if it's a delta.
func decodeUserCmd(baseline *msg.CSGOUserCmdPB, raw *msg.CMsgServerUserCmd) (*msg.CSGOUserCmdPB, error) {
	var command *msg.CSGOUserCmdPB

	if data := raw.GetData(); len(data) > 0 {
		command = new(msg.CSGOUserCmdPB)

		err := proto.Unmarshal(data, command)
		if err != nil {
			return nil, err
		}
	} else {
		command = copyUserCmd(baseline)
	}

	return command, applyUserCmdDelta(command, raw.GetDeltaData())
}

// The buttonstate1 path is CSGOUserCmdPB.base.buttons_pb.buttonstate1.
var userCmdButtonsPath = [...]protowire.Number{1, 3, 1}

// mergeUserCmdButtons sets cmd's buttons to buttonstate1 of a full snapshot or delta, if it has one.
// It skips all other fields without proto.Unmarshal or allocation. Wire type 7
// resets a target field to its protobuf default, including when the marker is on
// base or buttons_pb.
// It reads the messages on the path in one loop and the usual tags and values inline,
// as there's a command per player and tick.
//
//nolint:gocognit,funlen
func mergeUserCmdButtons(data []byte, cmd *userCmdButtons) error {
	var (
		// ends has the end in data of the message being read at each level of userCmdButtonsPath.
		ends       = [len(userCmdButtonsPath)]int{len(data)}
		level, pos int
	)

	for {
		for pos == ends[level] {
			if level == 0 {
				return nil
			}

			level--
		}

		end := ends[level]
		tag, tagLen := uint64(data[pos]), 1

		if tag >= 1<<7 && end-pos >= 2 && data[pos+1] < 1<<7 && data[pos+1] > 0 {
			tag, tagLen = tag&(1<<7-1)|uint64(data[pos+1])<<7, 2
		} else if tag < 1<<3 || tag >= 1<<7 {
			num, typ, n := protowire.ConsumeTag(data[pos:end])
			if n < 0 {
				return fmt.Errorf("failed to read user command button tag: %w", protowire.ParseError(n))
			}

			tag, tagLen = protowire.EncodeTag(num, typ), n
		}

		num, typ := protowire.DecodeTag(tag)
		pos += tagLen

		switch target := userCmdButtonsPath[level]; {
		case typ == wireTypeReset:
			if num == target {
				cmd.buttons, cmd.set = 0, true
			}
		case num != target:
			if typ == protowire.VarintType && len(data)-pos >= 8 {
				// the 8 bytes can go beyond end, the varint can't
				if n := shortVarintLen(data[pos:]); n <= min(end-pos, 8) {
					pos += n

					continue
				}
			} else if typ == protowire.BytesType && pos < end && int(data[pos]) < min(end-pos, 1<<7) {
				pos += 1 + int(data[pos])

				continue
			}

			valueLen := protowire.ConsumeFieldValue(num, typ, data[pos:end])
			if valueLen < 0 {
				return fmt.Errorf("failed to skip user command field: %w", protowire.ParseError(valueLen))
			}

			pos += valueLen
		case level == len(userCmdButtonsPath)-1:
			if typ != protowire.VarintType {
				return fmt.Errorf("buttonstate1 uses unexpected wire type %d", typ)
			}

			value, valueLen := protowire.ConsumeVarint(data[pos:end])
			if valueLen < 0 {
				return fmt.Errorf("failed to read buttonstate1: %w", protowire.ParseError(valueLen))
			}

			cmd.buttons, cmd.set = value, true
			pos += valueLen
		default:
			if typ != protowire.BytesType {
				return fmt.Errorf("user command button message uses unexpected wire type %d", typ)
			}

			value, valueLen := protowire.ConsumeBytes(data[pos:end])
			if valueLen < 0 {
				return fmt.Errorf("failed to read user command button message: %w", protowire.ParseError(valueLen))
			}

			// its fields are read next, then the ones after it
			level++
			ends[level] = pos + valueLen
			pos = ends[level] - len(value)
		}
	}
}

// applyUserCmd makes the live command cmd the current one of its player and dispatches its events.
// raw is the encoded command, it's only used in UserCmdParsingFull.
func (p *Parser) applyUserCmd(cmd userCmdButtons, raw *msg.CMsgServerUserCmd) {
	if cmd.slot < 0 {
		return
	}

	state := p.userCmdState(cmd.slot)

	if !cmd.full && !state.valid {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("user command %d has no baseline for player slot %d", cmd.commandNumber, cmd.slot),
			Type:    events.WarnTypeUserCommandBaselineMissing,
		})

		return
	}

	if !cmd.full && cmd.commandNumber < state.commandNumber {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("user command %d precedes its current baseline %d for player slot %d", cmd.commandNumber, state.commandNumber, cmd.slot),
			Type:    events.WarnTypeUserCommandBaselineMismatch,
		})

		state.dropSeed()

		return
	}

	err := p.setUserCmd(state, cmd, raw)
	if err != nil {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: err.Error(),
			Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
		})

		state.dropSeed()

		return
	}

	state.seeded = state.seeded && !cmd.full

	p.dispatchUserCmd(cmd.slot, state, raw)
}

// dispatchUserCmd dispatches the events of the current command of the player in slot, which raw encodes.
func (p *Parser) dispatchUserCmd(slot int32, state *userCmdState, raw *msg.CMsgServerUserCmd) {
	// Player slots map to controller entities: slot N is entity N+1
	// (getOrCreatePlayerFromControllerEntity relies on the same convention).
	player := p.gameState.playersByEntityID[int(slot)+1]

	if p.config.UserCmdParsing == UserCmdParsingFull {
		p.eventDispatcher.Dispatch(events.UserCmd{
			Player:             player,
			PlayerSlot:         slot,
			CommandNumber:      state.commandNumber,
			ServerTickExecuted: raw.GetServerTickExecuted(),
			ClientTick:         raw.GetClientTick(),
			Command:            state.command,
		})
	}

	if player != nil && csPlayer(player).ButtonsPressedState != state.buttons {
		csPlayer(player).ButtonsPressedState = state.buttons
		p.eventDispatcher.Dispatch(events.PlayerButtonsStateUpdate{
			Player:       player,
			ButtonsState: cs.ButtonBitMask(state.buttons),
		})
	}
}
