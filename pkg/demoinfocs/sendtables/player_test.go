package sendtables_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// demoInfoProviderMock is a cs.demoInfoProvider that finds pawn for every handle and counts missing properties.
type demoInfoProviderMock struct {
	pawn    *st.Entity
	missing *int
}

func (p demoInfoProviderMock) FindEntityByHandle(st.Handle) *st.Entity           { return p.pawn }
func (p demoInfoProviderMock) FindEntityByID(int) *st.Entity                     { return nil }
func (p demoInfoProviderMock) EntitiesVersion() uint64                           { return 0 }
func (p demoInfoProviderMock) PropertyMissing(*st.Entity, string)                { *p.missing++ }
func (p demoInfoProviderMock) IngameTick() int                                   { return 0 }
func (p demoInfoProviderMock) TickRate() float64                                 { return 64 }
func (p demoInfoProviderMock) FindPlayerByControllerHandle(st.Handle) *cs.Player { return nil }
func (p demoInfoProviderMock) FindPlayerByPawnHandle(st.Handle) *cs.Player       { return nil }
func (p demoInfoProviderMock) FindWeaponByEntityID(int) *cs.Equipment            { return nil }
func (p demoInfoProviderMock) NetworkProtocol() int                              { return 0 }
func (p demoInfoProviderMock) RecordingPlayerSlot() int                          { return -1 }
func (p demoInfoProviderMock) EagerVelocityTracking() bool                       { return false }
func (p demoInfoProviderMock) SnapshotTick() int                                 { return -1 }
func (p demoInfoProviderMock) ProcessingSnapshot() bool                          { return false }
func (p demoInfoProviderMock) TrackFramePosition(func() bool, bool)              {}
func (p demoInfoProviderMock) TeamState(cs.Team) *cs.TeamState                   { return nil }

// The property a cs.Player getter keeps follows the pawn's active polymorphic type: it's missing (and reported on
// every read) while the type lacks it, and reads the current value once a type that has it is active (again).
func TestPlayer_KeptPropertyAcrossTypeSwitch(t *testing.T) {
	t.Parallel()

	missing := 0
	pawn := st.NewPolyPawn(t)
	pl := csbridge.NewPlayer(demoInfoProviderMock{pawn: pawn.Entity, missing: &missing}).(*cs.Player)
	csbridge.Player(pl).Entity = stfake.NewEntity(2, stfake.P("m_hPawn", uint64(1)), stfake.P("m_hPlayerPawn", uint64(1)))

	assertReads := func(step string, helmet, found bool) {
		t.Helper()

		for range 2 { // the second call reads through the kept property
			missing = 0

			assert.Equal(t, helmet, pl.HasHelmet(), step)
			assert.Equal(t, found, missing == 0, step)
		}
	}

	assertReads("no active type", false, false)

	pawn.Activate(true)
	assertReads("active, no value yet", false, true)

	pawn.SetHelmet(true)
	assertReads("value", true, true)

	pawn.Activate(false)
	assertReads("a type without the property, its field still set", false, false)

	pawn.Activate(true)
	assertReads("active again", true, true)

	pawn.Reenter(t)
	assertReads("re-entered the PVS without an active type", false, false)

	pawn.SetHelmet(true)
	assertReads("field set before the type is active", false, false)

	pawn.Activate(true)
	assertReads("active after the re-entry", true, true)
}
