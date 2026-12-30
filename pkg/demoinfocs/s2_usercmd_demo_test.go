package demoinfocs_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// The button updates and user-command warnings of real demos are the same whether only the buttons are read from
// the encoded messages (the default), from unmarshalled ones (with a net-message handler), or from fully
// reconstructed commands (UserCmdParsingFull).
func TestUserCmdButtons_SameAsFullReconstruction(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	for _, path := range []string{brokenDemPath, s2DMDemPath} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			demo, err := os.ReadFile(path)
			if path == brokenDemPath && os.IsNotExist(err) {
				t.Skipf("test data %q not available", path) // CI doesn't have it
			}

			require.NoError(t, err)

			buttonsOnly := userCmdButtonUpdates(t, demo, false)
			assert.NotEmpty(t, buttonsOnly)
			assert.Equal(t, userCmdButtonUpdates(t, demo, false, demoinfocs.WithUserCmdParsing(demoinfocs.UserCmdParsingFull)), buttonsOnly)
			assert.Equal(t, userCmdButtonUpdates(t, demo, true), buttonsOnly)
		})
	}
}

// userCmdButtonUpdates returns the PlayerButtonsStateUpdate events and user-command warnings of a parse of demo,
// with a CSVCMsg_UserCommands handler if handleNetMessages.
func userCmdButtonUpdates(t *testing.T, demo []byte, handleNetMessages bool, opts ...demoinfocs.Option) (updates []string) {
	t.Helper()

	p := demoinfocs.NewParser(bytes.NewReader(demo), opts...)

	if handleNetMessages {
		p.OnNetMessage(func(*msg.CSVCMsg_UserCommands) {})
	}

	p.On(func(e events.PlayerButtonsStateUpdate) {
		updates = append(updates, fmt.Sprintf("frame %d player %d buttons %d", p.CurrentFrame(), e.Player.EntityID(), e.ButtonsState))
	})
	p.On(func(e events.ParserWarn) {
		if e.Type == events.WarnTypeUserCommandDeltaDecodeFailed || e.Type == events.WarnTypeUserCommandBaselineMissing ||
			e.Type == events.WarnTypeUserCommandBaselineMismatch {
			updates = append(updates, fmt.Sprintf("frame %d %v: %s", p.CurrentFrame(), e.Type, e.Message))
		}
	})

	require.NoError(t, p.ParseToEnd(t.Context()))

	return updates
}
