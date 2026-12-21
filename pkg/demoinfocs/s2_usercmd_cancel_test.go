package demoinfocs

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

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
			})
		}
	}
}
