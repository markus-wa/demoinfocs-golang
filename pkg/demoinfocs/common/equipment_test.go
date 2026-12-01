package common

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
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
		return &Equipment{state: commonbridge.EquipmentState{
			Type:     int(EqAK47),
			Entity:   stfake.NewEntity(1, stfake.P("m_hOwnerEntity", owner)),
			Provider: provider,
		}}
	}

	assert.Same(t, human, weaponOwnedBy(pawnHandle).Owner(), "the human player controlling the bot")
	assert.Same(t, disconnected, weaponOwnedBy(orphanPawnHandle).Owner(), "the player of the pawn without controller")
	assert.Nil(t, weaponOwnedBy(uint64(constants.InvalidEntityHandleSource2)).Owner(), "dropped")
	assert.Nil(t, NewEquipment(EqAK47, 1).Owner(), "no entity")
}

// The thrown weapon may have left the thrower's inventory with the throw.
func TestEquipment_Owner_ThrownGrenade(t *testing.T) {
	thrower := new(Player)
	proj := NewGrenadeProjectile(demoInfoProviderMock{}, stfake.NewEntity(1), thrower, 1)
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:       int(EqFlash),
		Entity:     stfake.NewEntity(2, stfake.P("m_hOwnerEntity", uint64(constants.InvalidEntityHandleSource2))),
		Provider:   demoInfoProviderMock{},
		Projectile: proj,
	}}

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

	for index, eq := range EquipmentIndexMapping {
		assert.NotEmpty(t, eq.String(), "item definition index %d (%d) has no name", index, eq)
	}
}

func TestMapEquipment(t *testing.T) {
	assert.Equal(t, EqKnife, MapEquipment("weapon_bayonet"), "'weapon_bayonet' should be mapped to EqKnife")
	assert.Equal(t, EqKnife, MapEquipment("weapon_knife_butterfly"), "'weapon_knife_butterfly' should be mapped to EqKnife")
	assert.Equal(t, EqM4A4, MapEquipment("weapon_m4a1"), "'weapon_m4a1' should be mapped to EqM4A4") // This is correct, weapon_m4a1 == M4A4
	assert.Equal(t, EqM4A1, MapEquipment("weapon_m4a1_silencer"), "'weapon_m4a1_silencer' should be mapped to EqM4A1")
	assert.Equal(t, EqKevlar, MapEquipment("weapon_vest"), "'weapon_vest' should be mapped to EqKevlar")
	assert.Equal(t, EqHelmet, MapEquipment("weapon_vesthelm"), "'weapon_vesthelm' should be mapped to EqHelmet")
	assert.Equal(t, EqUnknown, MapEquipment("asdf"), "'asdf' should be mapped to EqUnknown")
}

func TestWeirdCS2Values(t *testing.T) {
	assert.Equal(t, EqDeagle, MapEquipment("deagle_vip"), "'deagle_vip' should be mapped to EqDeagle")
	assert.Equal(t, EqUSP, MapEquipment("usp_silencer_vip"), "'usp_silencer_vip' should be mapped to EqUSP")
	assert.Equal(t, EqUSP, MapEquipment("5e_vip_usp_silencer"), "'5e_vip_usp_silencer' should be mapped to EqUSP")
	assert.Equal(t, EqAK47, MapEquipment("5e_vip_ak47"), "'5e_vip_ak47' should be mapped to EqAK47")
	assert.Equal(t, EqDeagle, MapEquipment("5e_default_deagle"), "'5e_default_deagle' should be mapped to EqDeagle")
}

// A name matching several known names of different types maps to the longest (most specific) one,
// not to whichever comes first in map iteration order.
func TestMapEquipment_AmbiguousPrefixSuffix(t *testing.T) {
	for range 20 {
		// prefix "mac10" (EqMac10) and suffix "ak47" (EqAK47) - longer wins
		assert.Equal(t, EqMac10, MapEquipment("weapon_mac10_ak47"))
		// prefix "usp_silencer" (EqUSP) beats suffix "awp" (EqAWP)
		assert.Equal(t, EqUSP, MapEquipment("usp_silencer_awp"))
		// prefix "ak47" and suffix "m249" have the same length - ties are broken by name
		assert.Equal(t, EqAK47, MapEquipment("ak47_m249"))
	}
}

func TestEquipment_Class(t *testing.T) {
	assert.Equal(t, EqClassUnknown, NewEquipment(EqUnknown, UniqueID(1)).Class(), "EqUnknown should have the class EqClassUnknown")
	assert.Equal(t, EqClassPistols, NewEquipment(EqP2000, UniqueID(1)).Class(), "EqP2000 should have the class EqClassPistols")
	assert.Equal(t, EqClassPistols, NewEquipment(EqRevolver, UniqueID(1)).Class(), "EqRevolver should have the class EqClassPistols")
	assert.Equal(t, EqClassRifle, NewEquipment(EqG3SG1, UniqueID(1)).Class(), "EqG3SG1 should have the class EqClassRifle")
}

func TestEquipment_UniqueID(t *testing.T) {
	assert.NotEqual(t, NewEquipment(EqAK47, UniqueID(1)).UniqueID(), NewEquipment(EqAK47, UniqueID(2)).UniqueID(), "UniqueIDs of different equipment instances should be different")
}

func TestEquipment_AmmoInMagazine(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entityWithProperty("m_iClip1", st.PropertyValue{Any: uint32(30)}),
	}}

	// the field decoder already removed the +1 offset of m_iClip1, the value is the number of bullets
	assert.Equal(t, 30, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_Empty(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entityWithProperty("m_iClip1", st.PropertyValue{Any: uint32(0)}),
	}}

	assert.Equal(t, 0, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_NotFound(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entityWithoutProperty("m_iClip1"),
	}}

	assert.Equal(t, -1, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_Grenade(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqFlash),
	}}

	assert.Equal(t, 1, wep.AmmoInMagazine())
}

func TestEquipment_AmmoInMagazine_EntityNil(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqAK47),
	}}

	assert.Equal(t, 0, wep.AmmoInMagazine())
}

func TestEquipment_AmmoReserve(t *testing.T) {
	entity := entityWithProperties([]fakeProp{
		{
			propName: "m_pReserveAmmo.0000",
			value:    st.PropertyValue{},
			isNil:    true,
		},
		{
			propName: "m_iPrimaryReserveAmmoCount",
			value:    st.PropertyValue{Any: int32(60)},
			isNil:    false,
		},
	})
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entity,
	}}

	assert.Equal(t, 60, wep.AmmoReserve())
}

func TestEquipment_AmmoReserve_Grenade(t *testing.T) {
	entity := entityWithProperties([]fakeProp{
		{
			propName: "m_pReserveAmmo.0001",
			value:    st.PropertyValue{},
			isNil:    true,
		},
		{
			propName: "m_iPrimaryReserveAmmoCount",
			value:    st.PropertyValue{Any: int32(1)},
			isNil:    false,
		},
	})
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqFlash),
		Entity: entity,
	}}

	assert.Equal(t, 1, wep.AmmoReserve())
}

func TestEquipment_AmmoReserve_Grenade_OwnerNil(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqFlash),
	}}

	assert.Equal(t, 0, wep.AmmoReserve())
}

func TestEquipment_AmmoReserve_EntityNil(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqAK47),
	}}

	assert.Equal(t, 0, wep.AmmoReserve())
}

func TestEquipment_ZoomLevel(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entityWithProperty("m_zoomLevel", st.PropertyValue{Any: int32(2)}),
	}}

	assert.Equal(t, ZoomFull, wep.ZoomLevel())
}

func TestEquipment_ZoomLevel_EntityNil(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqAK47),
	}}

	assert.Equal(t, ZoomLevel(0), wep.ZoomLevel())
}

func TestEquipment_Not_Silenced(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqAK47),
		Entity: entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: false}),
	}}

	assert.Equal(t, false, wep.Silenced())
}

func TestEquipment_Silenced_On_Off(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqUSP),
		Entity: entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: true}),
	}}
	assert.Equal(t, true, wep.Silenced(), "Weapon should be silenced after the property value has been set to 1.")

	wep.state.Entity = entityWithProperty("m_bSilencerOn", st.PropertyValue{Any: false})
	assert.Equal(t, false, wep.Silenced(), "Weapon should not be silenced after the property value has been set to 0.")
}

func TestEquipment_Silenced_PropertyMissing(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type:   int(EqDefuseKit),
		Entity: entityWithProperties(nil),
	}}

	assert.False(t, wep.Silenced())
}

func TestEquipment_Silenced_EntityNil(t *testing.T) {
	wep := &Equipment{state: commonbridge.EquipmentState{
		Type: int(EqAK47),
	}}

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
