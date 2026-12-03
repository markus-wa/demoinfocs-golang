// Package commonbridge gives package demoinfocs (and common/commontest) the constructors of common types, write
// access to the parser state that package common keeps in unexported fields, e.g. of a Player, and read access to
// unexported lookups, e.g. a Player's active weapon ID.
// It also holds PawnWeaponIDs(), the pawn read both packages share.
//
// Package common sets the hooks in its init(). They take and return any because package common imports this
// package, so this package can't import it back. A demoInfo argument is the common.demoInfoProvider, it may be nil.
package commonbridge

import (
	"iter"
	"slices"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// NewPlayer returns a new *common.Player.
var NewPlayer func(demoInfo any) any

// NewEquipment returns a new *common.Equipment of the entity (nil for equipment that only exists in game events),
// with typ, the common.EquipmentType, and id, the common.UniqueID.
var NewEquipment func(demoInfo any, entity *st.Entity, typ int, id uint64) any

// NewGrenadeProjectile returns a new *common.GrenadeProjectile of the entity, with thrower, the *common.Player
// known when it's created (may be nil), and id, the common.UniqueID.
var NewGrenadeProjectile func(demoInfo any, entity *st.Entity, thrower any, id uint64) any

// NewInferno returns a new *common.Inferno of the entity, with thrower, the *common.Player (may be nil),
// and id, the common.UniqueID.
var NewInferno func(demoInfo any, entity *st.Entity, thrower any, id uint64) any

// NewHostage returns a new *common.Hostage of the entity.
var NewHostage func(demoInfo any, entity *st.Entity) any

// InitTeamStates initializes t and ct, *common.TeamState, as each other's opponents, with members, the
// func(common.Team) []*common.Player that returns a team's members (may be nil).
var InitTeamStates func(t, ct, members, demoInfo any)

// PlayerState is the parser state of a common.Player, for what no entity prop carries (reliably).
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

// Player returns the parser state of p, a *common.Player.
var Player func(p any) *PlayerState

// EquipmentState is the parser state of a common.Equipment.
type EquipmentState struct {
	Entity         *st.Entity // nil for equipment that only exists in game events
	Type           int        // the common.EquipmentType
	OriginalString string
	// Owner is the *common.Player whose pawn has the equipment in a weapon slot, Owner() while Entity is nil
	// (the weapon entity isn't created yet).
	Owner any
	// Projectile is the *common.GrenadeProjectile this is the WeaponInstance() of; Owner() is its Thrower().
	Projectile any
}

// Equipment returns the parser state of e, a *common.Equipment.
var Equipment func(e any) *EquipmentState

// GrenadeProjectileState is the parser state of a common.GrenadeProjectile.
type GrenadeProjectileState struct {
	WeaponInstance any // the thrown *common.Equipment
	Trajectory     any // the []common.TrajectoryEntry so far
	Thrower        any // the *common.Player last resolved from m_hThrower, Thrower() once it doesn't resolve
}

// GrenadeProjectile returns the parser state of g, a *common.GrenadeProjectile.
var GrenadeProjectile func(g any) *GrenadeProjectileState

// BombState is the parser state of a common.Bomb.
type BombState struct {
	C4           *st.Entity // CC4, nil if there's none
	PlantedC4    *st.Entity // CPlantedC4, nil if the bomb isn't planted
	LastPosition r3.Vector  // Bomb.Position() when the last of the entities was removed
	// Provider is the demoInfoProvider of package common that Bomb.Carrier() resolves the carrier with.
	Provider any
}

// Bomb returns the parser state of b, a *common.Bomb.
var Bomb func(b any) *BombState

// ActiveWeaponID returns the entity ID of the active weapon of p, a *common.Player, 0 if it has none.
var ActiveWeaponID func(p any) int

// ActingPawn returns the acting pawn of p, a *common.Player (see Player.actingPawn()), nil if it has none.
var ActingPawn func(p any) *st.Entity

// PawnWeaponIDs yields the entity IDs of the weapons in pawn's slots (m_hMyWeapons) in slot order, each once.
// It yields nothing for a nil pawn and doesn't allocate - a hook returning the iterator would (7 allocations per call),
// so it's a func here, called with ActingPawn().
func PawnWeaponIDs(pawn *st.Entity) iter.Seq[int] {
	return func(yield func(int) bool) {
		if pawn == nil {
			return
		}

		slots, _ := pawn.PropertyValue(constants.PlayerWeaponsProp)
		arr, _ := slots.Any.([]any)

		var (
			seen  [len(constants.PlayerWeaponSlotProps)]int
			nSeen int
		)

		for _, slot := range constants.PlayerWeaponSlotProps[:min(len(arr), len(constants.PlayerWeaponSlotProps))] {
			handle, ok := pawn.PropertyValue(slot)
			if !ok || handle.Any == nil {
				continue
			}

			id := int(handle.Handle() & constants.EntityHandleIndexMaskSource2)
			if id == constants.EntityHandleIndexMaskSource2 || slices.Contains(seen[:nSeen], id) {
				continue
			}

			seen[nSeen] = id
			nSeen++

			if !yield(id) {
				return
			}
		}
	}
}

// SetTeamStateEntity sets the CCSTeam entity of ts, a *common.TeamState.
var SetTeamStateEntity func(ts any, entity *st.Entity)
