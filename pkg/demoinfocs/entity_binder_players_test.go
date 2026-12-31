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

// testWeaponEntityID is the entity-ID of the weapons created by fakeWeaponEntity.
const testWeaponEntityID = 300

// fakeWeaponEntity creates a weapon entity for bindWeapon.
func fakeWeaponEntity(serial int, itemIndex uint64) *st.Entity {
	return stfake.New(stfake.Spec{
		ID:     testWeaponEntityID,
		Serial: serial,
		Props: []stfake.Prop{
			stfake.P("m_iItemDefinitionIndex", itemIndex),
			stfake.P("CBodyComponent.m_hModel", uint64(1)),
			stfake.P("m_hOwnerEntity", uint64(constants.InvalidEntityHandleSource2)),
			stfake.P("m_fLastShotTime", nil),
			stfake.P("m_iClip1", nil),
		},
	})
}

// The server may create a new weapon entity at the index of one it never deleted, and assign it to a player
// (m_hMyWeapons, read earlier in the same packet) before it's created.
// The player's inventory must get the new weapon, not the replaced one (#601).
// bindFakePawnWeapons returns a player whose pawn's weapon slots are bound and a function
// that updates the first slot to the given handle.
func bindFakePawnWeapons(p *Parser) (pl *cs.Player, setSlot0 func(handle uint64)) {
	pawn := newTestPawn(p, testThrowerPawnID)
	pl = newTestPlayer(p, testThrowerControllerID, testThrowerPawnID, 1)

	p.entityBinder.bindPlayerWeapons(pawn, func() *cs.Player { return pl })

	return pl, func(handle uint64) {
		stfake.Update(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], handle))
	}
}

func weaponHandle(serial int) uint64 {
	return uint64(testWeaponEntityID) | uint64(serial)<<constants.MaxEdictBitsSource2
}

// replacementSerials are the serials of a replaced weapon entity and of the entity replacing it at the same
// index. Serial numbers have 10 bits and wrap around, see isNewerSerial.
var replacementSerials = []struct {
	name     string
	old, new int
}{
	{"incremented", 1, 2},
	{"wrapped around", 1023, 0},
}

// The server may create a new weapon entity at the index of one it never deleted, and assign it to a player
// (m_hMyWeapons, read earlier in the same packet) before it's created.
// The player's inventory must get the new weapon, not the replaced one (#601).
func TestBindPlayerWeapons_WeaponAssignedBeforeReplacingEntityIsCreated(t *testing.T) {
	for _, serials := range replacementSerials {
		t.Run(serials.name, func(t *testing.T) {
			p := newParser()

			oldEntity := fakeWeaponEntity(serials.old, 1) // Desert Eagle
			p.entityBinder.bindWeapon(oldEntity)
			oldWeapon := p.gameState.weapons[testWeaponEntityID]

			pl, setSlot0 := bindFakePawnWeapons(p)

			// 1. the pawn gets the new weapon while the old entity is still at the index
			setSlot0(weaponHandle(serials.new))

			// 2. the old entity is destroyed (replaced) and 3. the new one is created
			stfake.Destroy(oldEntity)

			newEntity := fakeWeaponEntity(serials.new, 61) // USP-S
			p.entityBinder.bindWeapon(newEntity)

			require.Len(t, pl.Weapons(), 1)
			wep := pl.Weapons()[0]
			assert.Same(t, p.gameState.weapons[testWeaponEntityID], wep)
			assert.Equal(t, cs.EqUSP, wep.Type())
			assert.Same(t, newEntity, wep.Entity())
			assert.NotSame(t, oldWeapon, wep)
			assert.Equal(t, cs.EqDeagle, oldWeapon.Type(), "the replaced weapon must not be modified")
		})
	}
}

// The other way around: the new weapon entity is created before the pawn's slots are updated,
// slots may still reference the previous serial in the meantime - that must not replace the new weapon.
func TestBindPlayerWeapons_ReplacingEntityCreatedBeforeInventoryUpdate(t *testing.T) {
	p := newParser()

	oldEntity := fakeWeaponEntity(1, 1) // Desert Eagle
	p.entityBinder.bindWeapon(oldEntity)

	pl, setSlot0 := bindFakePawnWeapons(p)
	setSlot0(weaponHandle(1))

	// 1. the old entity is destroyed (replaced) and the new one is created
	stfake.Destroy(oldEntity)

	newEntity := fakeWeaponEntity(2, 61) // USP-S
	p.entityBinder.bindWeapon(newEntity)
	newWeapon := p.gameState.weapons[testWeaponEntityID]

	// 2. the inventory is re-read while the slot still has the previous serial
	setSlot0(weaponHandle(1))

	assert.Same(t, newWeapon, p.gameState.weapons[testWeaponEntityID], "the new weapon must not be replaced by a placeholder")
	assert.Equal(t, []*cs.Equipment{newWeapon}, pl.Weapons())

	// 3. the slot is updated to the new serial
	setSlot0(weaponHandle(2))

	assert.Equal(t, []*cs.Equipment{newWeapon}, pl.Weapons())
	assert.Same(t, newEntity, newWeapon.Entity())
	assert.Equal(t, cs.EqUSP, newWeapon.Type())
}

// A slot whose handle has the invalid handle's index references no weapon.
func TestBindPlayerWeapons_InvalidHandle(t *testing.T) {
	for _, handle := range []uint64{constants.InvalidEntityHandleSource2, 5<<14 | 16383, 0xFFFFFFFF} {
		p := newParser()
		pl, setSlot0 := bindFakePawnWeapons(p)

		setSlot0(handle)

		assert.Empty(t, pl.Weapons(), "%#x", handle)
		assert.Empty(t, p.gameState.Weapons(), "%#x", handle)
	}
}

func TestEntityBinder_BindPlayers(t *testing.T) {
	h := newBinderHarness("CCSPlayerController", "CCSPlayerPawn")
	h.binder.bindPlayers()

	// userinfo carries the Steam name, the controller the server-enforced one
	h.binder.rawPlayers[0] = &cs.PlayerInfo{XUID: testSteamIDA, Name: "steam name", UserID: 0}

	ctrl := h.newHarnessController(1, testSteamIDA, "A", 2)
	stfake.Create(ctrl)

	pl := h.gameState.playersByEntityID[1]
	require.NotNil(t, pl)
	assert.Equal(t, "A", pl.Name())
	assert.Equal(t, testSteamIDA, pl.SteamID64())
	assert.Same(t, pl, h.gameState.playersByUserID[0])
	assert.Equal(t, []events.PlayerConnect{{Player: pl}}, dispatchedOf[events.PlayerConnect](h.dispatched))

	stfake.Update(ctrl, stfake.P("m_iszPlayerName", "A2"))
	assert.Equal(t, []events.PlayerNameChange{{Player: pl, OldName: "A", NewName: "A2"}}, dispatchedOf[events.PlayerNameChange](h.dispatched))

	// the pawn binds its weapon slots to the controller's player
	pawn := h.newHarnessPawn(2, 1)
	stfake.Create(pawn)
	stfake.Update(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], uint64(100)))

	require.NotNil(t, h.gameState.weapons[100])
	assert.Same(t, pl, h.gameState.weapons[100].Owner())

	// without CSVCMsg_UserCommands, buttons come from the pawn
	h.resetCaptured()
	stfake.Update(pawn, stfake.P("m_pMovementServices.m_nButtonDownMaskPrev", uint64(1)))
	assert.Equal(t, []events.PlayerButtonsStateUpdate{{Player: pl, ButtonsState: 1}}, dispatchedOf[events.PlayerButtonsStateUpdate](h.dispatched))

	stfake.Destroy(ctrl)

	assert.Nil(t, h.gameState.playersByEntityID[1])
	assert.Nil(t, h.gameState.playersByUserID[0])
	assert.Empty(t, h.binder.dirtyControllers)
}

// A pawn whose controller handle has no value, e.g. without an instance baseline, is bound without a controller.
func TestEntityBinder_BindPlayerPawn_ControllerWithoutValue(t *testing.T) {
	h := newBinderHarness("CCSPlayerPawn")
	pawn := stfake.New(stfake.Spec{
		Parser: h.stParser,
		Class:  "CCSPlayerPawn",
		ID:     2,
		Props: append(testPawnProps(),
			stfake.P("m_hController", nil),
			stfake.P("m_flFlashDuration", float32(0)),
			stfake.P("m_pMovementServices.m_nButtonDownMaskPrev", uint64(0)),
		),
	})
	h.binder.bindNewPlayerPawn(pawn)

	assert.NotPanics(t, func() { stfake.Create(pawn) })
	assert.NotPanics(t, func() { stfake.Update(pawn, stfake.P("m_flFlashDuration", float32(2))) })
}
