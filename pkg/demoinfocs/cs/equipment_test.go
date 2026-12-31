package cs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestEquipment_Owner(t *testing.T) {
	const (
		pawnHandle       = uint64(10)
		controllerHandle = uint64(20)
		orphanPawnHandle = uint64(11)
	)

	human, bot, disconnected := new(Player), new(Player), new(Player)
	provider := demoInfoProviderMock{
		entitiesByHandle: map[uint64]*st.Entity{
			// the pawn of a bot that a human player has taken over
			pawnHandle: stfake.NewPawn(int(pawnHandle), stfake.P("m_hController", controllerHandle)),
			orphanPawnHandle: stfake.NewPawn(int(orphanPawnHandle),
				stfake.P("m_hController", uint64(constants.InvalidEntityHandleSource2))),
		},
		playersByHandle: map[uint64]*Player{
			controllerHandle: human,
			pawnHandle:       bot,
			orphanPawnHandle: disconnected,
		},
	}
	weaponOwnedBy := func(owner uint64) *Equipment {
		return newEquipment(provider, stfake.NewEntity(1, stfake.P("m_hOwnerEntity", owner)), EqAK47, 0)
	}

	assert.Same(t, human, weaponOwnedBy(pawnHandle).Owner(), "the human player controlling the bot")
	assert.Same(t, disconnected, weaponOwnedBy(orphanPawnHandle).Owner(), "the player of the pawn without controller")
	assert.Nil(t, weaponOwnedBy(uint64(constants.InvalidEntityHandleSource2)).Owner(), "dropped")
	assert.Nil(t, newEquipment(nil, nil, EqAK47, 1).Owner(), "no entity")

	// a weapon slot references the weapon before its entity is created
	placeholder := newEquipment(provider, nil, EqUnknown, 2)
	placeholder.state.Owner = human
	assert.Same(t, human, placeholder.Owner(), "the player whose weapon slot holds it")
}

// The thrown weapon may have left the thrower's inventory with the throw.
func TestEquipment_Owner_ThrownGrenade(t *testing.T) {
	thrower := new(Player)
	proj := newGrenadeProjectile(demoInfoProviderMock{}, stfake.NewEntity(1), thrower, 1)
	wep := newEquipment(demoInfoProviderMock{}, stfake.NewEntity(2, stfake.P("m_hOwnerEntity", uint64(constants.InvalidEntityHandleSource2))), EqFlash, 2)
	wep.state.Projectile = proj

	assert.Same(t, thrower, wep.Owner())
}

func TestEquipmentElement_Class(t *testing.T) {
	assert.Equal(t, EqClassUnknown, EqUnknown.Class(), "EqUnknown should have the class EqClassUnknown")
	assert.Equal(t, EqClassPistols, EqP2000.Class(), "EqP2000 should have the class EqClassPistols")
	assert.Equal(t, EqClassPistols, EqRevolver.Class(), "EqRevolver should have the class EqClassPistols")
	assert.Equal(t, EqClassRifle, EqG3SG1.Class(), "EqG3SG1 should have the class EqClassRifle")
}

func TestEquipmentElement_Name(t *testing.T) {
	assert.Equal(t, "Dual Berettas", EqDualBerettas.String(), "EqDualBerettas should be named correctly")
	assert.Equal(t, "Medi-Shot", EqHealthShot.String())

	for index, eq := range equipmentIndexMapping {
		assert.NotEmpty(t, eq.String(), "item definition index %d (%d) has no name", index, eq)
	}
}

func TestEquipmentTypeByName(t *testing.T) {
	assert.Equal(t, EqKnife, EquipmentTypeByName("weapon_bayonet"), "'weapon_bayonet' should be mapped to EqKnife")
	assert.Equal(t, EqKnife, EquipmentTypeByName("weapon_knife_butterfly"), "'weapon_knife_butterfly' should be mapped to EqKnife")
	assert.Equal(t, EqM4A4, EquipmentTypeByName("weapon_m4a1"), "'weapon_m4a1' should be mapped to EqM4A4") // This is correct, weapon_m4a1 == M4A4
	assert.Equal(t, EqM4A1, EquipmentTypeByName("weapon_m4a1_silencer"), "'weapon_m4a1_silencer' should be mapped to EqM4A1")
	assert.Equal(t, EqKevlar, EquipmentTypeByName("weapon_vest"), "'weapon_vest' should be mapped to EqKevlar")
	assert.Equal(t, EqHelmet, EquipmentTypeByName("weapon_vesthelm"), "'weapon_vesthelm' should be mapped to EqHelmet")
	assert.Equal(t, EqHealthShot, EquipmentTypeByName("healthshot"), "'healthshot' should be mapped to EqHealthShot")
	assert.Equal(t, EqHealthShot, EquipmentTypeByName("weapon_healthshot"), "'weapon_healthshot' should be mapped to EqHealthShot")
	assert.Equal(t, EqUnknown, EquipmentTypeByName("asdf"), "'asdf' should be mapped to EqUnknown")
}

func TestWeirdCS2Values(t *testing.T) {
	assert.Equal(t, EqDeagle, EquipmentTypeByName("deagle_vip"), "'deagle_vip' should be mapped to EqDeagle")
	assert.Equal(t, EqUSP, EquipmentTypeByName("usp_silencer_vip"), "'usp_silencer_vip' should be mapped to EqUSP")
	assert.Equal(t, EqUSP, EquipmentTypeByName("5e_vip_usp_silencer"), "'5e_vip_usp_silencer' should be mapped to EqUSP")
	assert.Equal(t, EqAK47, EquipmentTypeByName("5e_vip_ak47"), "'5e_vip_ak47' should be mapped to EqAK47")
	assert.Equal(t, EqDeagle, EquipmentTypeByName("5e_default_deagle"), "'5e_default_deagle' should be mapped to EqDeagle")
}

// A name matching several known names of different types maps to the longest (most specific) one,
// not to whichever comes first in map iteration order.
func TestEquipmentTypeByName_AmbiguousPrefixSuffix(t *testing.T) {
	for range 20 {
		// prefix "mac10" (EqMac10) and suffix "ak47" (EqAK47) - longer wins
		assert.Equal(t, EqMac10, EquipmentTypeByName("weapon_mac10_ak47"))
		// prefix "usp_silencer" (EqUSP) beats suffix "awp" (EqAWP)
		assert.Equal(t, EqUSP, EquipmentTypeByName("usp_silencer_awp"))
		// prefix "ak47" and suffix "m249" have the same length - ties are broken by name
		assert.Equal(t, EqAK47, EquipmentTypeByName("ak47_m249"))
	}
}

func TestEquipment_Class(t *testing.T) {
	assert.Equal(t, EqClassUnknown, newEquipment(nil, nil, EqUnknown, UniqueID(1)).Class(), "EqUnknown should have the class EqClassUnknown")
	assert.Equal(t, EqClassPistols, newEquipment(nil, nil, EqP2000, UniqueID(1)).Class(), "EqP2000 should have the class EqClassPistols")
	assert.Equal(t, EqClassPistols, newEquipment(nil, nil, EqRevolver, UniqueID(1)).Class(), "EqRevolver should have the class EqClassPistols")
	assert.Equal(t, EqClassRifle, newEquipment(nil, nil, EqG3SG1, UniqueID(1)).Class(), "EqG3SG1 should have the class EqClassRifle")
}

func TestEquipment_UniqueID(t *testing.T) {
	assert.NotEqual(t, newEquipment(nil, nil, EqAK47, UniqueID(1)).UniqueID(), newEquipment(nil, nil, EqAK47, UniqueID(2)).UniqueID(), "UniqueIDs of different equipment instances should be different")
}

func TestEquipment_AmmoInMagazine(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_iClip1", st.PropertyValue{Any: uint32(30)}), EqAK47, 0)

	// the field decoder already removed the +1 offset of m_iClip1, the value is the number of bullets
	assert.Equal(t, 30, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_Empty(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_iClip1", st.PropertyValue{Any: uint32(0)}), EqAK47, 0)

	assert.Equal(t, 0, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_Grenade(t *testing.T) {
	wep := newEquipment(nil, nil, EqFlash, 0)

	assert.Equal(t, 1, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_EntityNil(t *testing.T) {
	wep := newEquipment(nil, nil, EqAK47, 0)

	assert.Equal(t, 0, wep.AmmoInMagazine())
}

func TestEquipment_AmmoReserve(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_pReserveAmmo.0000", st.PropertyValue{Any: int32(60)}), EqAK47, 0)

	assert.Equal(t, 60, wep.AmmoReserve())
}

// The parser doesn't warn about properties without a value, e.g. on POV demos (#570).
func TestEquipment_NoValue(t *testing.T) {
	assertReadsZero(t, stfake.NewEntity(1, stfake.P("m_iClip1", nil), stfake.P("m_zoomLevel", nil),
		stfake.P("m_pReserveAmmo.0000", nil), stfake.P("m_flRecoilIndex", nil), stfake.P("m_bSilencerOn", nil)))
}

// All weapons have the properties, except for m_zoomLevel: only the ones with a scope do.
func TestEquipment_Missing(t *testing.T) {
	assertReadsZero(t, stfake.NewEntity(1), "m_iClip1", "m_pReserveAmmo.0000", "m_flRecoilIndex", "m_bSilencerOn")
}

func assertReadsZero(t *testing.T, weapon *st.Entity, wantMissing ...string) {
	t.Helper()

	var missing []string

	wep := newEquipment(demoInfoProviderMock{missingProps: &missing}, weapon, EqAK47, 0)

	assert.Zero(t, wep.AmmoInMagazine())
	assert.Zero(t, wep.ZoomLevel())
	assert.Zero(t, wep.AmmoReserve())
	assert.Zero(t, wep.RecoilIndex())
	assert.False(t, wep.Silenced())
	assert.Equal(t, wantMissing, missing)
}

func TestEquipment_AmmoReserve_Grenade_OwnerNil(t *testing.T) {
	wep := newEquipment(nil, nil, EqFlash, 0)

	assert.Equal(t, 0, wep.AmmoReserve())
}

func TestEquipment_AmmoReserve_EntityNil(t *testing.T) {
	wep := newEquipment(nil, nil, EqAK47, 0)

	assert.Equal(t, 0, wep.AmmoReserve())
}

func TestEquipment_ZoomLevel(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_zoomLevel", st.PropertyValue{Any: int32(2)}), EqAK47, 0)

	assert.Equal(t, ZoomFull, wep.ZoomLevel())
}

func TestEquipment_ZoomLevel_EntityNil(t *testing.T) {
	wep := newEquipment(nil, nil, EqAK47, 0)

	assert.Equal(t, ZoomLevel(0), wep.ZoomLevel())
}

func TestEquipment_Not_Silenced(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: false}), EqAK47, 0)

	assert.Equal(t, false, wep.Silenced())
}

func TestEquipment_Silenced_On_Off(t *testing.T) {
	wep := newEquipment(nil, entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: true}), EqUSP, 0)
	assert.Equal(t, true, wep.Silenced(), "Weapon should be silenced after the property value has been set to 1.")

	wep.state.Entity = entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: false})
	assert.Equal(t, false, wep.Silenced(), "Weapon should not be silenced after the property value has been set to 0.")
}

func TestEquipment_Silenced_EntityNil(t *testing.T) {
	wep := newEquipment(nil, nil, EqAK47, 0)

	assert.False(t, wep.Silenced())
}

func TestEquipmentAlternative(t *testing.T) {
	assert.Equal(t, EqUSP, EquipmentAlternative(EqP2000))
	assert.Equal(t, EqCZ, EquipmentAlternative(EqP250))
	assert.Equal(t, EqCZ, EquipmentAlternative(EqFiveSeven))
	assert.Equal(t, EqCZ, EquipmentAlternative(EqTec9))
	assert.Equal(t, EqRevolver, EquipmentAlternative(EqDeagle))
	assert.Equal(t, EqMP5, EquipmentAlternative(EqMP7))
	assert.Equal(t, EqM4A1, EquipmentAlternative(EqM4A4))
}

func TestEquipmentTypeByItemIndex(t *testing.T) {
	eq, ok := EquipmentTypeByItemIndex(7)
	assert.True(t, ok)
	assert.Equal(t, EqAK47, eq, "7 is weapon_ak47")

	eq, ok = EquipmentTypeByItemIndex(999999)
	assert.False(t, ok)
	assert.Equal(t, EqUnknown, eq)
}
