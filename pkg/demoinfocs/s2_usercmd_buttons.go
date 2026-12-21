package demoinfocs

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// userCmdButtonRing keeps the same command-number validation as the full
// decoder, but stores only the one value needed by PlayerButtonsStateUpdate.
type userCmdButtonRing struct {
	entries [userCmdRingSize]userCmdButtonRingEntry
}

type userCmdButtonRingEntry struct {
	commandNumber int32
	buttons       uint64
	valid         bool
}

func (r *userCmdButtonRing) insert(commandNumber int32, buttons uint64) {
	r.entries[userCmdRingIndex(commandNumber)] = userCmdButtonRingEntry{
		commandNumber: commandNumber,
		buttons:       buttons,
		valid:         true,
	}
}

func (r *userCmdButtonRing) get(commandNumber int32) (uint64, bool) {
	entry := r.entries[userCmdRingIndex(commandNumber)]
	if !entry.valid || entry.commandNumber != commandNumber {
		return 0, false
	}

	return entry.buttons, true
}

type userCmdButtonPlayerState struct {
	ring                 userCmdButtonRing
	currentCommandNumber int32
	hasCurrentCommand    bool
	seeded               bool // decoding is based on a full packet's command, see handleFullPacketUserCommands()
}

// dropSeed is userCmdPlayerState.dropSeed() for the button decoder.
func (s *userCmdButtonPlayerState) dropSeed() {
	if s.seeded {
		s.hasCurrentCommand = false
		s.seeded = false
	}
}

// The buttonstate1 path is CSGOUserCmdPB.base.buttons_pb.buttonstate1.
var userCmdButtonsPath = [...]protowire.Number{1, 3, 1}

// mergeUserCmdButtons extracts only buttonstate1 from a full snapshot or delta.
// It skips all other fields without proto.Unmarshal or allocation. Wire type 7
// resets a target field to its protobuf default, including when the marker is on
// base or buttons_pb.
//
//nolint:gocognit,funlen
func mergeUserCmdButtons(data []byte, level int, buttons *uint64) error {
	if level >= len(userCmdButtonsPath) {
		return errors.New("invalid user command button path")
	}

	target := userCmdButtonsPath[level]

	for len(data) > 0 {
		num, typ, tagLen := protowire.ConsumeTag(data)
		if tagLen < 0 {
			return fmt.Errorf("failed to read user command button tag: %w", protowire.ParseError(tagLen))
		}

		if num == 0 {
			return errors.New("user command button field number must be non-zero")
		}

		if typ == wireTypeReset {
			if num == target {
				*buttons = 0
			}

			data = data[tagLen:]

			continue
		}

		if num != target {
			valueLen := protowire.ConsumeFieldValue(num, typ, data[tagLen:])
			if valueLen < 0 {
				return fmt.Errorf("failed to skip user command field: %w", protowire.ParseError(valueLen))
			}

			data = data[tagLen+valueLen:]

			continue
		}

		if level == len(userCmdButtonsPath)-1 {
			if typ != protowire.VarintType {
				return fmt.Errorf("buttonstate1 uses unexpected wire type %d", typ)
			}

			value, valueLen := protowire.ConsumeVarint(data[tagLen:])
			if valueLen < 0 {
				return fmt.Errorf("failed to read buttonstate1: %w", protowire.ParseError(valueLen))
			}

			*buttons = value
			data = data[tagLen+valueLen:]

			continue
		}

		if typ != protowire.BytesType {
			return fmt.Errorf("user command button message uses unexpected wire type %d", typ)
		}

		value, valueLen := protowire.ConsumeBytes(data[tagLen:])
		if valueLen < 0 {
			return fmt.Errorf("failed to read user command button message: %w", protowire.ParseError(valueLen))
		}

		if err := mergeUserCmdButtons(value, level+1, buttons); err != nil {
			return err
		}

		data = data[tagLen+valueLen:]
	}

	return nil
}

//nolint:gocognit,nestif,funlen
func (p *Parser) handleUserCommandButtons(m *msg.CSVCMsg_UserCommands) {
	if p.aborted() {
		return
	}

	p.hasUserCmdMessages = true

	for _, cmd := range m.Commands {
		if p.aborted() {
			return
		}

		if cmd == nil || cmd.CmdNumber == nil {
			continue
		}

		slot := cmd.GetPlayerSlot()
		if slot < 0 {
			continue
		}

		state := p.userCmdButtonStates[slot]
		if state == nil {
			state = &userCmdButtonPlayerState{}
			p.userCmdButtonStates[slot] = state
		}

		var buttons uint64
		if data := cmd.GetData(); len(data) > 0 {
			if err := mergeUserCmdButtons(data, 0, &buttons); err != nil {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: err.Error(),
					Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
				})

				state.dropSeed()

				continue
			}
		} else if len(cmd.GetDeltaData()) > 0 {
			if !state.hasCurrentCommand {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d has no baseline for player slot %d", cmd.GetCmdNumber(), slot),
					Type:    events.WarnTypeUserCommandBaselineMissing,
				})

				continue
			}

			requestedBaseline := state.currentCommandNumber
			if cmd.GetCmdNumber() < requestedBaseline {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d precedes its current baseline %d for player slot %d", cmd.GetCmdNumber(), requestedBaseline, slot),
					Type:    events.WarnTypeUserCommandBaselineMismatch,
				})

				state.dropSeed()

				continue
			}

			var found bool

			buttons, found = state.ring.get(requestedBaseline)
			if !found {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d has a baseline ring mismatch for player slot %d (requested %d)", cmd.GetCmdNumber(), slot, requestedBaseline),
					Type:    events.WarnTypeUserCommandBaselineMismatch,
				})

				state.dropSeed()

				continue
			}
		} else {
			continue
		}

		if deltaData := cmd.GetDeltaData(); len(deltaData) > 0 {
			if err := mergeUserCmdButtons(deltaData, 0, &buttons); err != nil {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: err.Error(),
					Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
				})

				state.dropSeed()

				continue
			}
		}

		commandNumber := cmd.GetCmdNumber()
		state.ring.insert(commandNumber, buttons)
		state.currentCommandNumber = commandNumber
		state.hasCurrentCommand = true
		state.seeded = state.seeded && len(cmd.GetData()) == 0

		// Player slots map to controller entities: slot N is entity N+1
		// (getOrCreatePlayerFromControllerEntity relies on the same convention).
		player := p.gameState.playersByEntityID[int(slot)+1]
		if player == nil {
			continue
		}

		if csPlayer(player).ButtonsPressedState != buttons {
			csPlayer(player).ButtonsPressedState = buttons
			p.eventDispatcher.Dispatch(events.PlayerButtonsStateUpdate{
				Player:       player,
				ButtonsState: cs.ButtonBitMask(buttons),
			})
		}
	}
}

// seedUserCmdButtons seeds the button decoder of cmd's player with cmd, see handleFullPacketUserCommands().
// A command that can't be decoded is skipped, the live stream reports its own decoding failures.
func (p *Parser) seedUserCmdButtons(cmd *msg.CMsgServerUserCmd) {
	slot := cmd.GetPlayerSlot()

	state := p.userCmdButtonStates[slot]
	if state != nil && state.hasCurrentCommand {
		return
	}

	var buttons uint64

	err := mergeUserCmdButtons(cmd.GetData(), 0, &buttons)
	if err != nil {
		return
	}

	if deltaData := cmd.GetDeltaData(); len(deltaData) > 0 {
		err = mergeUserCmdButtons(deltaData, 0, &buttons)
		if err != nil {
			return
		}
	}

	if state == nil {
		state = &userCmdButtonPlayerState{}
		p.userCmdButtonStates[slot] = state
	}

	state.ring.insert(cmd.GetCmdNumber(), buttons)
	state.currentCommandNumber = cmd.GetCmdNumber()
	state.hasCurrentCommand = true
	state.seeded = true
}
