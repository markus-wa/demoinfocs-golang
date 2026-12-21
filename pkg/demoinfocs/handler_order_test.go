package demoinfocs_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// TestPacketEntitiesHandlerSeesAppliedUpdate asserts that a PacketEntities handler sees the update applied
// whether it was registered before parsing or while parsing, i.e. that it doesn't depend on when it was registered.
func TestPacketEntitiesHandlerSeesAppliedUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	early := make(map[*msg.CSVCMsg_PacketEntities]int)

	p.OnNetMessage(func(m *msg.CSVCMsg_PacketEntities) {
		early[m] = len(p.GameState().Entities())
	})

	var late, mismatches int

	p.On(func(events.DataTablesParsed) {
		p.OnNetMessage(func(m *msg.CSVCMsg_PacketEntities) {
			late++

			if n, ok := early[m]; assert.True(t, ok) && n != len(p.GameState().Entities()) {
				mismatches++
			}
		})
	})

	require.NoError(t, p.ParseToEnd(context.Background()))

	assert.Positive(t, late)
	assert.Zero(t, mismatches, "of %d messages", late)
}
