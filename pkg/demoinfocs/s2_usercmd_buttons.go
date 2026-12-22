package demoinfocs

import (
	"encoding/binary"
	"fmt"
	"math/bits"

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
	failed        bool   // the command's payload can't be decoded, see decode()
	buttons       uint64 // buttonstate1
}

// decode sets cmd to the buttons of a command from its payloads, the error is why it failed.
func (cmd *userCmdButtons) decode(commandNumber, slot int32, data, deltaData []byte) error {
	if slot < 0 || len(data) == 0 && len(deltaData) == 0 {
		*cmd = userCmdButtons{slot: -1}

		return nil
	}

	*cmd = userCmdButtons{commandNumber: commandNumber, slot: slot, full: len(data) > 0}

	err := mergeUserCmdButtons(data, cmd)
	if err == nil {
		err = mergeUserCmdButtons(deltaData, cmd)
	}

	cmd.failed = err != nil

	return err
}

// userCmdButtonsOf decodes the buttons of cmd, the error is why it failed.
func userCmdButtonsOf(cmd *msg.CMsgServerUserCmd) (buttons userCmdButtons, err error) {
	if cmd == nil || cmd.CmdNumber == nil {
		return userCmdButtons{slot: -1}, nil
	}

	err = buttons.decode(cmd.GetCmdNumber(), cmd.GetPlayerSlot(), cmd.GetData(), cmd.GetDeltaData())

	return buttons, err
}

// Field numbers of CSVCMsg_UserCommands and its CMsgServerUserCmd.
const (
	userCmdsFieldCommands = 1

	serverUserCmdFieldData       = 1
	serverUserCmdFieldCmdNumber  = 2
	serverUserCmdFieldPlayerSlot = 3
	serverUserCmdFieldDeltaData  = 6
)

// readUserCmdButtons sets cmd like userCmdButtonsOf() for the command of the encoded CSVCMsg_UserCommands buf,
// without unmarshalling it, and returns its error. It's !ok if buf is malformed or isn't exactly one command,
// which is what the game sends.
// Like mergeUserCmdButtons() it's inline for the usual fields.
//
//nolint:gocognit,funlen
func readUserCmdButtons(buf []byte, cmd *userCmdButtons) (ok bool, err error) {
	num, typ, tagLen := consumeTag(buf)
	if tagLen < 0 || num != userCmdsFieldCommands || typ != protowire.BytesType {
		return false, nil
	}

	fields, cmdLen := protowire.ConsumeBytes(buf[tagLen:])
	if cmdLen < 0 || tagLen+cmdLen != len(buf) {
		return false, nil
	}

	var (
		hasCommandNumber bool
		commandNumber    int32
		slot             = msg.Default_CMsgServerUserCmd_PlayerSlot
		data, deltaData  []byte
	)

	for len(fields) > 0 {
		num, typ, tagLen := protowire.Number(fields[0]>>3), protowire.Type(fields[0]&7), 1
		if fields[0] < 1<<3 || fields[0] >= 1<<7 {
			if num, typ, tagLen = protowire.ConsumeTag(fields); tagLen < 0 || num > protowire.MaxValidNumber {
				return false, nil
			}
		}

		value := fields[tagLen:]

		var (
			valueLen int
			payload  []byte // of a bytes field
		)

		switch {
		case typ == protowire.BytesType && len(value) > 0 && int(value[0]) < min(len(value), 1<<7):
			valueLen = 1 + int(value[0])
			payload = value[1:valueLen]
		case typ == protowire.VarintType && len(value) >= 8:
			if x := ^binary.LittleEndian.Uint64(value) & 0x8080808080808080; x != 0 {
				valueLen = bits.TrailingZeros64(x)>>3 + 1

				break
			}

			fallthrough
		default:
			if valueLen = consumeFieldValue(num, typ, value); valueLen < 0 {
				return false, nil
			}

			if typ == protowire.BytesType {
				payload, _ = protowire.ConsumeBytes(value)
			}
		}

		fields = value[valueLen:]

		switch {
		case num == serverUserCmdFieldCmdNumber && typ == protowire.VarintType:
			v, _ := protowire.ConsumeVarint(value)
			commandNumber, hasCommandNumber = int32(v), true
		case num == serverUserCmdFieldPlayerSlot && typ == protowire.VarintType:
			v, _ := protowire.ConsumeVarint(value)
			slot = int32(v)
		case num == serverUserCmdFieldData && typ == protowire.BytesType:
			data = payload
		case num == serverUserCmdFieldDeltaData && typ == protowire.BytesType:
			deltaData = payload
		}
	}

	if !hasCommandNumber {
		slot = -1
	}

	return true, cmd.decode(commandNumber, slot, data, deltaData)
}

// queuedUserCmds are consecutive svc_UserCmds of a packet, of which the parser only needs the buttons.
// They're queued together because recent demos have one per player and tick, more than all other net-messages.
type queuedUserCmds struct {
	buttons []userCmdButtons // one per message
	encoded [][]byte         // the messages, for net-message handlers registered after they were read
	errs    []error          // why the failed buttons failed, in their order (most commands decode)
}

// maxPooledUserCmds is the capacity up to which queuedUserCmds are reused.
const maxPooledUserCmds = 1024

// queueUserCmdButtons adds the live svc_UserCmds buf, which is in the arena of b, to b without unmarshalling it.
// It's false if buf has to be unmarshalled, because more than its buttons are needed or it isn't what the game sends.
func (p *Parser) queueUserCmdButtons(b *frameBatch, buf []byte) bool {
	if p.config.UserCmdParsing != UserCmdParsingButtonsOnly || p.userCmdsHandled.Load() {
		return false
	}

	var queued *queuedUserCmds
	if n := len(b.msgs); n > 0 {
		queued, _ = b.msgs[n-1].msg.(*queuedUserCmds)
	}

	added := queued == nil
	if added {
		queued = b.allocUserCmds()
	}

	// read in place, as the buttons are most of what's queued
	queued.buttons = append(queued.buttons, userCmdButtons{})

	ok, err := readUserCmdButtons(buf, &queued.buttons[len(queued.buttons)-1])
	if !ok {
		queued.buttons = queued.buttons[:len(queued.buttons)-1]

		if added {
			b.numUserCmds--
		}

		return false
	}

	if added {
		b.msgs = append(b.msgs, queuedMsg{msg: queued})
	}

	queued.encoded = append(queued.encoded, buf)

	if err != nil {
		queued.errs = append(queued.errs, err)
	}

	return true
}

func (p *Parser) handleQueuedUserCmds(queued *queuedUserCmds) {
	errs := queued.errs

	for i := range queued.buttons {
		if p.aborted() {
			break
		}

		cmd := &queued.buttons[i]

		var err error
		if cmd.failed {
			err, errs = errs[0], errs[1:]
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

		// only written once: the parsing goroutine reads userCmdsHandled, which shares its cache line
		if !p.hasUserCmdMessages {
			p.hasUserCmdMessages = true
		}

		p.applyUserCmdButtons(cmd, err)
	}
}

// userCmdButtonPlayerState is the state of the button decoder of a player: the buttons of the current command.
type userCmdButtonPlayerState struct {
	buttons              uint64
	currentCommandNumber int32
	hasCurrentCommand    bool
	seeded               bool // decoding is based on a full packet's command, see handleFullPacketUserCommands()
}

// userCmdButtonStates are the button decoders by player slot, see Parser.userCmdButtonState().
type userCmdButtonStates struct {
	dense  []userCmdButtonPlayerState          // up to the highest slot so far, below maxDenseEntityID-1
	sparse map[int32]*userCmdButtonPlayerState // the others (negative ones too), only in corrupt demos
}

// userCmdButtonState returns the button decoder of the player in slot.
// It's in a slice that grows with the highest slot so far, so it's only valid until the next call.
func (p *Parser) userCmdButtonState(slot int32) *userCmdButtonPlayerState {
	states := &p.userCmdButtonStates

	if uint(slot) < uint(len(states.dense)) {
		return &states.dense[slot]
	}

	// player slot N is controller entity N+1, see applyUserCmdButtons()
	if uint(slot) < maxDenseEntityID-1 {
		states.dense = append(states.dense, make([]userCmdButtonPlayerState, int(slot)+1-len(states.dense))...)

		return &states.dense[slot]
	}

	state := states.sparse[slot]
	if state == nil {
		if states.sparse == nil {
			states.sparse = make(map[int32]*userCmdButtonPlayerState)
		}

		state = new(userCmdButtonPlayerState)
		states.sparse[slot] = state
	}

	return state
}

// dropSeed is userCmdPlayerState.dropSeed() for the button decoder.
func (s *userCmdButtonPlayerState) dropSeed() {
	if s.seeded {
		s.hasCurrentCommand = false
		s.seeded = false
	}
}

// setCommand makes cmd the current command.
func (s *userCmdButtonPlayerState) setCommand(cmd *userCmdButtons) {
	if cmd.full || cmd.set {
		s.buttons = cmd.buttons
	}

	s.currentCommandNumber = cmd.commandNumber
	s.hasCurrentCommand = true
}

// The buttonstate1 path is CSGOUserCmdPB.base.buttons_pb.buttonstate1.
var userCmdButtonsPath = [...]protowire.Number{1, 3, 1}

// mergeUserCmdButtons sets cmd's buttons to buttonstate1 of a full snapshot or delta, if it has one.
// It skips all other fields without proto.Unmarshal or allocation. Wire type 7
// resets a target field to its protobuf default, including when the marker is on
// base or buttons_pb.
// It reads the messages on the path in place, there's one command per player and tick (see queuedUserCmds).
//
//nolint:gocognit,funlen
func mergeUserCmdButtons(data []byte, cmd *userCmdButtons) error {
	var (
		// ends has the end in data of the message being read at each level of userCmdButtonsPath.
		ends       = [len(userCmdButtonsPath)]int{len(data)}
		level, pos int
	)

fields:
	for {
		for pos == ends[level] {
			if level == 0 {
				return nil
			}

			level--
		}

		end := ends[level]

		// inline for tags of 1 and 2 bytes, as for most fields below
		var (
			tag    = uint64(data[pos])
			tagLen = 1
		)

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
		target := userCmdButtonsPath[level]

		switch {
		case typ == wireTypeReset:
			if num == target {
				cmd.buttons, cmd.set = 0, true
			}
		case num != target:
			// inline for varints of up to 8 bytes and 1-byte lengths, the most fields
			switch {
			case typ == protowire.VarintType && end-pos >= 8:
				// the first byte without the continuation bit ends the varint
				if x := ^binary.LittleEndian.Uint64(data[pos:]) & 0x8080808080808080; x != 0 {
					pos += bits.TrailingZeros64(x)>>3 + 1

					continue
				}
			case typ == protowire.VarintType:
				for i := pos; i < end; i++ {
					if data[i] < 1<<7 {
						pos = i + 1

						continue fields
					}
				}
			case typ == protowire.BytesType && pos < end && int(data[pos]) < min(end-pos, 1<<7):
				pos += 1 + int(data[pos])

				continue
			}

			valueLen := consumeFieldValue(num, typ, data[pos:end])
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

func (p *Parser) handleUserCommandButtons(m *msg.CSVCMsg_UserCommands) {
	p.hasUserCmdMessages = true

	for _, cmd := range m.Commands {
		buttons, err := userCmdButtonsOf(cmd)
		p.applyUserCmdButtons(&buttons, err)
	}
}

// applyUserCmdButtons updates the buttons of the player cmd belongs to, err is why cmd failed.
func (p *Parser) applyUserCmdButtons(cmd *userCmdButtons, err error) {
	if cmd.slot < 0 {
		return
	}

	state := p.userCmdButtonState(cmd.slot)

	if !cmd.full && !state.hasCurrentCommand {
		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("user command %d has no baseline for player slot %d", cmd.commandNumber, cmd.slot),
			Type:    events.WarnTypeUserCommandBaselineMissing,
		})

		return
	}

	// state isn't used after a dispatch: it's in a slice a handler could grow, see userCmdButtonState()
	if !cmd.full && cmd.commandNumber < state.currentCommandNumber {
		baseline := state.currentCommandNumber
		state.dropSeed()

		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("user command %d precedes its current baseline %d for player slot %d", cmd.commandNumber, baseline, cmd.slot),
			Type:    events.WarnTypeUserCommandBaselineMismatch,
		})

		return
	}

	if cmd.failed {
		state.dropSeed()

		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: err.Error(),
			Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
		})

		return
	}

	state.setCommand(cmd)
	state.seeded = state.seeded && !cmd.full

	// Player slots map to controller entities: slot N is entity N+1
	// (getOrCreatePlayerFromControllerEntity relies on the same convention).
	player := p.gameState.playersByEntityID[int(cmd.slot)+1]
	if player == nil {
		return
	}

	if csPlayer(player).ButtonsPressedState != state.buttons {
		csPlayer(player).ButtonsPressedState = state.buttons
		p.eventDispatcher.Dispatch(events.PlayerButtonsStateUpdate{
			Player:       player,
			ButtonsState: cs.ButtonBitMask(state.buttons),
		})
	}
}

// seedUserCmdButtons seeds the button decoder of cmd's player with cmd, see handleFullPacketUserCommands().
// A command that can't be decoded is skipped, the live stream reports its own decoding failures.
func (p *Parser) seedUserCmdButtons(cmd *msg.CMsgServerUserCmd) {
	slot := cmd.GetPlayerSlot()

	state := p.userCmdButtonState(slot)
	if state.hasCurrentCommand {
		return
	}

	seed, err := userCmdButtonsOf(cmd)
	if err != nil {
		return
	}

	state.setCommand(&seed)
	state.seeded = true
}
