package demoinfocs

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

func TestMergeUserCmdButtonsFullAndDelta(t *testing.T) {
	full := bytesField(1, bytesField(3, varintField(1, 512)))
	var cmd userCmdButtons
	require.NoError(t, mergeUserCmdButtons(full, &cmd))
	require.EqualValues(t, 512, cmd.buttons)
	require.True(t, cmd.set)

	cmd.set = false
	unchanged := bytesField(1, varintField(2, 101))
	require.NoError(t, mergeUserCmdButtons(unchanged, &cmd))
	require.EqualValues(t, 512, cmd.buttons)
	require.False(t, cmd.set)

	reset := bytesField(1, bytesField(3, resetMarker(1)))
	require.NoError(t, mergeUserCmdButtons(reset, &cmd))
	require.Zero(t, cmd.buttons)
	require.True(t, cmd.set)
}

func TestMergeUserCmdButtonsSkipsOtherWireTypes(t *testing.T) {
	data := append(varintField(2, 123), bytesField(4, []byte{1, 2, 3})...)
	var cmd userCmdButtons
	require.NoError(t, mergeUserCmdButtons(data, &cmd))
	require.Zero(t, cmd.buttons)
}

func TestMergeUserCmdButtonsRejectsWrongTargetWireType(t *testing.T) {
	data := bytesField(1, bytesField(3, bytesField(1, []byte{1})))
	var cmd userCmdButtons
	require.Error(t, mergeUserCmdButtons(data, &cmd))
}

// mergeUserCmdButtons gives the same buttons and errors as the plain recursive scan it replaced (#896).
func FuzzMergeUserCmdButtons(f *testing.F) {
	f.Add(bytesField(1, bytesField(3, varintField(1, 512))))
	f.Add(append(bytesField(1, append(varintField(2, 1<<40), bytesField(18, []byte{1, 2})...)), varintField(17, 3)...))
	f.Add(bytesField(1, bytesField(3, resetMarker(1))))
	f.Add(bytesField(1, bytesField(3, bytesField(1, []byte{1}))))
	f.Add(append(bytesField(1, varintField(2, 1)), 0x80))
	f.Add(bytesField(1, bytesField(3, append(varintField(5000, 1), varintField(1, 7)...)))) // a 3-byte tag
	f.Add(bytesField(1, []byte{2 << 3, 0x80}))                                              // a field cut short
	f.Add(bytesField(1, bytesField(3, []byte{1 << 3, 0x80})))                               // buttonstate1 cut short
	f.Add(bytesField(1, varintField(3, 1)))                                                 // a message as a varint
	f.Add([]byte{1<<3 | byte(protowire.BytesType), 5, 1})                                   // a message cut short
	f.Add(protowire.AppendFixed32(protowire.AppendTag(nil, 2, protowire.Fixed32Type), 1))   // a field not skipped inline

	f.Fuzz(func(t *testing.T, data []byte) {
		var got, want userCmdButtons

		gotErr, wantErr := mergeUserCmdButtons(data, &got), mergeUserCmdButtonsRecursive(data, 0, &want)

		require.Equal(t, want, got)
		require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr))
	})
}

func mergeUserCmdButtonsRecursive(data []byte, level int, cmd *userCmdButtons) error {
	target := userCmdButtonsPath[level]

	for len(data) > 0 {
		num, typ, tagLen := protowire.ConsumeTag(data)
		if tagLen < 0 {
			return fmt.Errorf("failed to read user command button tag: %w", protowire.ParseError(tagLen))
		}

		switch {
		case typ == wireTypeReset:
			if num == target {
				cmd.buttons, cmd.set = 0, true
			}

			data = data[tagLen:]

			continue
		case num != target:
			valueLen := protowire.ConsumeFieldValue(num, typ, data[tagLen:])
			if valueLen < 0 {
				return fmt.Errorf("failed to skip user command field: %w", protowire.ParseError(valueLen))
			}

			data = data[tagLen+valueLen:]

			continue
		case level == len(userCmdButtonsPath)-1:
			if typ != protowire.VarintType {
				return fmt.Errorf("buttonstate1 uses unexpected wire type %d", typ)
			}

			value, valueLen := protowire.ConsumeVarint(data[tagLen:])
			if valueLen < 0 {
				return fmt.Errorf("failed to read buttonstate1: %w", protowire.ParseError(valueLen))
			}

			cmd.buttons, cmd.set = value, true
			data = data[tagLen+valueLen:]

			continue
		case typ != protowire.BytesType:
			return fmt.Errorf("user command button message uses unexpected wire type %d", typ)
		}

		value, valueLen := protowire.ConsumeBytes(data[tagLen:])
		if valueLen < 0 {
			return fmt.Errorf("failed to read user command button message: %w", protowire.ParseError(valueLen))
		}

		if err := mergeUserCmdButtonsRecursive(value, level+1, cmd); err != nil {
			return err
		}

		data = data[tagLen+valueLen:]
	}

	return nil
}

func TestUserCmdParsingModeDefaultsToButtonsOnly(t *testing.T) {
	var cfg config
	require.Equal(t, UserCmdParsingButtonsOnly, cfg.UserCmdParsing)
	require.Equal(t, UserCmdParsingButtonsOnly, newConfig(nil).UserCmdParsing)
	require.Equal(t, protowire.Type(7), wireTypeReset)
}

// Cancelling the context from a PlayerButtonsStateUpdate handler must stop the
// remaining button events of the packet, see #868.
func TestUserCmdButtons_CancelStopsRemainingEvents(t *testing.T) {
	cmd := func(n int32, buttons uint64) *msg.CMsgServerUserCmd {
		c := baseline()
		c.Base.ButtonsPb.Buttonstate1 = proto64(buttons)

		return fullUserCmd(t, n, c)
	}

	cases := map[string][][]byte{
		"one message": {
			packetFrame(t, 1, netTick(t, 1), userCmds(t, cmd(100, 1), cmd(101, 2))),
		},
		"two messages": {
			packetFrame(t, 1, netTick(t, 1), userCmds(t, cmd(100, 1)), userCmds(t, cmd(101, 2))),
		},
	}

	for name, mode := range userCmdDecodingModes {
		for caseName, frames := range cases {
			t.Run(name+"/"+caseName, func(t *testing.T) {
				demo := handmadeDemo(append(append([][]byte{fileHeaderFrame(t)}, frames...), stopFrame())...)
				p := NewParser(bytes.NewReader(demo), WithUserCmdParsing(mode))

				pl := csNewPlayer(p.demoInfoProvider)
				csPlayer(pl).EntityID = userCmdTestSlot + 1
				p.gameState.playersByEntityID[pl.EntityID()] = pl

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				var updates int

				p.On(func(events.PlayerButtonsStateUpdate) {
					updates++
					cancel()
				})

				err := p.ParseToEnd(ctx)
				require.ErrorIs(t, err, context.Canceled)
				assert.Equal(t, 1, updates)

				if caseName == "two messages" { // the rest of one message is still decoded after a cancel
					assert.EqualValues(t, 1, csPlayer(pl).ButtonsPressedState, "the second message must not be decoded")
				}
			})
		}
	}
}
