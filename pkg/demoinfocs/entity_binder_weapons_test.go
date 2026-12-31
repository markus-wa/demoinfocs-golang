package demoinfocs

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// newWeaponsHarness binds the Players and Weapons families and returns a player (controller 1, user-ID 0)
// with its pawn 2, registered with the game state's entities like the Parser does.
func newWeaponsHarness(t *testing.T) (*binderHarness, *cs.Player, *st.Entity) {
	t.Helper()

	h := newBinderHarness("CCSPlayerController", "CCSPlayerPawn", "CInferno")
	h.binder.bindPlayers()
	h.binder.bindWeapons()

	h.binder.rawPlayers[0] = &cs.PlayerInfo{XUID: testSteamIDA, Name: "A", UserID: 0}
	stfake.Create(h.newHarnessController(1, testSteamIDA, "A", 2))

	pawn := h.newHarnessPawn(2, 1)
	h.gameState.setEntity(2, pawn)
	stfake.Create(pawn)

	pl := h.gameState.playersByEntityID[1]
	require.Same(t, pl, h.gameState.Participants().FindByPawnHandle(2))

	h.resetCaptured()

	return h, pl, pawn
}

func TestEntityBinder_BindWeaponAndGrenadeProjectile(t *testing.T) {
	h, pl, pawn := newWeaponsHarness(t)

	wepEntity := stfake.NewEntity(testFlashA,
		stfake.P("m_iItemDefinitionIndex", testItemFlash),
		stfake.P("CBodyComponent.m_hModel", testItemFlash),
		stfake.P("m_hOwnerEntity", uint64(2)),
		stfake.P("m_fLastShotTime", nil),
		stfake.P("m_iClip1", nil),
		stfake.P("m_bPinPulled", false),
		stfake.P("m_fThrowTime", float32(0)),
	)
	h.binder.bindWeapon(wepEntity)
	stfake.Update(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], uint64(testFlashA)))

	wep := h.gameState.weapons[testFlashA]
	require.NotNil(t, wep)
	assert.Equal(t, cs.EqFlash, wep.Type())
	assert.Same(t, pl, wep.Owner())
	assert.Equal(t, cs.EqFlash, h.binder.equipmentTypePerModel[testItemFlash])

	// the pin is pulled, the projectile is created a few ticks later
	stfake.Update(wepEntity, stfake.P("m_bPinPulled", true))

	h.frame = 5
	projEntity := stfake.NewEntity(testProjectileID,
		stfake.P("m_hOwnerEntity", uint64(2)),
		stfake.P("CBodyComponent.m_hModel", testItemFlash),
		stfake.P("m_hThrower", uint64(2)),
	)
	h.binder.bindGrenadeProjectiles(projEntity)
	stfake.Create(projEntity)

	proj := h.gameState.grenadeProjectiles[testProjectileID]
	require.NotNil(t, proj)
	assert.Same(t, pl, proj.Thrower())
	assert.Same(t, wepEntity, proj.WeaponInstance().Entity())
	assert.Same(t, proj.WeaponInstance(), h.gameState.getThrownGrenade(pl, cs.EqFlash))
	assert.Len(t, dispatchedOf[events.WeaponFire](h.dispatched), 1)
	assert.Equal(t, []events.GrenadeProjectileThrow{{Projectile: proj}}, dispatchedOf[events.GrenadeProjectileThrow](h.dispatched))
	require.Len(t, proj.Trajectory(), 1)
	assert.Equal(t, 5, proj.Trajectory()[0].FrameID)
	assert.Equal(t, 5*time.Second, proj.Trajectory()[0].Time)

	// the flashbang detonates
	h.frame = 6
	stfake.Destroy(projEntity)

	assert.Len(t, dispatchedOf[events.FlashExplode](h.dispatched), 1)
	assert.Equal(t, []events.GrenadeProjectileDestroy{{Projectile: proj}}, dispatchedOf[events.GrenadeProjectileDestroy](h.dispatched))
	assert.Empty(t, h.gameState.grenadeProjectiles)
}

// The queue pairs flashed players with detonations to mimic player_blind, nothing else empties it before the round ends.
func TestEntityBinder_FlyingFlashbangs_OnlyWithMimic(t *testing.T) {
	for _, disableMimic := range []bool{false, true} {
		t.Run(fmt.Sprintf("disableMimic=%v", disableMimic), func(t *testing.T) {
			h, _, _ := newWeaponsHarness(t)
			h.binder.disableMimicSource1GameEvents = disableMimic
			h.binder.equipmentTypePerModel[testItemFlash] = cs.EqFlash

			projEntity := stfake.NewEntity(testProjectileID,
				stfake.P("m_hOwnerEntity", uint64(2)),
				stfake.P("CBodyComponent.m_hModel", testItemFlash),
				stfake.P("m_hThrower", uint64(2)),
			)
			h.binder.bindGrenadeProjectiles(projEntity)
			stfake.Create(projEntity)

			require.Len(t, dispatchedOf[events.GrenadeProjectileThrow](h.dispatched), 1)
			assert.Equal(t, !disableMimic, len(h.gameState.flyingFlashbangs) == 1)
		})
	}
}

func TestEntityBinder_BindNewInferno(t *testing.T) {
	h, pl, _ := newWeaponsHarness(t)

	infEntity := stfake.New(stfake.Spec{
		Parser: h.stParser,
		Class:  "CInferno",
		ID:     400,
		Props:  []stfake.Prop{stfake.P("m_hOwnerEntity", uint64(2))},
	})
	stfake.Create(infEntity)

	inf := h.gameState.infernos[400]
	require.NotNil(t, inf)
	assert.Same(t, pl, inf.Thrower())
	assert.Empty(t, dispatchedOf[events.InfernoStart](h.dispatched), "delayed to the end of the frame")

	h.endFrame()
	assert.Equal(t, []events.InfernoStart{{Inferno: inf}}, dispatchedOf[events.InfernoStart](h.dispatched))

	stfake.Destroy(infEntity)

	assert.Equal(t, []events.InfernoExpired{{Inferno: inf}}, dispatchedOf[events.InfernoExpired](h.dispatched))
	assert.Empty(t, h.gameState.infernos)
}
