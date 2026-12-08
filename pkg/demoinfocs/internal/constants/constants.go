// Package constants contains constants that are used internally across the demoinfocs library.
package constants

import "fmt"

// Various constants that are used internally.
const (
	EntityHandleSerialNumberBits = 10
	MaxEdictBitsSource2          = 14
	EntityHandleIndexMaskSource2 = (1 << MaxEdictBitsSource2) - 1
	EntityHandleBitsSource2      = MaxEdictBitsSource2 + EntityHandleSerialNumberBits
	InvalidEntityHandleSource2   = (1 << EntityHandleBitsSource2) - 1
)

// NetworkProtocolAnimGraph2 is the network protocol version (demo header patch version) of the CS2
// "AnimGraph 2" update (28/07/2025). Demos recorded since then network the player pawn velocity
// (m_vecVelocity.m_vec* properties); older demos declare these properties, but don't populate them on GOTV
// demos and only populate them correctly for the recording player on POV demos.
const NetworkProtocolAnimGraph2 = 14089

// PlayerWeaponsProp is the player pawn's array of weapon handles.
const PlayerWeaponsProp = "m_pWeaponServices.m_hMyWeapons"

// PlayerWeaponSlotProps are the property names of the elements of PlayerWeaponsProp, which has at most 64.
var PlayerWeaponSlotProps = func() (names [64]string) {
	for i := range names {
		names[i] = fmt.Sprintf("%s.%04d", PlayerWeaponsProp, i)
	}

	return names
}()

// PlayerWeaponPurchasesProp is the player pawn's array of the current match's purchases, one element per item
// definition index.
const PlayerWeaponPurchasesProp = "m_pActionTrackingServices.m_weaponPurchasesThisMatch.m_weaponPurchases"

// PlayerWeaponPurchaseProps are the property names of the elements of PlayerWeaponPurchasesProp.
// It has one element per purchasable item, fewer than 64.
var PlayerWeaponPurchaseProps = func() (names [64]struct{ ItemDefIndex, Count string }) {
	for i := range names {
		names[i].ItemDefIndex = fmt.Sprintf("%s.%04d.m_nItemDefIndex", PlayerWeaponPurchasesProp, i)
		names[i].Count = fmt.Sprintf("%s.%04d.m_nCount", PlayerWeaponPurchasesProp, i)
	}

	return names
}()
