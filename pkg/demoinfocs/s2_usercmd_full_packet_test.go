package demoinfocs

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

const userCmdTestSlot = 2

// userCmds returns a svc_UserCmds net-message with the given commands.
func userCmds(t testing.TB, cmds ...*msg.CMsgServerUserCmd) nestedMessage {
	t.Helper()

	return nested(t, int32(msg.SVC_Messages_svc_UserCmds), &msg.CSVCMsg_UserCommands{Commands: cmds})
}

// fullUserCmd returns command number n of userCmdTestSlot as full payload.
func fullUserCmd(t testing.TB, n int32, cmd *msg.CSGOUserCmdPB) *msg.CMsgServerUserCmd {
	t.Helper()

	data, err := proto.Marshal(cmd)
	require.NoError(t, err)

	return &msg.CMsgServerUserCmd{CmdNumber: proto32(n), PlayerSlot: proto32(userCmdTestSlot), Data: data}
}

// deltaUserCmd returns command number n of userCmdTestSlot as delta with the given delta data.
func deltaUserCmd(n int32, deltaData []byte) *msg.CMsgServerUserCmd {
	return &msg.CMsgServerUserCmd{CmdNumber: proto32(n), PlayerSlot: proto32(userCmdTestSlot), DeltaData: deltaData}
}

// clientTickDelta returns delta data that sets the client tick.
func clientTickDelta(tick uint64) []byte {
	return bytesField(fieldCSGOUserCmdBase, varintField(fieldBaseUserCmdClientTick, tick))
}

// buttonsDelta returns delta data that sets buttonstate1.
func buttonsDelta(buttons uint64) []byte {
	return bytesField(fieldCSGOUserCmdBase, bytesField(fieldBaseUserCmdButtonsPb, varintField(fieldButtonsState1, buttons)))
}

type userCmdParseResult struct {
	commands      []events.UserCmd
	buttonUpdates []uint64
	warns         []events.ParserWarn
	netMessages   int
}

// parseUserCmdDemo parses a demo of the given frames with a player in userCmdTestSlot.
// It collects UserCmd and PlayerButtonsStateUpdate events, the warnings of both dispatchers,
// and counts the CSVCMsg_UserCommands dispatched to net-message handlers.
// Without such a handler, UserCmdParsingButtonsOnly doesn't unmarshal them: the buttons and warnings must be the same.
func parseUserCmdDemo(t *testing.T, mode UserCmdParsingMode, frames ...[]byte) userCmdParseResult {
	t.Helper()

	res := parseUserCmdDemoWith(t, mode, true, frames...)

	if mode == UserCmdParsingButtonsOnly {
		unhandled := parseUserCmdDemoWith(t, mode, false, frames...)
		assert.Equal(t, res.buttonUpdates, unhandled.buttonUpdates, "without a net-message handler")
		assert.Equal(t, res.warns, unhandled.warns, "without a net-message handler")
	}

	return res
}

func parseUserCmdDemoWith(t *testing.T, mode UserCmdParsingMode, handleNetMessages bool, frames ...[]byte) userCmdParseResult {
	t.Helper()

	demo := handmadeDemo(append(append([][]byte{fileHeaderFrame(t)}, frames...), stopFrame())...)
	p := NewParser(bytes.NewReader(demo), WithUserCmdParsing(mode))

	pl := csNewPlayer(p.demoInfoProvider)
	csPlayer(pl).EntityID = userCmdTestSlot + 1
	p.gameState.playersByEntityID[pl.EntityID()] = pl

	var res userCmdParseResult

	p.On(func(e events.UserCmd) { res.commands = append(res.commands, e) })
	p.On(func(e events.PlayerButtonsStateUpdate) {
		res.buttonUpdates = append(res.buttonUpdates, uint64(e.ButtonsState))
	})
	p.On(func(w events.ParserWarn) { res.warns = append(res.warns, w) })
	p.msgDispatcher.RegisterHandler(func(w events.ParserWarn) { res.warns = append(res.warns, w) })

	if handleNetMessages {
		p.OnNetMessage(func(*msg.CSVCMsg_UserCommands) { res.netMessages++ })
	}

	require.NoError(t, p.ParseToEnd(t.Context()))

	return res
}

var userCmdDecodingModes = map[string]UserCmdParsingMode{
	"full":         UserCmdParsingFull,
	"buttons only": UserCmdParsingButtonsOnly,
}

// A full packet's command lets the live deltas that follow it be decoded,
// it isn't dispatched itself.
func TestFullPacketUserCmd_SeedsEmptyDecoder(t *testing.T) {
	res := parseUserCmdDemo(t, UserCmdParsingFull,
		fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
		packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, clientTickDelta(101)), deltaUserCmd(102, clientTickDelta(102)))),
	)

	assert.Empty(t, res.warns)
	require.Len(t, res.commands, 2)

	for i, cmd := range res.commands {
		n := int32(101 + i)
		assert.Equal(t, n, cmd.CommandNumber)
		assert.Equal(t, n, cmd.Command.GetBase().GetClientTick())
		assert.InDelta(t, 250, cmd.Command.GetBase().GetForwardmove(), 0, "inherited from the full packet's command")
	}
}

// A full packet's command must not replace the live baseline, even if it's ahead of the live stream.
func TestFullPacketUserCmd_KeepsLiveBaseline(t *testing.T) {
	ahead := baseline()
	ahead.Base.ClientTick = proto32(104)
	ahead.Base.Forwardmove = protoFloat(-250)

	res := parseUserCmdDemo(t, UserCmdParsingFull,
		packetFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
		fullPacketFrame(t, 2, netTick(t, 2), userCmds(t, fullUserCmd(t, 104, ahead))),
		packetFrame(t, 3, netTick(t, 3), userCmds(t, deltaUserCmd(101, clientTickDelta(101)))),
	)

	assert.Empty(t, res.warns)
	require.Len(t, res.commands, 2)
	assert.EqualValues(t, 100, res.commands[0].CommandNumber)
	assert.EqualValues(t, 101, res.commands[1].CommandNumber)
	assert.InDelta(t, 250, res.commands[1].Command.GetBase().GetForwardmove(), 0, "decoded against the live command 100, not 104")
}

// UserCmdParsingFull and UserCmdParsingButtonsOnly dispatch the same button updates.
func TestFullPacketUserCmd_ButtonUpdates(t *testing.T) {
	pressed := baseline() // buttonstate1 512
	released := baseline()
	released.Base.ButtonsPb.Buttonstate1 = proto64(0)

	for name, mode := range userCmdDecodingModes {
		t.Run(name, func(t *testing.T) {
			t.Run("seeds empty decoder", func(t *testing.T) {
				res := parseUserCmdDemo(t, mode,
					fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, pressed))),
					packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, buttonsDelta(8)))),
				)

				assert.Empty(t, res.warns)
				assert.Equal(t, []uint64{8}, res.buttonUpdates, "only the live command is dispatched")
			})

			t.Run("keeps live baseline", func(t *testing.T) {
				res := parseUserCmdDemo(t, mode,
					packetFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, pressed))),
					fullPacketFrame(t, 2, netTick(t, 2), userCmds(t, fullUserCmd(t, 104, released))),
					packetFrame(t, 3, netTick(t, 3), userCmds(t, deltaUserCmd(101, clientTickDelta(101)))),
				)

				assert.Empty(t, res.warns)
				assert.Equal(t, []uint64{512}, res.buttonUpdates, "101 is decoded against the live command 100, not 104")
			})
		})
	}
}

// While decoding is based on a full packet's command, a live command that can't be decoded against it drops it:
// the deltas that follow aren't decoded against the seed. A live full command restores decoding.
func TestFullPacketUserCmd_DropsSeedWhenLiveCommandFails(t *testing.T) {
	for name, mode := range userCmdDecodingModes {
		t.Run(name, func(t *testing.T) {
			t.Run("decode failure", func(t *testing.T) {
				res := parseUserCmdDemo(t, mode,
					fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
					packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, []byte{0xff}))),
					packetFrame(t, 3, netTick(t, 3), userCmds(t, deltaUserCmd(102, buttonsDelta(8)))),
					packetFrame(t, 4, netTick(t, 4), userCmds(t, fullUserCmd(t, 103, baseline()), deltaUserCmd(104, buttonsDelta(16)))),
				)

				require.Len(t, res.warns, 2)
				assert.EqualValues(t, events.WarnTypeUserCommandDeltaDecodeFailed, res.warns[0].Type)
				assert.EqualValues(t, events.WarnTypeUserCommandBaselineMissing, res.warns[1].Type)
				assert.Equal(t, []uint64{512, 16}, res.buttonUpdates, "102 isn't decoded, 103 and 104 are")

				if mode == UserCmdParsingFull {
					require.Len(t, res.commands, 2)
					assert.EqualValues(t, 103, res.commands[0].CommandNumber)
					assert.EqualValues(t, 104, res.commands[1].CommandNumber)
				}
			})

			// The command numbers start over (e.g. a reconnect): the later deltas aren't relative to the seed.
			t.Run("baseline mismatch", func(t *testing.T) {
				res := parseUserCmdDemo(t, mode,
					fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
					packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, clientTickDelta(101)))),
					packetFrame(t, 3, netTick(t, 3), userCmds(t, deltaUserCmd(1, buttonsDelta(8)))),
					packetFrame(t, 4, netTick(t, 4), userCmds(t, deltaUserCmd(102, clientTickDelta(102)))),
				)

				require.Len(t, res.warns, 2)
				assert.EqualValues(t, events.WarnTypeUserCommandBaselineMismatch, res.warns[0].Type)
				assert.EqualValues(t, events.WarnTypeUserCommandBaselineMissing, res.warns[1].Type)
				assert.Equal(t, []uint64{512}, res.buttonUpdates, "only 101 is decoded")

				if mode == UserCmdParsingFull {
					require.Len(t, res.commands, 1)
					assert.EqualValues(t, 101, res.commands[0].CommandNumber)
				}
			})
		})
	}
}

// While decoding is based on a live command, a live command that can't be decoded is skipped:
// the deltas that follow are relative to the last decoded one, however far their command number is from it.
func TestUserCmd_KeepsLiveBaselineWhenLiveCommandFails(t *testing.T) {
	for name, mode := range userCmdDecodingModes {
		t.Run(name, func(t *testing.T) {
			res := parseUserCmdDemo(t, mode,
				packetFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
				packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, []byte{0xff}))),
				packetFrame(t, 3, netTick(t, 3), userCmds(t, deltaUserCmd(99, buttonsDelta(8)))),
				packetFrame(t, 4, netTick(t, 4), userCmds(t, deltaUserCmd(100, clientTickDelta(100)))),
				packetFrame(t, 5, netTick(t, 5), userCmds(t, deltaUserCmd(400, buttonsDelta(16)))),
			)

			require.Len(t, res.warns, 2)
			assert.EqualValues(t, events.WarnTypeUserCommandDeltaDecodeFailed, res.warns[0].Type)
			assert.EqualValues(t, events.WarnTypeUserCommandBaselineMismatch, res.warns[1].Type)
			assert.Equal(t, []uint64{512, 16}, res.buttonUpdates)

			if mode == UserCmdParsingFull {
				require.Len(t, res.commands, 3)
				assert.EqualValues(t, 400, res.commands[2].CommandNumber)
				assert.EqualValues(t, 100, res.commands[2].Command.GetBase().GetClientTick(), "inherited from the second command 100")
			}
		})
	}
}

// Without reconstruction no command is decoded, and a full packet's commands aren't dispatched.
// UserCmdParsingNetMessagesOnly still dispatches the live CSVCMsg_UserCommands to net-message handlers.
func TestUserCmd_NoReconstruction(t *testing.T) {
	for name, tc := range map[string]struct {
		mode            UserCmdParsingMode
		wantNetMessages int
	}{
		"disabled":          {UserCmdParsingDisabled, 0},
		"net-messages only": {UserCmdParsingNetMessagesOnly, 1},
	} {
		t.Run(name, func(t *testing.T) {
			res := parseUserCmdDemo(t, tc.mode,
				fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
				packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, buttonsDelta(8)))),
			)

			assert.Empty(t, res.warns)
			assert.Empty(t, res.commands)
			assert.Empty(t, res.buttonUpdates)
			assert.Equal(t, tc.wantNetMessages, res.netMessages)
		})
	}
}

// With user-command parsing disabled, live svc_UserCmds are skipped without decoding:
// net-message handlers don't receive them, and a corrupt one doesn't fail the parse.
func TestUserCmd_DisabledSkipsLiveMessages(t *testing.T) {
	corrupt := nestedMessage{t: int32(msg.SVC_Messages_svc_UserCmds), data: []byte{0xff}}
	demo := handmadeDemo(
		fileHeaderFrame(t),
		packetFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
		packetFrame(t, 2, netTick(t, 2), corrupt),
		stopFrame(),
	)

	p := NewParser(bytes.NewReader(demo), WithUserCmdParsing(UserCmdParsingDisabled))

	var userCmdMsgs, ticks int

	p.OnNetMessage(func(m proto.Message) {
		switch m.(type) {
		case *msg.CSVCMsg_UserCommands:
			userCmdMsgs++
		case *msg.CNETMsg_Tick:
			ticks++
		}
	})

	require.NoError(t, p.ParseToEnd(t.Context()))
	assert.Zero(t, userCmdMsgs)
	assert.Equal(t, 2, ticks, "the other net-messages of the packets are still dispatched")
}

// A full packet whose user commands can't be decoded doesn't seed the decoder, the rest of the full packet is still used.
func TestFullPacketUserCmd_Undecodable(t *testing.T) {
	corruptCmd := &msg.CMsgServerUserCmd{CmdNumber: proto32(100), PlayerSlot: proto32(userCmdTestSlot), Data: []byte{0xff}}

	cases := map[string]nestedMessage{
		"message": {t: int32(msg.SVC_Messages_svc_UserCmds), data: []byte{0xff}},
		"command": userCmds(t, corruptCmd),
	}

	for mname, mode := range userCmdDecodingModes {
		for cname, corrupt := range cases {
			t.Run(mname+"/"+cname, func(t *testing.T) {
				res := parseUserCmdDemo(t, mode,
					fullPacketFrame(t, 1, netTick(t, 1), corrupt),
					packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, buttonsDelta(8)))),
				)

				require.Len(t, res.warns, 1, "no WarnTypeBrokenFullPacket")
				assert.EqualValues(t, events.WarnTypeUserCommandBaselineMissing, res.warns[0].Type)
				assert.Empty(t, res.commands)
				assert.Empty(t, res.buttonUpdates)
			})
		}
	}
}

// A full packet's user commands only seed the decoder: OnNetMessage handlers for proto.Message
// get only pointers to types of package msg, and only the live CSVCMsg_UserCommands.
func TestFullPacketUserCmd_NotANetMessage(t *testing.T) {
	msgPkg := reflect.TypeFor[msg.CSVCMsg_UserCommands]().PkgPath()

	for name, tc := range map[string]struct {
		mode            UserCmdParsingMode
		wantUserCmdMsgs int
	}{
		"buttons only":      {UserCmdParsingButtonsOnly, 1},
		"full":              {UserCmdParsingFull, 1},
		"net-messages only": {UserCmdParsingNetMessagesOnly, 1},
		"disabled":          {UserCmdParsingDisabled, 0},
	} {
		t.Run(name, func(t *testing.T) {
			demo := handmadeDemo(
				fileHeaderFrame(t),
				fullPacketFrame(t, 1, netTick(t, 1), userCmds(t, fullUserCmd(t, 100, baseline()))),
				packetFrame(t, 2, netTick(t, 2), userCmds(t, deltaUserCmd(101, buttonsDelta(8)))),
				stopFrame(),
			)

			p := NewParser(bytes.NewReader(demo), WithUserCmdParsing(tc.mode))

			var types []reflect.Type

			p.OnNetMessage(func(m proto.Message) { types = append(types, reflect.TypeOf(m)) })

			require.NoError(t, p.ParseToEnd(t.Context()))

			var userCmdMsgs int

			for _, typ := range types {
				require.Equal(t, reflect.Pointer, typ.Kind(), typ.String())
				assert.Equal(t, msgPkg, typ.Elem().PkgPath(), typ.String())

				if typ == reflect.TypeFor[*msg.CSVCMsg_UserCommands]() {
					userCmdMsgs++
				}
			}

			assert.Equal(t, tc.wantUserCmdMsgs, userCmdMsgs)
		})
	}
}
