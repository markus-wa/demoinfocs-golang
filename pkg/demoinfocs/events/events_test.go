package events

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestPlayerFlashed_FlashDuration(t *testing.T) {
	assert.Equal(t, time.Duration(0), PlayerFlashed{Player: csbridge.NewPlayer(demoInfoProviderMock{}).(*cs.Player)}.FlashDuration())

	const pawnHandle = 1

	p := csbridge.NewPlayer(demoInfoProviderMock{pawn: stfake.NewPawn(pawnHandle, stfake.P("m_flFlashDuration", float32(2.3)))}).(*cs.Player)
	csbridge.Player(p).Entity = stfake.NewEntity(2, stfake.P("m_hPawn", uint64(pawnHandle)), stfake.P("m_hPlayerPawn", uint64(pawnHandle)))

	assert.Equal(t, 2299999952*time.Nanosecond, PlayerFlashed{Player: p}.FlashDuration())
}

func TestPlayerFlashed_FlashDuration_NilPlayer(t *testing.T) {
	assert.Equal(t, time.Duration(0), PlayerFlashed{}.FlashDuration())
}

func TestGrenadeEvent_Base(t *testing.T) {
	base := GrenadeEventBase{GrenadeEntityID: 1}
	flashEvent := FlashExplode{base}

	assert.Equal(t, base, flashEvent.Base())
}

func TestBombEvent_Base(t *testing.T) {
	base := BombEventBase{Player: csbridge.NewPlayer(demoInfoProviderMock{}).(*cs.Player)}
	events := []BombEvent{
		BombPlantBegin{BombEventBase: base},
		BombPlantAborted{base},
		BombPlanted{BombEventBase: base},
		BombDefused{BombEventBase: base},
		BombExplode{BombEventBase: base},
		BombDefuseStart{BombEventBase: base},
		BombDefuseAborted{base},
		BombDropped{BombEventBase: base},
		BombPickup{base},
	}

	for _, e := range events {
		assert.Equal(t, base, e.Base(), "%T", e)
	}
}

func TestRankUpdate_SteamID64(t *testing.T) {
	event := RankUpdate{SteamID32: 52686539}

	assert.Equal(t, uint64(76561198012952267), event.SteamID64())
}

func TestKill_IsWallBang(t *testing.T) {
	event := Kill{PenetratedObjects: 1}

	assert.True(t, event.IsWallBang())
}

type demoInfoProviderMock struct {
	pawn *st.Entity
}

func (p demoInfoProviderMock) EntitiesVersion() uint64 {
	return 0
}

func (p demoInfoProviderMock) FindEntityByHandle(st.Handle) *st.Entity {
	return p.pawn
}

func (p demoInfoProviderMock) FindEntityByID(id int) *st.Entity {
	panic("implement me")
}

func (p demoInfoProviderMock) IngameTick() int {
	return 0
}

func (p demoInfoProviderMock) TickRate() float64 {
	return 128
}

func (p demoInfoProviderMock) FindPlayerByControllerHandle(st.Handle) *cs.Player {
	return nil
}

func (p demoInfoProviderMock) FindPlayerByPawnHandle(st.Handle) *cs.Player {
	return nil
}

func (p demoInfoProviderMock) FindWeaponByEntityID(int) *cs.Equipment {
	return nil
}

func (p demoInfoProviderMock) NetworkProtocol() int {
	return 0
}

func (p demoInfoProviderMock) EagerVelocityTracking() bool {
	return false
}

func (p demoInfoProviderMock) SnapshotTick() int {
	return -1
}

func (p demoInfoProviderMock) ProcessingSnapshot() bool {
	return false
}

func (p demoInfoProviderMock) RecordingPlayerSlot() int {
	return -1
}

func (p demoInfoProviderMock) TrackFramePosition(func() bool, bool) {}

func (p demoInfoProviderMock) TeamState(cs.Team) *cs.TeamState {
	return nil
}

func (p demoInfoProviderMock) PropertyMissing(*st.Entity, string) {}
