package demoinfocs

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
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
