package demoinfocs

import (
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
	h.gameState.entities[2] = pawn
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
	assert.Equal(t, []*cs.Equipment{proj.WeaponInstance()}, h.gameState.thrownGrenades[pl][cs.EqFlash])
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
	assert.Empty(t, h.gameState.thrownGrenades[pl][cs.EqFlash])
}

// A weapon is refunded if its owner's money increases in the tick in which it's destroyed.
func TestEntityBinder_ItemRefund(t *testing.T) {
	const moneyProp = "m_pInGameMoneyServices.m_iAccount"

	for name, tc := range map[string]struct {
		money  int32
		ticks  int // between the change of the money and the destruction
		refund bool
	}{
		"refunded":        {money: 1000, refund: true},
		"money decreased": {money: 100},
		"not in the tick": {money: 1000, ticks: 1},
	} {
		t.Run(name, func(t *testing.T) {
			h := newBinderHarness("CInferno")
			h.binder.bindWeapons()
			h.gameState.ingameTick = 4

			p := newParser()
			p.gameState = h.gameState
			stfake.Set(newTestPawn(p, 2), stfake.P("m_bInBuyZone", true))
			pl := newTestPlayer(p, 1, 2, 1)
			stfake.Set(pl.Entity(), stfake.P(moneyProp, int32(500)))

			weapons := make([]*st.Entity, 2)
			for i := range weapons {
				weapons[i] = stfake.NewEntity(testFlashA+i,
					stfake.P("m_iItemDefinitionIndex", testItemFlash),
					stfake.P("CBodyComponent.m_hModel", testItemFlash),
					stfake.P("m_hOwnerEntity", nil),
					stfake.P("m_bPinPulled", false),
					stfake.P("m_fThrowTime", float32(0)),
				)
				h.binder.bindWeapon(weapons[i])
				stfake.Update(weapons[i], stfake.P("m_hOwnerEntity", uint64(2)))
			}

			wep := h.gameState.weapons[testFlashB]

			stfake.Update(pl.Entity(), stfake.P(moneyProp, tc.money))
			h.gameState.ingameTick += tc.ticks
			stfake.Destroy(weapons[1])

			if tc.refund {
				assert.Equal(t, []events.ItemRefund{{Player: pl, Weapon: wep}}, dispatchedOf[events.ItemRefund](h.dispatched))
			} else {
				assert.Empty(t, dispatchedOf[events.ItemRefund](h.dispatched))
			}

			assert.Len(t, h.gameState.refundWatches[pl.Entity()], 1, "the other weapon")
			stfake.Destroy(pl.Entity())
			assert.Empty(t, h.gameState.refundWatches)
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
