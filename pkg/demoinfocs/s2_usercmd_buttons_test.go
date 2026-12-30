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

	f.Add(append(bytesField(1, []byte{3<<3 | byte(protowire.BytesType), 3}), varintField(1, 512)...)) // a message longer than the one it's in

	f.Fuzz(requireMergeLikeRecursive)
}

// Values at the edges of what mergeUserCmdButtons and readUserCmdButtons read inline: varints around 8 bytes,
// over-long varints, tags and lengths, lengths around 1 byte and other wire types, all of them also cut short.
func TestUserCmdButtons_InlineEdges(t *testing.T) {
	overlong := func(n int) []byte { return append(bytes.Repeat([]byte{0x80}, n-1), 0) }

	var values [][]byte // fields 2 and 100, which aren't on the path
	for _, num := range []protowire.Number{2, 100} {
		for n := 1; n <= 11; n++ {
			values = append(values,
				append(protowire.AppendTag(nil, num, protowire.VarintType), overlong(n)...),
				append(protowire.AppendTag(nil, num, protowire.BytesType), overlong(n)...))
		}

		for _, v := range []uint64{1<<49 - 1, 1 << 49, 1<<56 - 1, 1 << 56, 1 << 63} {
			values = append(values, varintField(num, v))
		}

		for _, n := range []int{0, 1, 127, 128, 129} {
			values = append(values, bytesField(num, bytes.Repeat([]byte{0xff}, n)))
		}

		group := append(protowire.AppendTag(nil, num, protowire.StartGroupType), varintField(1, 7)...)
		values = append(values,
			protowire.AppendFixed32(protowire.AppendTag(nil, num, protowire.Fixed32Type), 1<<31),
			protowire.AppendFixed64(protowire.AppendTag(nil, num, protowire.Fixed64Type), 1<<63),
			protowire.AppendTag(group, num, protowire.EndGroupType),
			protowire.AppendTag(group, num+1, protowire.EndGroupType),
			protowire.AppendTag(nil, num, protowire.EndGroupType),
			protowire.AppendTag(nil, num, 6),
			resetMarker(num))
	}

	values = append(values,
		[]byte{0, 0}, []byte{0x80, 0, 0}, []byte{0x88, 0, 7}, // field 0 and an over-long tag of field 1
		varintField(protowire.MaxValidNumber+1, 1),
	)

	buttons := varintField(1, 512)
	for _, value := range values {
		for cut := 1; cut <= len(value); cut++ {
			msgs := [][]byte{value[:cut], append(value[:cut:cut], buttons...), append(buttons[:len(buttons):len(buttons)], value[:cut]...)}

			for _, m := range msgs {
				for _, data := range [][]byte{
					m,
					bytesField(1, m),
					bytesField(1, bytesField(3, m)),
					// what follows the message on the path must not be read as a part of it
					append(bytesField(1, append(bytesField(3, m), varintField(2, 1)...)), bytesField(1, bytesField(3, varintField(1, 8)))...),
				} {
					requireMergeLikeRecursive(t, data)
					requireReadLikeUnmarshal(t, bytesField(1, data))
					requireReadLikeUnmarshal(t, bytesField(1, append(varintField(2, 100), bytesField(6, data)...)))
				}
			}
		}
	}
}

func requireMergeLikeRecursive(t *testing.T, data []byte) {
	t.Helper()

	var got, want userCmdButtons

	gotErr, wantErr := mergeUserCmdButtons(data, &got), mergeUserCmdButtonsRecursive(data, 0, &want)

	require.Equal(t, want, got, "%x", data)
	require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr), "%x", data)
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
