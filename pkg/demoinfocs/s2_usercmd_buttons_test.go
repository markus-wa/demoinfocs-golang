package demoinfocs

import (
	"bytes"
	"context"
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
	require.NoError(t, mergeUserCmdButtons(full, 0, &cmd))
	require.EqualValues(t, 512, cmd.buttons)
	require.True(t, cmd.set)

	cmd.set = false
	unchanged := bytesField(1, varintField(2, 101))
	require.NoError(t, mergeUserCmdButtons(unchanged, 0, &cmd))
	require.EqualValues(t, 512, cmd.buttons)
	require.False(t, cmd.set)

	reset := bytesField(1, bytesField(3, resetMarker(1)))
	require.NoError(t, mergeUserCmdButtons(reset, 0, &cmd))
	require.Zero(t, cmd.buttons)
	require.True(t, cmd.set)
}

func TestMergeUserCmdButtonsSkipsOtherWireTypes(t *testing.T) {
	data := append(varintField(2, 123), bytesField(4, []byte{1, 2, 3})...)
	var cmd userCmdButtons
	require.NoError(t, mergeUserCmdButtons(data, 0, &cmd))
	require.Zero(t, cmd.buttons)
}

func TestMergeUserCmdButtonsRejectsWrongTargetWireType(t *testing.T) {
	data := bytesField(1, bytesField(3, bytesField(1, []byte{1})))
	var cmd userCmdButtons
	require.Error(t, mergeUserCmdButtons(data, 0, &cmd))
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
				t.Cleanup(func() { assert.NoError(t, p.Close()) })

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
