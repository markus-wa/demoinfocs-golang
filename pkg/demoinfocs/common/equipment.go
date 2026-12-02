package common

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=EquipmentClass -trimprefix=EqClass

// EquipmentClass is the type for the various EqClassXYZ constants.
type EquipmentClass int

// EquipmentClass constants give information about the type of an equipment (SMG, Rifle, Grenade etc.).
//
// Note: (EquipmentType+99) / 100 = EquipmentClass
const (
	EqClassUnknown   EquipmentClass = 0
	EqClassPistols   EquipmentClass = 1
	EqClassSMG       EquipmentClass = 2
	EqClassHeavy     EquipmentClass = 3
	EqClassRifle     EquipmentClass = 4
	EqClassEquipment EquipmentClass = 5
	EqClassGrenade   EquipmentClass = 6
)

// EquipmentType is the type for the various EqXYZ constants.
type EquipmentType int

// Class returns the class of the equipment.
// E.g. pistol, smg, heavy etc.
func (e EquipmentType) Class() EquipmentClass {
	const classDenominator = 100

	return EquipmentClass((int(e) + classDenominator - 1) / classDenominator)
}

// String returns a human readable name for the equipment.
// E.g. 'AK-47', 'UMP-45', 'Smoke Grenade' etc.
func (e EquipmentType) String() string {
	return eqElementToName[e]
}

// EquipmentType constants give information about what weapon a player has equipped.
const (
	EqUnknown EquipmentType = 0

	// Pistols

	EqP2000        EquipmentType = 1
	EqGlock        EquipmentType = 2
	EqP250         EquipmentType = 3
	EqDeagle       EquipmentType = 4
	EqFiveSeven    EquipmentType = 5
	EqDualBerettas EquipmentType = 6
	EqTec9         EquipmentType = 7
	EqCZ           EquipmentType = 8
	EqUSP          EquipmentType = 9
	EqRevolver     EquipmentType = 10

	// SMGs

	EqMP7   EquipmentType = 101
	EqMP9   EquipmentType = 102
	EqBizon EquipmentType = 103
	EqMac10 EquipmentType = 104
	EqUMP   EquipmentType = 105
	EqP90   EquipmentType = 106
	EqMP5   EquipmentType = 107

	// Heavy

	EqSawedOff EquipmentType = 201
	EqNova     EquipmentType = 202
	EqMag7     EquipmentType = 203 // You should consider using EqSwag7 instead
	EqSwag7    EquipmentType = 203
	EqXM1014   EquipmentType = 204
	EqM249     EquipmentType = 205
	EqNegev    EquipmentType = 206

	// Rifles

	EqGalil  EquipmentType = 301
	EqFamas  EquipmentType = 302
	EqAK47   EquipmentType = 303
	EqM4A4   EquipmentType = 304
	EqM4A1   EquipmentType = 305
	EqScout  EquipmentType = 306
	EqSSG08  EquipmentType = 306
	EqSG556  EquipmentType = 307
	EqSG553  EquipmentType = 307
	EqAUG    EquipmentType = 308
	EqAWP    EquipmentType = 309
	EqScar20 EquipmentType = 310
	EqG3SG1  EquipmentType = 311

	// Equipment

	EqZeus                     EquipmentType = 401
	EqKevlar                   EquipmentType = 402
	EqHelmet                   EquipmentType = 403
	EqBomb                     EquipmentType = 404
	EqKnife                    EquipmentType = 405
	EqDefuseKit                EquipmentType = 406
	EqWorld                    EquipmentType = 407
	EqZoneRepulsor             EquipmentType = 408
	EqShield                   EquipmentType = 409
	EqHeavyAssaultSuit         EquipmentType = 410
	EqNightVision              EquipmentType = 411
	EqHealthShot               EquipmentType = 412
	EqTacticalAwarenessGrenade EquipmentType = 413
	EqFists                    EquipmentType = 414
	EqBreachCharge             EquipmentType = 415
	EqTablet                   EquipmentType = 416
	EqAxe                      EquipmentType = 417
	EqHammer                   EquipmentType = 418
	EqWrench                   EquipmentType = 419
	EqSnowball                 EquipmentType = 420
	EqBumpMine                 EquipmentType = 421

	// Grenades

	EqDecoy      EquipmentType = 501
	EqMolotov    EquipmentType = 502
	EqIncendiary EquipmentType = 503
	EqFlash      EquipmentType = 504
	EqSmoke      EquipmentType = 505
	EqHE         EquipmentType = 506
)

var eqNameToWeapon map[string]EquipmentType

// eqNamesBySpecificity contains the keys of eqNameToWeapon, longest (most specific) first, ties by name.
// Used by MapEquipment's prefix / suffix fallback so the result doesn't depend on map iteration order.
var eqNamesBySpecificity []string

var eqElementToName map[EquipmentType]string

func init() {
	initEqNameToWeapon()
	initEqElementToName()
}

//nolint:funlen
func initEqNameToWeapon() {
	eqNameToWeapon = make(map[string]EquipmentType)

	eqNameToWeapon["ak47"] = EqAK47
	eqNameToWeapon["aug"] = EqAUG
	eqNameToWeapon["awp"] = EqAWP
	eqNameToWeapon["bizon"] = EqBizon
	eqNameToWeapon["c4"] = EqBomb
	eqNameToWeapon["planted_c4"] = EqBomb
	eqNameToWeapon["deagle"] = EqDeagle
	eqNameToWeapon["decoy"] = EqDecoy
	eqNameToWeapon["decoygrenade"] = EqDecoy
	eqNameToWeapon["decoyprojectile"] = EqDecoy
	eqNameToWeapon["decoy_projectile"] = EqDecoy
	eqNameToWeapon["elite"] = EqDualBerettas
	eqNameToWeapon["famas"] = EqFamas
	eqNameToWeapon["fiveseven"] = EqFiveSeven
	eqNameToWeapon["flashbang"] = EqFlash
	eqNameToWeapon["g3sg1"] = EqG3SG1
	eqNameToWeapon["galil"] = EqGalil
	eqNameToWeapon["galilar"] = EqGalil
	eqNameToWeapon["glock"] = EqGlock
	eqNameToWeapon["hegrenade"] = EqHE
	eqNameToWeapon["hkp2000"] = EqP2000
	eqNameToWeapon["incgrenade"] = EqIncendiary
	eqNameToWeapon["incendiarygrenade"] = EqIncendiary
	eqNameToWeapon["inferno"] = EqIncendiary
	eqNameToWeapon["m249"] = EqM249
	eqNameToWeapon["m4a1"] = EqM4A4
	eqNameToWeapon["mac10"] = EqMac10
	eqNameToWeapon["mag7"] = EqSwag7
	eqNameToWeapon["molotov"] = EqMolotov
	eqNameToWeapon["molotovgrenade"] = EqMolotov
	eqNameToWeapon["molotovprojectile"] = EqMolotov
	eqNameToWeapon["molotov_projectile"] = EqMolotov
	eqNameToWeapon["mp7"] = EqMP7
	eqNameToWeapon["mp5sd"] = EqMP5
	eqNameToWeapon["mp9"] = EqMP9
	eqNameToWeapon["negev"] = EqNegev
	eqNameToWeapon["nova"] = EqNova
	eqNameToWeapon["p250"] = EqP250
	eqNameToWeapon["p90"] = EqP90
	eqNameToWeapon["sawedoff"] = EqSawedOff
	eqNameToWeapon["scar20"] = EqScar20
	eqNameToWeapon["sg556"] = EqSG556
	eqNameToWeapon["smokegrenade"] = EqSmoke
	eqNameToWeapon["smokegrenadeprojectile"] = EqSmoke
	eqNameToWeapon["smokegrenade_projectile"] = EqSmoke
	eqNameToWeapon["ssg08"] = EqScout
	eqNameToWeapon["taser"] = EqZeus
	eqNameToWeapon["tec9"] = EqTec9
	eqNameToWeapon["ump45"] = EqUMP
	eqNameToWeapon["xm1014"] = EqXM1014
	eqNameToWeapon["m4a1_silencer"] = EqM4A1
	eqNameToWeapon["m4a1_silencer_off"] = EqM4A1
	eqNameToWeapon["cz75a"] = EqCZ
	eqNameToWeapon["usp"] = EqUSP
	eqNameToWeapon["usp_silencer"] = EqUSP
	eqNameToWeapon["usp_silencer_off"] = EqUSP
	eqNameToWeapon["world"] = EqWorld
	eqNameToWeapon["inferno"] = EqIncendiary
	eqNameToWeapon["revolver"] = EqRevolver
	eqNameToWeapon["vest"] = EqKevlar
	eqNameToWeapon["vesthelm"] = EqHelmet
	eqNameToWeapon["defuser"] = EqDefuseKit

	// These don't exist and / or used to crash the game with the give command
	eqNameToWeapon["scar17"] = EqUnknown
	eqNameToWeapon["sensorgrenade"] = EqUnknown
	eqNameToWeapon["mp5navy"] = EqUnknown
	eqNameToWeapon["p228"] = EqUnknown
	eqNameToWeapon["scout"] = EqUnknown
	eqNameToWeapon["sg550"] = EqUnknown
	eqNameToWeapon["sg552"] = EqUnknown // This one still crashes the game :)
	eqNameToWeapon["tmp"] = EqUnknown
	eqNameToWeapon["worldspawn"] = EqWorld

	eqNamesBySpecificity = slices.SortedFunc(maps.Keys(eqNameToWeapon), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
}

//nolint:funlen
func initEqElementToName() {
	eqElementToName = make(map[EquipmentType]string)
	eqElementToName[EqAK47] = "AK-47"
	eqElementToName[EqAUG] = "AUG"
	eqElementToName[EqAWP] = "AWP"
	eqElementToName[EqBizon] = "PP-Bizon"
	eqElementToName[EqBomb] = "C4"
	eqElementToName[EqDeagle] = "Desert Eagle"
	eqElementToName[EqDecoy] = "Decoy Grenade"
	eqElementToName[EqDualBerettas] = "Dual Berettas"
	eqElementToName[EqFamas] = "FAMAS"
	eqElementToName[EqFiveSeven] = "Five-SeveN"
	eqElementToName[EqFlash] = "Flashbang"
	eqElementToName[EqG3SG1] = "G3SG1"
	eqElementToName[EqGalil] = "Galil AR"
	eqElementToName[EqGlock] = "Glock-18"
	eqElementToName[EqHE] = "HE Grenade"
	eqElementToName[EqP2000] = "P2000"
	eqElementToName[EqIncendiary] = "Incendiary Grenade"
	eqElementToName[EqM249] = "M249"
	eqElementToName[EqM4A4] = "M4A4"
	eqElementToName[EqMac10] = "MAC-10"
	eqElementToName[EqSwag7] = "MAG-7"
	eqElementToName[EqMolotov] = "Molotov"
	eqElementToName[EqMP7] = "MP7"
	eqElementToName[EqMP5] = "MP5-SD"
	eqElementToName[EqMP9] = "MP9"
	eqElementToName[EqNegev] = "Negev"
	eqElementToName[EqNova] = "Nova"
	eqElementToName[EqP250] = "P250"
	eqElementToName[EqP90] = "P90"
	eqElementToName[EqSawedOff] = "Sawed-Off"
	eqElementToName[EqScar20] = "SCAR-20"
	eqElementToName[EqSG553] = "SG 553"
	eqElementToName[EqSmoke] = "Smoke Grenade"
	eqElementToName[EqScout] = "SSG 08"
	eqElementToName[EqZeus] = "Zeus x27"
	eqElementToName[EqTec9] = "Tec-9"
	eqElementToName[EqUMP] = "UMP-45"
	eqElementToName[EqXM1014] = "XM1014"
	eqElementToName[EqM4A1] = "M4A1"
	eqElementToName[EqCZ] = "CZ75 Auto"
	eqElementToName[EqUSP] = "USP-S"
	eqElementToName[EqWorld] = "World"
	eqElementToName[EqRevolver] = "R8 Revolver"
	eqElementToName[EqKevlar] = "Kevlar Vest"
	eqElementToName[EqHelmet] = "Kevlar + Helmet"
	eqElementToName[EqDefuseKit] = "Defuse Kit"
	eqElementToName[EqKnife] = "Knife"
	eqElementToName[EqZoneRepulsor] = "Repulsor Device"
	eqElementToName[EqShield] = "Ballistic Shield"
	eqElementToName[EqHeavyAssaultSuit] = "Heavy Assault Suit"
	eqElementToName[EqNightVision] = "Night Vision Goggles"
	eqElementToName[EqHealthShot] = "Medi-Shot"
	eqElementToName[EqTacticalAwarenessGrenade] = "Tactical Awareness Grenade"
	eqElementToName[EqFists] = "Bare Hands"
	eqElementToName[EqBreachCharge] = "Breach Charge"
	eqElementToName[EqTablet] = "Tablet"
	eqElementToName[EqAxe] = "Axe"
	eqElementToName[EqHammer] = "Hammer"
	eqElementToName[EqWrench] = "Wrench"
	eqElementToName[EqSnowball] = "Snowball"
	eqElementToName[EqBumpMine] = "Bump Mine"
	eqElementToName[EqUnknown] = "UNKNOWN"
}

const weaponPrefix = "weapon_"

// MapEquipment creates an EquipmentType from the name of the weapon / equipment.
// Names that aren't known exactly are mapped by the longest known name they start or end with.
// Returns EqUnknown if no mapping can be found.
func MapEquipment(eqName string) EquipmentType {
	eqName = strings.TrimPrefix(eqName, weaponPrefix)

	// If the eqName isn't known it will be EqUnknown as that is the default value for EquipmentType
	var wep EquipmentType

	switch {
	case strings.Contains(eqName, "knife") || strings.Contains(eqName, "bayonet"):
		wep = EqKnife
	case strings.HasPrefix(eqName, "m4a1_silencer"):
		wep = EqM4A1
	case strings.HasPrefix(eqName, "vesthelm"):
		wep = EqHelmet
	default:
		if exact, ok := eqNameToWeapon[eqName]; ok {
			return exact
		}

		for _, name := range eqNamesBySpecificity {
			if strings.HasPrefix(eqName, name) || strings.HasSuffix(eqName, name) {
				wep = eqNameToWeapon[name]

				break
			}
		}
	}

	return wep
}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=ZoomLevel -trimprefix=Zoom

// ZoomLevel contains how far a player is zoomed in.
type ZoomLevel int

// All currently known zoom levels.
const (
	ZoomNone ZoomLevel = 0
	ZoomHalf ZoomLevel = 1
	ZoomFull ZoomLevel = 2
)

// Equipment is a weapon / piece of equipment belonging to a player.
// This also includes the skin and some additional data.
type Equipment struct {
	state            commonbridge.EquipmentState // parser state, set by package demoinfocs
	demoInfoProvider demoInfoProvider
	uniqueID         UniqueID
}

// Type returns the type of weapon which the equipment instantiates.
func (e *Equipment) Type() EquipmentType {
	return EquipmentType(e.state.Type)
}

// Entity returns the game entity instance, nil for equipment that only exists in game events.
//
// For the WeaponInstance() of a thrown grenade this may be an entity that was just
// destroyed: CS2 may remove the weapon from the thrower's inventory, and destroy its
// entity, in the packet that creates the projectile entity, before the projectile is created.
func (e *Equipment) Entity() *st.Entity {
	return e.state.Entity
}

// OriginalString returns the original string of the weapon / equipment.
// E.g. the raw weapon name as provided by game events like 'knife_karambit' or 'ak47'.
// For entity-bound equipment that hasn't been seen in a game event it's empty.
// Use MapKnifeType() to resolve knife details from the raw name, or, if the
// equipment is entity-bound, map the item definition index
// (m_iItemDefinitionIndex) via KnifeTypeByItemIndex().
func (e *Equipment) OriginalString() string {
	return e.state.OriginalString
}

// Owner returns the player carrying the equipment, not necessarily the buyer.
// If the carrier is a bot that a human player has taken over, it's the human player.
// For the WeaponInstance() of a grenade projectile it's the projectile's Thrower(), if known.
// Without entity it's the player whose weapon slot holds the equipment, if any.
//
// It's read from the entity (m_hOwnerEntity), so it keeps the last owner while the entity is out of the snapshot
// (left the PVS without being deleted, see st.Entity.InPVS()) and after the entity was destroyed.
func (e *Equipment) Owner() *Player {
	if proj, ok := e.state.Projectile.(*GrenadeProjectile); ok {
		if thrower := proj.Thrower(); thrower != nil {
			return thrower
		}
	}

	if e.state.Entity == nil {
		owner, _ := e.state.Owner.(*Player)

		return owner
	}

	return playerByHandleProp(e.state.Entity, "m_hOwnerEntity", func(pawnHandle uint64) *Player {
		// the pawn's controller is the human player while they control a bot
		pawn := e.demoInfoProvider.FindEntityByHandle(pawnHandle)
		if controller := playerByHandleProp(pawn, "m_hController", e.demoInfoProvider.FindPlayerByControllerHandle); controller != nil {
			return controller
		}

		// the pawn may have lost its controller (e.g. after a disconnect) while the player still references it
		return e.demoInfoProvider.FindPlayerByPawnHandle(pawnHandle)
	})
}

// String returns a human readable name for the equipment.
// E.g. 'AK-47', 'UMP-45', 'Smoke Grenade' etc.
func (e *Equipment) String() string {
	return e.Type().String()
}

// Class returns the class of the equipment.
// E.g. pistol, smg, heavy etc.
func (e *Equipment) Class() EquipmentClass {
	return e.Type().Class()
}

// UniqueID returns the unique id of the equipment element, see [UniqueID] for its guarantees.
//
// For grenades, UniqueID identifies the weapon entity (the inventory item), not an individual throw:
// several grenades thrown from the same inventory slot (e.g. two flashbangs)
// can share the same UniqueID.
// To track individual grenades use GrenadeProjectile.UniqueID() instead, e.g. via GrenadeEventBase.Projectile,
// GrenadeProjectileThrow.Projectile and GrenadeProjectileDestroy.Projectile.
func (e *Equipment) UniqueID() UniqueID {
	return e.uniqueID
}

// AmmoInMagazine returns the ammo left in the magazine.
// Returns 1 for grenades and equipments (Knife, C4...).
func (e *Equipment) AmmoInMagazine() int {
	switch {
	case e.Class() == EqClassGrenade || e.Class() == EqClassEquipment:
		return 1
	case e.state.Entity == nil:
		return 0
	default:
		ammo, ok := e.state.Entity.PropertyValue("m_iClip1")
		if !ok {
			return -1
		}

		// the field decoder already removes the +1 offset Valve encodes m_iClip1 with
		return int(ammo.Uint32())
	}
}

// AmmoType returns the weapon's ammo type, mostly (only?) relevant for grenades.
// Works with Source 1 demos only, it's always 0 with Source 2 demos.
// It looks like the prop is not present with Source 2 and we don't need it anymore to retrieve the ammo reserve as
// there is a new dedicated prop "m_pReserveAmmo".
func (e *Equipment) AmmoType() int {
	if e.state.Entity == nil {
		return 0
	}

	value, ok := e.state.Entity.PropertyValue("LocalWeaponData.m_iPrimaryAmmoType")
	if !ok {
		return 0
	}

	return value.Int()
}

// ZoomLevel returns how far the player has zoomed in on the weapon.
// Only weapons with scopes have a valid zoom level.
func (e *Equipment) ZoomLevel() ZoomLevel {
	if e.state.Entity == nil {
		return 0
	}

	value, ok := e.state.Entity.PropertyValue("m_zoomLevel")
	if !ok {
		return 0
	}

	return ZoomLevel(value.Int())
}

// AmmoReserve returns the reserve ammo available for reloading.
// Returns CWeaponCSBase.m_iPrimaryReserveAmmoCount for most weapons and 'Owner.AmmoLeft[AmmoType] - 1' for grenades.
// Use AmmoInMagazine() + AmmoReserve() to quickly get the amount of grenades a player owns.
//
// Note: the unit is era-dependent. The March 2026 CS2 reload patch
// (https://steamcommunity.com/games/CSGO/announcements/detail/532126482488623354) changed reserve
// ammo to reserve magazines, so on post-patch demos this is a magazine count (e.g. AK-47 = 3,
// MP9 = 2) rather than a round count; pre-patch demos still report rounds. The value itself is
// correct for both - only the interpretation differs by demo era.
func (e *Equipment) AmmoReserve() int {
	if e.state.Entity == nil {
		return 0
	}

	prop := e.state.Entity.Property("m_pReserveAmmo.0000")
	if prop != nil && prop.Value().Any != nil {
		return prop.Value().Int()
	}

	if e.Class() == EqClassEquipment {
		return 0
	}

	// if the property doesn't exist we return 0 by default
	val, _ := e.state.Entity.PropertyValue("m_iPrimaryReserveAmmoCount")

	return val.Int()
}

// RecoilIndex returns the weapon's recoil index
func (e *Equipment) RecoilIndex() float32 {
	if e.state.Entity == nil {
		return 0
	}

	// if the property doesn't exist we return 0 by default
	val, _ := e.state.Entity.PropertyValue("m_flRecoilIndex")

	return val.Float()
}

// Silenced returns true if weapon is silenced.
func (e *Equipment) Silenced() bool {
	// If entity is nil returns false.
	if e.state.Entity == nil {
		return false
	}

	// Entities whose class does not declare m_bSilencerOn (e.g. equipment items) get a nil property.
	prop := e.state.Entity.Property("m_bSilencerOn")
	if prop == nil {
		return false
	}

	return prop.Value().Bool()
}

// NewEquipment creates a new Equipment of the entity (nil for equipment that only exists in game events)
// and sets the UniqueID.
//
// The id must come from the creating Parser's unique-id source so that it is unique within that
// parse and reproducible across parses of the same demo.
//
// For tests and mocks; parser wiring is internal and not covered by API stability guarantees.
func NewEquipment(demoInfoProvider demoInfoProvider, entity *st.Entity, wep EquipmentType, id UniqueID) *Equipment {
	return &Equipment{
		state:            commonbridge.EquipmentState{Entity: entity, Type: int(wep)},
		demoInfoProvider: demoInfoProvider,
		uniqueID:         id,
	}
}

var equipmentToAlternative = map[EquipmentType]EquipmentType{
	EqP2000:     EqUSP,
	EqP250:      EqCZ, // for old demos where the CZ was the alternative for the P250
	EqFiveSeven: EqCZ,
	EqTec9:      EqCZ,
	EqDeagle:    EqRevolver,
	EqMP7:       EqMP5,
	EqM4A4:      EqM4A1,
}

// EquipmentAlternative returns the EquipmentType of the alternatively equippable weapon.
// E.g. returns EquipmentAlternative(EqP2000) returns EqUSP.
// Only works one way (default-to-alternative) as the Five-Seven and Tec-9 both map to the CZ-75.
func EquipmentAlternative(eq EquipmentType) EquipmentType {
	return equipmentToAlternative[eq]
}

// EquipmentTypeByItemIndex returns the EquipmentType of an item definition index (m_iItemDefinitionIndex).
// Returns false as second value if the index is unknown.
// Indexes are available in the game file located at 'scripts/items/items_game.txt'.
func EquipmentTypeByItemIndex(i uint64) (EquipmentType, bool) {
	eq, ok := equipmentIndexMapping[i]

	return eq, ok
}

var equipmentIndexMapping = map[uint64]EquipmentType{
	1:   EqDeagle,                   // weapon_deagle
	2:   EqDualBerettas,             // weapon_elite
	3:   EqFiveSeven,                // weapon_fiveseven
	4:   EqGlock,                    // weapon_glock
	7:   EqAK47,                     // weapon_ak47
	8:   EqAUG,                      // weapon_aug
	9:   EqAWP,                      // weapon_awp
	10:  EqFamas,                    // weapon_famas
	11:  EqG3SG1,                    // weapon_g3sg1
	13:  EqGalil,                    // weapon_galilar
	14:  EqM249,                     // weapon_m249
	16:  EqM4A4,                     // weapon_m4a1
	17:  EqMac10,                    // weapon_mac10
	19:  EqP90,                      // weapon_p90
	20:  EqZoneRepulsor,             // weapon_zone_repulsor
	23:  EqMP5,                      // weapon_mp5sd
	24:  EqUMP,                      // weapon_ump45
	25:  EqXM1014,                   // weapon_xm1014
	26:  EqBizon,                    // weapon_bizon
	27:  EqMag7,                     // weapon_mag7
	28:  EqNegev,                    // weapon_negev
	29:  EqSawedOff,                 // weapon_sawedoff
	30:  EqTec9,                     // weapon_tec9
	31:  EqZeus,                     // weapon_taser
	32:  EqP2000,                    // weapon_hkp2000
	33:  EqMP7,                      // weapon_mp7
	34:  EqMP9,                      // weapon_mp9
	35:  EqNova,                     // weapon_nova
	36:  EqP250,                     // weapon_p250
	37:  EqShield,                   // weapon_shield
	38:  EqScar20,                   // weapon_scar20
	39:  EqSG556,                    // weapon_sg556
	40:  EqSSG08,                    // weapon_ssg08
	41:  EqKnife,                    // weapon_knifegg
	42:  EqKnife,                    // weapon_knife
	43:  EqFlash,                    // weapon_flashbang
	44:  EqHE,                       // weapon_hegrenade
	45:  EqSmoke,                    // weapon_smokegrenade
	46:  EqMolotov,                  // weapon_molotov
	47:  EqDecoy,                    // weapon_decoy
	48:  EqIncendiary,               // weapon_incgrenade
	49:  EqBomb,                     // weapon_c4
	50:  EqKevlar,                   // item_kevlar
	51:  EqHelmet,                   // item_assaultsuit
	52:  EqHeavyAssaultSuit,         // item_heavyassaultsuit
	54:  EqNightVision,              // item_nvg
	55:  EqDefuseKit,                // item_defuser
	56:  EqDefuseKit,                // item_cutters https://developer.valvesoftware.com/wiki/Item_cutters
	57:  EqHealthShot,               // weapon_healthshot (Medi-Shot)
	59:  EqKnife,                    // weapon_knife_t
	60:  EqM4A1,                     // weapon_m4a1_silencer
	61:  EqUSP,                      // weapon_usp_silencer
	63:  EqCZ,                       // weapon_cz75a
	64:  EqRevolver,                 // weapon_revolver
	68:  EqTacticalAwarenessGrenade, // weapon_tagrenade
	69:  EqFists,                    // weapon_fists
	70:  EqBreachCharge,             // weapon_breachcharge
	72:  EqTablet,                   // weapon_tablet
	74:  EqFists,                    // weapon_melee
	75:  EqAxe,                      // weapon_axe
	76:  EqHammer,                   // weapon_hammer
	78:  EqWrench,                   // weapon_spanner
	80:  EqKnife,                    // weapon_knife_ghost
	81:  EqBomb,                     // weapon_firebomb
	82:  EqDecoy,                    // weapon_diversion
	83:  EqHE,                       // weapon_frag_grenade
	84:  EqSnowball,                 // weapon_snowball
	85:  EqBumpMine,                 // weapon_bumpmine
	500: EqKnife,                    // weapon_bayonet
	503: EqKnife,                    // weapon_knife_css
	505: EqKnife,                    // weapon_knife_flip
	506: EqKnife,                    // weapon_knife_gut
	507: EqKnife,                    // weapon_knife_karambit
	508: EqKnife,                    // weapon_knife_m9_bayonet
	509: EqKnife,                    // weapon_knife_tactical
	512: EqKnife,                    // weapon_knife_falchion
	514: EqKnife,                    // weapon_knife_survival_bowie
	515: EqKnife,                    // weapon_knife_butterfly
	516: EqKnife,                    // weapon_knife_push
	517: EqKnife,                    // weapon_knife_cord
	518: EqKnife,                    // weapon_knife_canis
	519: EqKnife,                    // weapon_knife_ursus
	520: EqKnife,                    // weapon_knife_gypsy_jackknife
	521: EqKnife,                    // weapon_knife_outdoor
	522: EqKnife,                    // weapon_knife_stiletto
	523: EqKnife,                    // weapon_knife_widowmaker
	525: EqKnife,                    // weapon_knife_skeleton
	526: EqKnife,                    // weapon_knife_kukri
}
