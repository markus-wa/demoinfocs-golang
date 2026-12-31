package demoinfocs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

const testItemAK47 = uint64(7)

// refundHarness is player A (controller 1, pawn 2) with an AK-47, and player B (controller 3, pawn 4).
// Both are in the buy zone and have $1000.
type refundHarness struct {
	*binderHarness

	controllerA, controllerB *st.Entity
	pawnA                    *st.Entity
	weapon                   *st.Entity
}

func newRefundHarness(controllerProps ...stfake.Prop) *refundHarness {
	h := &refundHarness{binderHarness: newBinderHarness("CCSPlayerController", "CCSPlayerPawn", "CInferno")}
	h.binder.bindPlayers()
	h.binder.bindWeapons()

	connect := func(controllerID, pawnID int, steamID uint64) (controller, pawn *st.Entity) {
		h.binder.rawPlayers[controllerID-1] = &cs.PlayerInfo{XUID: steamID, UserID: controllerID - 1}
		controller = h.newHarnessController(controllerID, steamID, "", pawnID, controllerProps...)
		stfake.Create(controller)
		setMoney(controller, 1000)

		pawn = h.newHarnessPawn(pawnID, controllerID)
		stfake.Create(pawn)
		stfake.Update(pawn, stfake.P("m_bInBuyZone", true))

		return controller, pawn
	}

	h.controllerA, h.pawnA = connect(1, 2, testSteamIDA)
	h.controllerB, _ = connect(3, 4, testSteamIDA+1)

	h.weapon = stfake.NewEntity(100,
		stfake.P("m_iItemDefinitionIndex", testItemAK47),
		stfake.P("CBodyComponent.m_hModel", testItemAK47),
		stfake.P("m_hOwnerEntity", uint64(2)),
		stfake.P("m_fLastShotTime", nil),
	)
	h.binder.bindWeapon(h.weapon)
	stfake.Create(h.weapon)
	h.nextTick()

	return h
}

func (h *refundHarness) nextTick() { h.gameState.ingameTick++ }

func (h *refundHarness) setOwner(pawnID uint64) {
	stfake.Update(h.weapon, stfake.P("m_hOwnerEntity", pawnID))
	h.nextTick()
}

func (h *refundHarness) dropWeapon() { h.setOwner(constants.InvalidEntityHandleSource2) }

func setMoney(controller *st.Entity, money int32) {
	stfake.Update(controller, stfake.P("m_pInGameMoneyServices.m_iAccount", money))
}

// respawn updates the player like a match start or restart, a round restore or the end of the warmup does,
// if they got the same start money before.
func respawn(controller *st.Entity, money int32) {
	setMoney(controller, money)
	stfake.Update(controller, stfake.P("m_iPawnLifetimeStart", int32(256)))
}

func TestEntityBinder_ItemRefund(t *testing.T) {
	const noRefund = 0

	for _, tc := range []struct {
		name string
		// run ends with the weapon's destruction
		run func(h *refundHarness)
		// wantController is the entity ID of the refunded player's controller
		wantController int
	}{
		{"refund", func(h *refundHarness) {
			setMoney(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, 1},
		{"dropped and taken back", func(h *refundHarness) {
			h.dropWeapon()
			h.setOwner(2)
			setMoney(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, 1},
		{"refund of the new owner", func(h *refundHarness) {
			h.setOwner(4)
			setMoney(h.controllerB, 3700)
			stfake.Destroy(h.weapon)
		}, 3},
		{"refund of the new owner, the previous one's money rises too", func(h *refundHarness) {
			h.setOwner(4)
			setMoney(h.controllerB, 3700)
			setMoney(h.controllerA, 5000)
			stfake.Destroy(h.weapon)
		}, 3},
		{"refund of the new owner, the previous one buys", func(h *refundHarness) {
			h.setOwner(4)
			setMoney(h.controllerB, 3700)
			setMoney(h.controllerA, 700)
			stfake.Destroy(h.weapon)
		}, 3},
		{"only the previous owner's money rises", func(h *refundHarness) {
			h.setOwner(4)
			setMoney(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"refund of the new owner, the previous one's money rose on an earlier tick", func(h *refundHarness) {
			h.setOwner(4)
			setMoney(h.controllerA, 5000)
			h.nextTick()
			setMoney(h.controllerB, 3700)
			stfake.Destroy(h.weapon)
		}, 3},
		{"purchase", func(h *refundHarness) {
			setMoney(h.controllerA, 700)
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"owner respawns with more money", func(h *refundHarness) {
			respawn(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"owner respawns with more start money, in the second they had already respawned in", func(h *refundHarness) {
			setMoney(h.controllerA, 3700)
			stfake.Update(h.controllerA, stfake.P("m_pInGameMoneyServices.m_iStartAccount", int32(3700)))
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"refund after the owner respawned on an earlier tick", func(h *refundHarness) {
			respawn(h.controllerA, 800)
			h.nextTick()
			setMoney(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, 1},
		{"refund while another player respawns", func(h *refundHarness) {
			setMoney(h.controllerA, 3700)
			respawn(h.controllerB, 3700)
			stfake.Destroy(h.weapon)
		}, 1},
		{"new owner respawns with more money", func(h *refundHarness) {
			h.setOwner(4)
			respawn(h.controllerB, 3700)
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"money rose on an earlier tick", func(h *refundHarness) {
			setMoney(h.controllerA, 3700)
			h.nextTick()
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"outside the buy zone", func(h *refundHarness) {
			stfake.Update(h.pawnA, stfake.P("m_bInBuyZone", false))
			setMoney(h.controllerA, 3700)
			stfake.Destroy(h.weapon)
		}, noRefund},
		{"weapon entity replaced", func(h *refundHarness) {
			setMoney(h.controllerA, 3700)
			stfake.Replace(h.weapon)
		}, noRefund},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRefundHarness(
				stfake.P("m_iPawnLifetimeStart", int32(248)),
				stfake.P("m_pInGameMoneyServices.m_iStartAccount", int32(800)),
			)
			weapon := h.gameState.weapons[h.weapon.ID()]

			tc.run(h)

			refunds := dispatchedOf[events.ItemRefund](h.dispatched)
			if tc.wantController == noRefund {
				assert.Empty(t, refunds)

				return
			}

			require.Len(t, refunds, 1)
			assert.Equal(t, tc.wantController, refunds[0].Player.EntityID())
			assert.Same(t, weapon, refunds[0].Weapon)
		})
	}
}

func TestEntityBinder_ItemRefund_WithoutResetProperties(t *testing.T) {
	h := newRefundHarness()

	setMoney(h.controllerA, 3700)
	stfake.Destroy(h.weapon)

	assert.Len(t, dispatchedOf[events.ItemRefund](h.dispatched), 1)
}
