package events

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestPlayerFlashed_FlashDuration(t *testing.T) {
	assert.Equal(t, time.Duration(0), PlayerFlashed{Player: commonbridge.NewPlayer(demoInfoProviderMock{}).(*common.Player)}.FlashDuration())

	const pawnHandle = 1

	p := commonbridge.NewPlayer(demoInfoProviderMock{pawn: stfake.NewPawn(pawnHandle, stfake.P("m_flFlashDuration", float32(2.3)))}).(*common.Player)
	commonbridge.Player(p).Entity = stfake.NewEntity(2, stfake.P("m_hPawn", uint64(pawnHandle)), stfake.P("m_hPlayerPawn", uint64(pawnHandle)))

	assert.Equal(t, 2300*time.Millisecond, PlayerFlashed{Player: p}.FlashDuration())
}

func TestGrenadeEvent_Base(t *testing.T) {
	base := GrenadeEventBase{GrenadeEntityID: 1}
	flashEvent := FlashExplode{base}

	assert.Equal(t, base, flashEvent.Base())
}

func TestBombEvents(t *testing.T) {
	events := []BombEvent{
		BombDefuseStart{},
		BombDefuseAborted{},
		BombDefused{},
		BombExplode{},
		BombPlantBegin{},
		BombPlanted{},
	}

	for _, e := range events {
		e.implementsBombEvent()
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

func (p demoInfoProviderMock) FindEntityByHandle(uint64) *st.Entity {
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

func (p demoInfoProviderMock) FindPlayerByControllerHandle(uint64) *common.Player {
	return nil
}

func (p demoInfoProviderMock) FindPlayerByPawnHandle(uint64) *common.Player {
	return nil
}

func (p demoInfoProviderMock) FindWeaponByEntityID(int) *common.Equipment {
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

func (p demoInfoProviderMock) TeamState(common.Team) *common.TeamState {
	return nil
}

func (p demoInfoProviderMock) PropertyMissing(*st.Entity, string) {}
