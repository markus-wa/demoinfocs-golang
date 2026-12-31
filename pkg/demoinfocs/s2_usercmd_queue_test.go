package demoinfocs

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// newUserCmdTestParser returns a parser in the default user-command mode with a player in userCmdTestSlot.
func newUserCmdTestParser(t testing.TB, frames ...[]byte) *Parser {
	t.Helper()

	demo := handmadeDemo(append(append([][]byte{fileHeaderFrame(t)}, frames...), stopFrame())...)
	p := NewParser(bytes.NewReader(demo))

	pl := csNewPlayer(p.demoInfoProvider)
	csPlayer(pl).EntityID = userCmdTestSlot + 1
	p.gameState.playersByEntityID[pl.EntityID()] = pl

	return p
}

func collectButtonUpdates(p *Parser) *[]uint64 {
	var buttons []uint64

	p.On(func(e events.PlayerButtonsStateUpdate) { buttons = append(buttons, uint64(e.ButtonsState)) })

	return &buttons
}

// A net-message handler gets the complete messages that are dispatched after its registration,
// also those the parser has read already, e.g. of the same packet.
func TestUserCmdButtons_NetMessageHandlerRegisteredWhileParsing(t *testing.T) {
	cmds := []*msg.CMsgServerUserCmd{
		fullUserCmd(t, 100, baseline()),
		deltaUserCmd(101, buttonsDelta(8)),
		deltaUserCmd(102, buttonsDelta(16)),
		deltaUserCmd(103, buttonsDelta(32)),
	}
	cmds[2].ClientTick = proto32(7)

	p := newUserCmdTestParser(t,
		packetFrame(t, 1, netTick(t, 1), userCmds(t, cmds[0]), userCmds(t, cmds[1]), userCmds(t, cmds[2])),
		packetFrame(t, 2, netTick(t, 2), userCmds(t, cmds[3])),
	)
	buttons := collectButtonUpdates(p)

	var received, receivedAsMessage []*msg.CMsgServerUserCmd

	p.On(func(e events.PlayerButtonsStateUpdate) {
		if e.ButtonsState != 8 {
			return
		}

		p.OnNetMessage(func(m *msg.CSVCMsg_UserCommands) { received = append(received, m.Commands...) })
		p.OnNetMessage(func(m proto.Message) {
			if m, ok := m.(*msg.CSVCMsg_UserCommands); ok {
				receivedAsMessage = append(receivedAsMessage, m.Commands...)
			}
		})
	})

	require.NoError(t, p.ParseToEnd(t.Context()))

	assert.Equal(t, []uint64{512, 8, 16, 32}, *buttons)

	for _, received := range [][]*msg.CMsgServerUserCmd{received, receivedAsMessage} {
		require.Len(t, received, 2, "registered while the first packet's second message was handled")
		assert.True(t, proto.Equal(cmds[2], received[0]))
		assert.True(t, proto.Equal(cmds[3], received[1]))
	}
}

// The commands that follow the one whose event handler panics aren't applied.
func TestUserCmdButtons_HandlerPanicsWithinPacket(t *testing.T) {
	p := newUserCmdTestParser(t,
		packetFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline())), userCmds(t, deltaUserCmd(101, buttonsDelta(8)))),
	)

	p.On(func(events.PlayerButtonsStateUpdate) { panic("test") })

	assert.Panics(t, func() { _ = p.ParseToEnd(t.Context()) })
	assert.EqualValues(t, 512, csPlayer(p.gameState.playersByEntityID[userCmdTestSlot+1]).ButtonsPressedState)
}

// Buttons are decoded the same from messages the game doesn't send: without or with several commands.
func TestUserCmdButtons_CommandsPerMessage(t *testing.T) {
	res := parseUserCmdDemo(t, UserCmdParsingButtonsOnly,
		packetFrame(t, 1, netTick(t, 1), userCmds(t), userCmds(t, fullUserCmd(t, 100, baseline()), deltaUserCmd(101, buttonsDelta(8)))),
		packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(102, clientTickDelta(102))), userCmds(t, deltaUserCmd(103, buttonsDelta(0)))),
	)

	assert.Empty(t, res.warns)
	assert.Equal(t, []uint64{512, 8, 0}, res.buttonUpdates)
}

// A malformed message fails the parse with the same error, whether the parser or only a net-message handler uses it.
func TestUserCmdButtons_MalformedMessage(t *testing.T) {
	for name, data := range map[string][]byte{
		"tag":                {0xff},
		"length":             {1<<3 | 2, 5, 1},
		"command":            bytesField(1, []byte{0xff}),
		"command's field":    bytesField(1, []byte{2 << 3}),
		"command's data":     bytesField(1, []byte{1<<3 | 2, 9}),
		"reserved wire type": bytesField(1, resetMarker(9)),
		"trailing bytes":     append(bytesField(1, varintField(2, 100)), 0xff),
	} {
		t.Run(name, func(t *testing.T) {
			parse := func(opts ...Option) *DecodeError {
				demo := handmadeDemo(fileHeaderFrame(t), packetFrame(t, 1, netTick(t, 1), nestedMessage{t: int32(msg.SVC_Messages_svc_UserCmds), data: data}), stopFrame())
				p := NewParser(bytes.NewReader(demo), opts...)

				var decodeErr *DecodeError

				require.ErrorAs(t, p.ParseToEnd(t.Context()), &decodeErr)

				return decodeErr
			}

			assert.EqualError(t, parse(), parse(WithUserCmdParsing(UserCmdParsingNetMessagesOnly)).Error())
		})
	}
}

// Every tick has a user command message per player, so queueing and applying their buttons doesn't allocate.
//
//nolint:paralleltest // AllocsPerRun
func TestUserCmdButtons_Allocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops items with the race detector")
	}

	p := newUserCmdTestParser(t)
	full := userCmds(t, fullUserCmd(t, 100, baseline())).data
	delta := userCmds(t, deltaUserCmd(101, clientTickDelta(101))).data

	b := new(frameBatch)

	assert.Zero(t, testing.AllocsPerRun(100, func() {
		if !p.queueUserCmdButtons(b, full) || !p.queueUserCmdButtons(b, delta) || len(b.msgs) != 1 {
			panic("consecutive messages aren't queued together")
		}

		p.handleQueuedUserCmds(b.msgs[0].msg.(*queuedUserCmds))
		b.reset()
	}))
}

// BenchmarkUserCmdButtons is a tick of 10 players in the default mode: a delta command each, which is queued and applied.
func BenchmarkUserCmdButtons(b *testing.B) {
	p := newUserCmdTestParser(b)
	batch := new(frameBatch)

	run := func(encoded [][]byte) {
		for _, buf := range encoded {
			if !p.queueUserCmdButtons(batch, buf) {
				b.Fatal("message isn't queued")
			}
		}

		p.handleQueuedUserCmds(batch.msgs[0].msg.(*queuedUserCmds))
		batch.reset()
	}

	fulls, deltas := make([][]byte, 0, 10), make([][]byte, 0, 10)

	for slot := range int32(10) {
		full, delta := fullUserCmd(b, 100, benchmarkCommand()), deltaUserCmd(101, benchmarkDelta())
		full.PlayerSlot, delta.PlayerSlot = proto32(slot), proto32(slot)
		fulls = append(fulls, userCmds(b, full).data)
		deltas = append(deltas, userCmds(b, delta).data)
	}

	run(fulls)
	b.ReportAllocs()

	for b.Loop() {
		run(deltas)
	}
}

// readUserCmdButtons accepts the messages proto.Unmarshal does that have a single command, with the same content.
func FuzzReadUserCmdButtons(f *testing.F) {
	full := fullUserCmd(f, 100, baseline())
	full.ClientTick, full.ServerTickExecuted = proto32(7), proto32(8)

	for _, cmds := range [][]*msg.CMsgServerUserCmd{
		{full},
		{deltaUserCmd(101, buttonsDelta(8))},
		{deltaUserCmd(101, []byte{0xff})},
		{full, full},
		{{}},
		{},
	} {
		f.Add(userCmds(f, cmds...).data)
	}

	f.Add(bytesField(1, append(varintField(2, 1<<63), varintField(99, 1)...)))   // unknown field
	f.Add(bytesField(1, append(bytesField(3, []byte{1}), varintField(1, 1)...))) // wrong wire types
	f.Add(bytesField(1, protowire.AppendTag(nil, protowire.MaxValidNumber+1, protowire.VarintType)))
	f.Add(bytesField(1, protowire.AppendTag(nil, 1, protowire.EndGroupType)))

	f.Fuzz(requireReadLikeUnmarshal)
}

func requireReadLikeUnmarshal(t *testing.T, data []byte) {
	t.Helper()

	var m msg.CSVCMsg_UserCommands

	err := proto.Unmarshal(data, &m)

	cmd, ok := readUserCmdButtons(data)
	if !ok {
		require.False(t, err == nil && len(m.Commands) == 1 && len(m.ProtoReflect().GetUnknown()) == 0, "rejected a valid message: %x", data)

		return
	}

	require.NoError(t, err, "%x", data)
	require.Len(t, m.Commands, 1, "%x", data)
	require.Equal(t, userCmdButtonsOf(UserCmdParsingButtonsOnly, m.Commands[0]), cmd, "%x", data)
}
