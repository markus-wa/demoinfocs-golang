// Package csbridge gives package demoinfocs (and cs/cstest) the constructors of cs types, write
// access to the parser state that package cs keeps in unexported fields, e.g. of a Player, and read access to
// unexported lookups, e.g. a Player's active weapon ID.
// It also holds PawnWeaponIDs(), the pawn read both packages share.
//
// Package cs sets the hooks in its init(). They take and return any because package cs imports this
// package, so this package can't import it back. A demoInfo argument is the cs.demoInfoProvider, it may be nil.
// Use the typed cs* helpers of package demoinfocs instead of calling the hooks directly; only cs/cstest and the
// tests of package events, which can't import package demoinfocs, call them.
package csbridge

import (
	"iter"
	"slices"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// NewPlayer returns a new *cs.Player.
var NewPlayer func(demoInfo any) any

// NewEquipment returns a new *cs.Equipment of the entity (nil for equipment that only exists in game events),
// with typ, the cs.EquipmentType, and id, the cs.UniqueID.
var NewEquipment func(demoInfo any, entity *st.Entity, typ int, id uint64) any

// NewGrenadeProjectile returns a new *cs.GrenadeProjectile of the entity, with thrower, the *cs.Player
// known when it's created (may be nil), and id, the cs.UniqueID.
var NewGrenadeProjectile func(demoInfo any, entity *st.Entity, thrower any, id uint64) any

// NewInferno returns a new *cs.Inferno of the entity, with thrower, the *cs.Player (may be nil),
// and id, the cs.UniqueID.
var NewInferno func(demoInfo any, entity *st.Entity, thrower any, id uint64) any

// NewHostage returns a new *cs.Hostage of the entity.
var NewHostage func(demoInfo any, entity *st.Entity) any

// InitTeamStates initializes t and ct, *cs.TeamState, as each other's opponents, with members, the
// func(cs.Team) []*cs.Player that returns a team's members (may be nil).
var InitTeamStates func(t, ct, members, demoInfo any)

// PlayerState is the parser state of a cs.Player, for what no entity prop carries (reliably).
type PlayerState struct {
	Entity              *st.Entity // the player controller, nil once a different person took it over in place
	EntityID            int        // the controller's entity ID, kept when Entity is nil
	UserID              int
	Name                string // the controller's m_iszPlayerName, a provisional name or "unknown"
	SteamID64           uint64 // the controller's m_steamID, never changes
	IsUnknown           bool
	FlashTick           int // in-game tick at which the player was last flashed
	ButtonsPressedState uint64
	// ConnectDispatched is set when PlayerConnect / BotConnect is dispatched for the player and cleared when it
	// disconnects. Player.IsConnected() reads the controller instead.
	ConnectDispatched bool
}

// Player returns the parser state of p, a *cs.Player.
var Player func(p any) *PlayerState

// EquipmentState is the parser state of a cs.Equipment.
type EquipmentState struct {
	Entity         *st.Entity // nil for equipment that only exists in game events
	Type           int        // the cs.EquipmentType
	OriginalString string
	// Owner is the *cs.Player whose pawn has the equipment in a weapon slot, Owner() while Entity is nil
	// (the weapon entity isn't created yet).
	Owner any
	// Projectile is the *cs.GrenadeProjectile this is the WeaponInstance() of; Owner() is its Thrower().
	Projectile any
}

// Equipment returns the parser state of e, a *cs.Equipment.
var Equipment func(e any) *EquipmentState

// GrenadeProjectileState is the parser state of a cs.GrenadeProjectile.
type GrenadeProjectileState struct {
	WeaponInstance any // the thrown *cs.Equipment
	Trajectory     any // the []cs.TrajectoryEntry so far
	Thrower        any // the *cs.Player last resolved from m_hThrower, Thrower() once it doesn't resolve
}

// GrenadeProjectile returns the parser state of g, a *cs.GrenadeProjectile.
var GrenadeProjectile func(g any) *GrenadeProjectileState

// BombState is the parser state of a cs.Bomb.
type BombState struct {
	C4           *st.Entity // CC4, nil if there's none
	PlantedC4    *st.Entity // CPlantedC4, nil if the bomb isn't planted
	LastPosition r3.Vector  // Bomb.Position() when the last of the entities was removed
	// Provider is the demoInfoProvider of package cs that Bomb.Carrier() resolves the carrier with.
	Provider any
}

// Bomb returns the parser state of b, a *cs.Bomb.
var Bomb func(b any) *BombState

// ActiveWeaponID returns the entity ID of the active weapon of p, a *cs.Player, 0 if it has none.
var ActiveWeaponID func(p any) int

// ActingPawn returns the acting pawn of p, a *cs.Player (see Player.actingPawn()), nil if it has none.
var ActingPawn func(p any) *st.Entity

// MaxPawnWeapons is the most weapons PawnWeaponIDs() yields.
const MaxPawnWeapons = len(constants.PlayerWeaponSlotProps)

// PawnWeaponIDs yields the entity IDs of the weapons in pawn's slots (m_hMyWeapons) in slot order, each once.
// It yields nothing for a nil pawn and doesn't allocate - a hook returning the iterator would (7 allocations per call),
// so it's a func here, called with ActingPawn().
func PawnWeaponIDs(pawn *st.Entity) iter.Seq[int] {
	return func(yield func(int) bool) {
		if pawn == nil {
			return
		}

		slots := stbridge.ArrayElements(pawn, constants.PlayerWeaponsProp)
		slots = slots[:min(len(slots), MaxPawnWeapons)]

		for i, slot := range slots {
			id, ok := weaponID(slot)
			if !ok || slices.ContainsFunc(slots[:i], func(prev any) bool {
				prevID, ok := weaponID(prev)

				return ok && prevID == id
			}) {
				continue
			}

			if !yield(id) {
				return
			}
		}
	}
}

// weaponID returns the entity ID of the weapon in slot, an element of constants.PlayerWeaponsProp.
func weaponID(slot any) (int, bool) {
	if slot == nil {
		return 0, false
	}

	id := st.PropertyValue{Any: slot}.Handle().EntityID()

	return id, id >= 0 && id != constants.InvalidEntityIndexSource2
}

// SetTeamStateEntity sets the CCSTeam entity of ts, a *cs.TeamState.
var SetTeamStateEntity func(ts any, entity *st.Entity)
