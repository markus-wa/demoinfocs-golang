package demoinfocs

import (
	"cmp"
	"errors"
	"iter"
	"slices"
	"strconv"
	"time"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// GameState contains all game-state relevant information, such as players, teams, scores, grenades and entities.
//
// It is obtained via Parser.GameState() and is updated in place while the demo is parsed,
// so it always reflects the state at the parser's current position. The zero value is not usable.
// It must not be modified by users and is not safe for concurrent use with parsing.
type GameState struct {
	ingameTick                   int
	tState                       cs.TeamState
	ctState                      cs.TeamState
	playersByUserID              map[int]*cs.Player    // Maps user-IDs to players
	playersByEntityID            map[int]*cs.Player    // Maps entity-IDs to players
	sortedPlayers                sortedPlayers         // playersByUserID as last sorted, see Participants.sorted()
	playersBySteamID32           map[uint32]*cs.Player // Maps 32-bit-steam-IDs to players
	playerControllerEntities     map[int]*st.Entity
	grenadeProjectiles           map[int]*cs.GrenadeProjectile // Maps entity-IDs to active nade-projectiles. That's grenades that have been thrown, but have not yet detonated.
	infernos                     map[int]*cs.Inferno           // Maps entity-IDs to active infernos.
	infernoFireStates            map[int]*infernoFireState     // Maps inferno entity-IDs to their burning state, for InfernoFireOut.
	infernoProjectiles           map[int]*cs.GrenadeProjectile // Maps inferno entity-IDs to the molotov/incendiary projectile that spawned them, see linkInfernoProjectile.
	pendingInfernoLinks          []pendingInfernoLink          // Fire-grenade projectiles destroyed / infernos created that are still waiting for their counterpart. Entries from earlier frames are pruned on the next link attempt.
	weapons                      map[int]*cs.Equipment         // Maps entity IDs to weapons. Used to remember what a weapon is (p250 / cz etc.)
	hostages                     map[int]*cs.Hostage           // Maps entity-IDs to hostages.
	entities                     map[int]*st.Entity            // Maps entity IDs to entities
	entitiesByID                 []*st.Entity                  // entities by ID up to the highest one below maxDenseEntityID, see entity()
	entitiesVersion              uint64                        // counts the changes of entities, see setEntity() and deleteEntity()
	bomb                         cs.Bomb
	totalRoundsPlayed            int
	gamePhase                    cs.GamePhase
	isWarmupPeriod               bool
	isFreezetime                 bool
	isMatchStarted               bool
	overtimeCount                int
	lastFlash                    lastFlash                                           // Information about the last flash that exploded, used to find the attacker and projectile for player_blind events
	currentDefuser               *cs.Player                                          // Player currently defusing the bomb, if any
	currentPlanter               *cs.Player                                          // Player currently planting the bomb, if any
	thrownGrenades               map[*cs.Player]map[cs.EquipmentType][]*cs.Equipment // Information about every player's thrown grenades (from the moment they are thrown to the moment their effect is ended)
	pendingGrenadeThrows         map[pendingThrowKey]pendingThrow                    // Grenade weapons about to be thrown per pawn & type, see primeGrenadeThrow
	lastKnownGrenadeWeapons      map[*cs.Player]map[cs.EquipmentType]*cs.Equipment   // Last-known grenade weapon per player & type, see updateLastKnownGrenadeWeapons
	refundWatches                map[*st.Entity][]refundWatch                        // Maps player controllers to the weapons whose refund their money may reveal, see watchForRefund
	inventoriesChanged           bool                                                // Whether lastKnownGrenadeWeapons may be outdated, see markInventoriesChanged
	activeGrenadeMatters         bool                                                // Whether a player has several grenades of a type, see markActiveWeaponChanged
	rules                        GameRules
	demoInfo                     demoInfoProvider
	lastRoundStartEvent          *events.RoundStart             // Used to dispatch this event after a possible MatchStartedChanged event
	lastFreezeTimeChangedEvent   *events.RoundFreezetimeChanged // Used to dispatch this event after a possible RoundStart event
	lastRoundEndEvent            *events.RoundEnd               // Used to dispatch this event before a possible RoundFreezetimeChanged event
	lastMatchStartedChangedEvent *events.MatchStartedChanged    // Used to dispatch this event before a possible RoundStart event and after a possible RoundEnd event
	// Used to mimic missing player_blind events for CS2 demos.
	//
	// When a player throws a flashbang the following happens:
	// 1. A player throws a flashbang
	// 2. A projectile entity is created
	// 3. The projectile entity is destroyed a few seconds later which means the flashbang exploded
	// 4. The prop m_flFlashDuration is updated for all players that are flashed
	//
	// The problem is that the order of the steps 3 and 4 is not guaranteed.
	// So it's not reliable to dispatch player-flashed events either when the projectile is destroyed or when the
	// m_flFlashDuration prop is updated.
	//
	// As a solution, we keep track of flashbang projectiles created and all m_flFlashDuration prop updates related
	// to this projectile. As all m_flFlashDuration prop updates occur during the same frame, we batch dispatch
	// player-flashed events at the end of the frame if there are any.
	// Flashbangs currently in flight (thrown but not yet detonated). Entries are keyed by the
	// projectile identity, not by position - a flashbang is removed when its own projectile entity
	// is destroyed, so a zero-victim detonation no longer desyncs attribution for the round.
	flyingFlashbangs []*flyingFlashbang
	// Pawn entity-IDs whose m_flFlashDuration was set during the current frame. They are paired with
	// the flashbang(s) that detonated in the same frame at the end of the frame.
	flashedEntitiesThisFrame []int
}

type flyingFlashbang struct {
	projectile    *cs.GrenadeProjectile
	position      r3.Vector // Detonation position, set when the projectile is destroyed. Used to pair victims when multiple flashbangs detonate on the same frame.
	explodedFrame int
}

// infernoFireState tracks an inferno's burning state so InfernoFireOut can be dispatched once, when
// its active fires first transition from >0 to 0 (the true flame-out, distinct from InfernoExpired).
type infernoFireState struct {
	wasBurning bool
	firedOut   bool
}

// pendingInfernoLink is one side of an inferno <-> fire-grenade projectile link that was seen during
// a frame before its counterpart (see entityBinder.linkInfernoProjectile).
// Exactly one of projectile / infernoEntityID is set.
type pendingInfernoLink struct {
	frame           int
	ownerHandle     st.Handle
	projectile      *cs.GrenadeProjectile
	infernoEntityID int
}

type lastFlash struct {
	player             *cs.Player
	projectileByPlayer map[*cs.Player]*cs.GrenadeProjectile
}

type ingameTickNumber int

func (gs *GameState) handleIngameTickNumber(n ingameTickNumber) {
	gs.ingameTick = int(n)
	debugIngameTick(gs.ingameTick)
}

func (gs *GameState) indexPlayerBySteamID(pl *cs.Player) {
	if pl.SteamID64() > 0 {
		gs.playersBySteamID32[pl.SteamID32()] = pl
	}
}

// IngameTick returns the latest actual tick number of the server during the game.
//
// Watch out, I've seen this return wonky negative numbers at the start of demos.
func (gs *GameState) IngameTick() int {
	return gs.ingameTick
}

// Team returns the TeamState corresponding to team.
// Returns nil if team != TeamTerrorists && team != TeamCounterTerrorists.
//
// Make sure to handle swapping sides properly if you keep the reference.
func (gs *GameState) Team(team cs.Team) *cs.TeamState {
	switch team { //nolint:exhaustive
	case cs.TeamTerrorists:
		return &gs.tState
	case cs.TeamCounterTerrorists:
		return &gs.ctState
	}

	return nil
}

// TeamCounterTerrorists returns the TeamState of the CT team.
//
// Make sure to handle swapping sides properly if you keep the reference.
func (gs *GameState) TeamCounterTerrorists() *cs.TeamState {
	return &gs.ctState
}

// TeamTerrorists returns the TeamState of the T team.
//
// Make sure to handle swapping sides properly if you keep the reference.
func (gs *GameState) TeamTerrorists() *cs.TeamState {
	return &gs.tState
}

// Participants returns a struct with all currently connected players & spectators and utility functions.
// The struct contains references to the original maps so it's always up-to-date.
func (gs *GameState) Participants() Participants {
	return Participants{
		playersByEntityID: gs.playersByEntityID,
		playersByUserID:   gs.playersByUserID,
		sortedPlayers:     &gs.sortedPlayers,
	}
}

// participantsRaw returns the internal user-ID-keyed player map for direct
// iteration by parser internals that neither need snapshot semantics nor a
// deterministic order. Not part of the public API.
func (gs *GameState) participantsRaw() map[int]*cs.Player {
	return gs.playersByUserID
}

// Rules returns the GameRules for the current match.
// Contains information like freeze time duration etc.
//
// The result is live: it reflects later changes (e.g. ConVars and the CCSGameRulesProxy entity
// returned by Entity(), which only exists once its entity was created), so it may be kept around.
func (gs *GameState) Rules() *GameRules {
	return &gs.rules
}

// Hostages returns all current hostages, sorted by entity-ID.
// Returns a new slice on every call.
func (gs *GameState) Hostages() []*cs.Hostage {
	return valuesSortedByKey(gs.hostages)
}

// GrenadeProjectiles returns a map from entity-IDs to all live grenade projectiles.
//
// Only constains projectiles currently in-flight or still active (smokes etc.),
// i.e. have been thrown but have yet to detonate.
//
// Note: this is a map, so ranging it yields a non-deterministic order. For reproducible output sort
// the values by entity-ID or GrenadeProjectile.UniqueID() (which is itself deterministic, see cs.UniqueID) first.
//
// Live: this is the parser's own map, it changes as parsing continues. Don't modify it and only read it inside
// handlers; copy it (e.g. maps.Clone) to keep it.
func (gs *GameState) GrenadeProjectiles() map[int]*cs.GrenadeProjectile {
	return gs.grenadeProjectiles
}

// Infernos returns a map from entity-IDs to all currently burning infernos (fires from incendiaries and Molotovs).
//
// Note: this is a map, so ranging it yields a non-deterministic order. For reproducible output sort
// the values by entity-ID or Inferno.UniqueID() (which is itself deterministic, see cs.UniqueID) first.
//
// Live: this is the parser's own map, it changes as parsing continues. Don't modify it and only read it inside
// handlers; copy it (e.g. maps.Clone) to keep it.
func (gs *GameState) Infernos() map[int]*cs.Inferno {
	return gs.infernos
}

// Weapons returns a map from entity-IDs to all weapons currently in the game.
//
// A weapon whose entity left the snapshot (PVS) without being deleted stays listed, with its last Owner and
// its stale Entity, until the entity is destroyed - e.g. on GOTV demos a player's old knife after a respawn.
// If it re-enters the PVS, it's the same Entity again (see Entity.OnEnterPVS).
// Check Equipment.Entity() != nil && !Equipment.Entity().InPVS() (or use Entity.OnLeavePVS) for what's stale.
// Player.Weapons() follows the player's m_hMyWeapons instead.
//
// Live: this is the parser's own map, it changes as parsing continues. Don't modify it and only read it inside
// handlers; copy it (e.g. maps.Clone) to keep it.
func (gs *GameState) Weapons() map[int]*cs.Equipment {
	return gs.weapons
}

// Entities returns all currently existing entities.
// (Almost?) everything in the game is an entity, such as weapons, players, fire etc.
//
// Entities that left the snapshot (PVS) without being deleted stay listed (with InPVS() == false) until they're
// destroyed. If they re-enter the PVS, they're the same Entity again, see Entity.OnLeavePVS and Entity.OnEnterPVS.
//
// Live: this is the parser's own map, it changes as parsing continues. Don't modify it and only read it inside
// handlers; copy it (e.g. maps.Clone) to keep it.
func (gs *GameState) Entities() map[int]*st.Entity {
	return gs.entities
}

// Bomb returns the current bomb state.
func (gs *GameState) Bomb() *cs.Bomb {
	return &gs.bomb
}

// TotalRoundsPlayed returns the amount of total rounds played according to CCSGameRulesProxy.
func (gs *GameState) TotalRoundsPlayed() int {
	return gs.totalRoundsPlayed
}

// GamePhase returns the game phase of the current game state. See cs/gamerules.go for more.
func (gs *GameState) GamePhase() cs.GamePhase {
	return gs.gamePhase
}

// IsWarmupPeriod returns whether the game is currently in warmup period according to CCSGameRulesProxy.
func (gs *GameState) IsWarmupPeriod() bool {
	return gs.isWarmupPeriod
}

// IsFreezetimePeriod returns whether the game is currently in freezetime period according to CCSGameRulesProxy.
func (gs *GameState) IsFreezetimePeriod() bool {
	return gs.isFreezetime
}

// IsMatchStarted returns whether the match has started according to CCSGameRulesProxy.
func (gs *GameState) IsMatchStarted() bool {
	return gs.isMatchStarted
}

// OvertimeCount returns the number of overtime according to CCSGameRulesProxy.
func (gs *GameState) OvertimeCount() int {
	return gs.overtimeCount
}

// isEntityReplaced returns true if the entity was destroyed because a new entity was created at its index,
// rather than being deleted (see sendtables.Entity.Replaced()).
func isEntityReplaced(entity *st.Entity) bool {
	return entity != nil && entity.Replaced()
}

// isNewerSerial returns true if entity serial number a is newer than b.
// Serial numbers have constants.EntityHandleSerialNumberBits bits (in entity handles) and wrap around,
// so e.g. 0 is newer than 1023.
func isNewerSerial(a, b int) bool {
	const halfRange = 1 << (constants.EntityHandleSerialNumberBits - 1)

	diff := (a - b) & entityHandleSerialMask

	return diff != 0 && diff < halfRange
}

const entityHandleSerialMask = 1<<constants.EntityHandleSerialNumberBits - 1

// networkedHandleFromGameEvent converts an entity handle from a game event (e.g. userid_pawn) to the networked
// layout EntityByHandle takes. Game events carry the full handle: a 15-bit index field (networked entities
// only use its lower constants.MaxEdictBitsSource2 bits), then the serial number.
func networkedHandleFromGameEvent(handle uint64) st.Handle {
	const indexBits = 15

	index := handle % (1 << constants.MaxEdictBitsSource2)
	serial := handle >> indexBits & entityHandleSerialMask

	return st.Handle(serial<<constants.MaxEdictBitsSource2 | index)
}

// maxDenseEntityID bounds the IDs entitiesByID holds. Entity handles have constants.MaxEdictBitsSource2 bits for the
// index, so only corrupt data has larger ones.
const maxDenseEntityID = 1 << constants.MaxEdictBitsSource2

// entity is gs.entities[id], without hashing the ID unless it's beyond entitiesByID.
func (gs *GameState) entity(id int) *st.Entity {
	if uint(id) < uint(len(gs.entitiesByID)) {
		return gs.entitiesByID[id]
	}

	return gs.entities[id]
}

// setEntity sets the entity with the given ID, see entity().
func (gs *GameState) setEntity(id int, entity *st.Entity) {
	gs.entitiesVersion++
	gs.entities[id] = entity

	if uint(id) < maxDenseEntityID {
		if id >= len(gs.entitiesByID) {
			gs.entitiesByID = append(gs.entitiesByID, make([]*st.Entity, id+1-len(gs.entitiesByID))...)
		}

		gs.entitiesByID[id] = entity
	}
}

// deleteEntity deletes the entity with the given ID, see entity().
func (gs *GameState) deleteEntity(id int) {
	gs.entitiesVersion++
	delete(gs.entities, id)

	if uint(id) < uint(len(gs.entitiesByID)) {
		gs.entitiesByID[id] = nil
	}
}

// EntityByHandle returns the entity corresponding to the given handle.
// Returns nil if the handle is invalid or its entity doesn't exist anymore
// (the entity at the handle's index has a different serial number).
func (gs *GameState) EntityByHandle(handle st.Handle) *st.Entity {
	entity := gs.entity(handle.EntityID())
	if entity == nil || entity.SerialNum()&entityHandleSerialMask != handle.SerialNum() {
		return nil
	}

	return entity
}

// grenadeThrowEndedGraceTicks is how many ticks after a primed grenade weapon stopped being the pawn's
// (endGrenadeThrow) its record still counts for a projectile: the last grenade of a type is destroyed in the
// packet that creates the projectile entity, possibly before the projectile is created.
// (It was set to 2 when POV demos still re-created the same projectile entity on the 1-2 ticks after the throw,
// re-entries keep the entity since #742.)
const grenadeThrowEndedGraceTicks = 2

// pendingThrowKey identifies a thrower's pawn and the thrown grenade type.
type pendingThrowKey struct {
	pawnID  int
	wepType cs.EquipmentType
}

// pendingThrow is a grenade weapon whose throw was primed, see primeGrenadeThrow.
type pendingThrow struct {
	wep *cs.Equipment
	// ended is whether the weapon stopped being the pawn's (destroyed or owner changed) and endedTick the
	// ingame tick it did, see endGrenadeThrow
	ended     bool
	endedTick int
}

// primeGrenadeThrow remembers that the pawn's grenade weapon is about to be thrown: its pin was pulled
// (m_bPinPulled) or its throw was released (m_fThrowTime). The projectile entity is created 6-15 ticks after
// the release and is attributed to the weapon by grenadeThrowWeapon.
//
// Keyed by the pawn rather than the player: the weapon entity knows its owner pawn, so no player lookup is
// needed, and a bot taken over in place keeps its pawn. A newer priming of the same type replaces an older one.
//
// The record isn't aged out: the pin may be held for any length of time, and the release isn't always
// networked (then the pin pull is the only signal). While the weapon is still the pawn's, it is the pawn's
// grenade of that type whether or not the throw was seen. Once it isn't (endGrenadeThrow), the record only
// counts for the rest of that tick.
func (gs *GameState) primeGrenadeThrow(pawnID int, wep *cs.Equipment) {
	gs.pendingGrenadeThrows[pendingThrowKey{pawnID: pawnID, wepType: wep.Type()}] = pendingThrow{wep: wep}
}

// isPrimedGrenadeThrow returns whether the pawn's current record for the weapon's type is the weapon and hasn't ended.
func (gs *GameState) isPrimedGrenadeThrow(pawnID int, wep *cs.Equipment) bool {
	pending, ok := gs.pendingGrenadeThrows[pendingThrowKey{pawnID: pawnID, wepType: wep.Type()}]

	return ok && pending.wep == wep && !pending.ended
}

// endGrenadeThrow records that the primed grenade weapon stopped being the pawn's: it was destroyed or its owner
// changed. Its throw may still be attributed for grenadeThrowEndedGraceTicks, but not later.
func (gs *GameState) endGrenadeThrow(pawnID int, wep *cs.Equipment) {
	key := pendingThrowKey{pawnID: pawnID, wepType: wep.Type()}

	pending, ok := gs.pendingGrenadeThrows[key]
	if !ok || pending.wep != wep || pending.ended {
		return
	}

	pending.ended, pending.endedTick = true, gs.ingameTick
	gs.pendingGrenadeThrows[key] = pending
}

// grenadeThrowWeapon returns the grenade weapon of the given type that the pawn primed (primeGrenadeThrow) and
// that is still the pawn's, or stopped being it within the last grenadeThrowEndedGraceTicks ticks. nil if there
// is none. Molotovs and incendiaries count as the same type, but the exact type is preferred.
//
// The record isn't consumed. (Before #742 POV demos re-created the same projectile entity on the ticks after the throw,
// re-entries keep the entity now.)
func (gs *GameState) grenadeThrowWeapon(pawnID int, wepType cs.EquipmentType) *cs.Equipment {
	for _, t := range [2]cs.EquipmentType{wepType, fireGrenadeAlternative(wepType)} {
		if t == cs.EqUnknown {
			continue
		}

		pending, ok := gs.pendingGrenadeThrows[pendingThrowKey{pawnID: pawnID, wepType: t}]
		if !ok {
			continue
		}

		if !pending.ended {
			return pending.wep
		}

		// a negative age means the ticks jumped back (e.g. a server restart on a POV demo): not the same throw
		if age := gs.ingameTick - pending.endedTick; age >= 0 && age <= grenadeThrowEndedGraceTicks {
			return pending.wep
		}
	}

	return nil
}

// updateLastKnownGrenadeWeapons caches the grenade-type weapons currently in the player's inventory.
//
// CS2 removes a grenade from the thrower's inventory before the projectile entity is fully
// created - usually when the last grenade of the type is thrown. The cache allows resolving
// the weapon instance for a thrown grenade even after that removal (#580).
//
// Entries are only ever overwritten, never deleted: a weapon disappearing from the inventory
// is exactly the case this cache exists for.
//
// If there are several of a type (e.g. one was just picked up), the choice is weaponPick's, like
// findPlayerWeapon()'s. Called often (see markInventoriesChanged()), so it's a single pass
// over the inventory that doesn't allocate (besides creating the player's cache).
func (gs *GameState) updateLastKnownGrenadeWeapons(pl *cs.Player) {
	picks := make([]weaponPick, 0, 8) // one per grenade type

	for entityID, wep := range gs.playerWeapons(pl) {
		if wep.Class() != cs.EqClassGrenade {
			continue
		}

		i := slices.IndexFunc(picks, func(pick weaponPick) bool { return pick.lowest.Type() == wep.Type() })
		if i < 0 {
			picks = append(picks, weaponPick{})
			i = len(picks) - 1
		}

		picks[i].add(entityID, wep)
	}

	if len(picks) == 0 {
		return
	}

	perType, ok := gs.lastKnownGrenadeWeapons[pl]
	if !ok {
		perType = make(map[cs.EquipmentType]*cs.Equipment)
		gs.lastKnownGrenadeWeapons[pl] = perType
	}

	active := gs.activeWeapon(pl)

	for _, pick := range picks {
		gs.activeGrenadeMatters = gs.activeGrenadeMatters || pick.several

		wepType := pick.lowest.Type()
		perType[wepType] = pick.weapon(active, func(wep *cs.Equipment) bool { return wep.Type() == wepType })
	}
}

// markInventoriesChanged makes the parser update lastKnownGrenadeWeapons at the end of the frame, for all players.
// It has to be called when anything changes that updateLastKnownGrenadeWeapons() reads: the known players and
// entities, the players' acting pawns, and the pawns' weapon slots and weapons.
// For the pawns' active weapon, use markActiveWeaponChanged().
func (gs *GameState) markInventoriesChanged() {
	gs.inventoriesChanged = true
}

// markActiveWeaponChanged is markInventoriesChanged() for a pawn's active weapon. It's by far the most frequent
// change, but it only decides between several grenades of a type, which players rarely have.
func (gs *GameState) markActiveWeaponChanged() {
	if gs.activeGrenadeMatters {
		gs.markInventoriesChanged()
	}
}

// activeWeapon returns the player's active weapon (see Player.ActiveWeapon()), nil if none.
func (gs *GameState) activeWeapon(pl *cs.Player) *cs.Equipment {
	return gs.weapons[csActiveWeaponID(pl)]
}

// playerWeapons yields the entity ID and weapon of each of the player's weapons (see Player.Weapons()), in slot order.
// It doesn't allocate.
func (gs *GameState) playerWeapons(pl *cs.Player) iter.Seq2[int, *cs.Equipment] {
	return func(yield func(int, *cs.Equipment) bool) {
		for entityID := range csbridge.PawnWeaponIDs(csActingPawn(pl)) {
			if wep := gs.weapons[entityID]; wep != nil && !yield(entityID, wep) {
				return
			}
		}
	}
}

// lastKnownGrenadeWeapon returns the last weapon of the given grenade type that was seen
// in the player's inventory, or nil if none was seen.
func (gs *GameState) lastKnownGrenadeWeapon(pl *cs.Player, wepType cs.EquipmentType) *cs.Equipment {
	return gs.lastKnownGrenadeWeapons[pl][wepType]
}

func newGameState(demoInfo demoInfoProvider) *GameState {
	gs := &GameState{
		playerControllerEntities: make(map[int]*st.Entity),
		playersByEntityID:        make(map[int]*cs.Player),
		playersByUserID:          make(map[int]*cs.Player),
		playersBySteamID32:       make(map[uint32]*cs.Player),
		grenadeProjectiles:       make(map[int]*cs.GrenadeProjectile),
		refundWatches:            make(map[*st.Entity][]refundWatch),
		infernos:                 make(map[int]*cs.Inferno),
		infernoFireStates:        make(map[int]*infernoFireState),
		infernoProjectiles:       make(map[int]*cs.GrenadeProjectile),
		weapons:                  make(map[int]*cs.Equipment),
		hostages:                 make(map[int]*cs.Hostage),
		entities:                 make(map[int]*st.Entity),
		thrownGrenades:           make(map[*cs.Player]map[cs.EquipmentType][]*cs.Equipment),
		pendingGrenadeThrows:     make(map[pendingThrowKey]pendingThrow),
		lastKnownGrenadeWeapons:  make(map[*cs.Player]map[cs.EquipmentType]*cs.Equipment),
		flyingFlashbangs:         make([]*flyingFlashbang, 0),
		lastFlash: lastFlash{
			projectileByPlayer: make(map[*cs.Player]*cs.GrenadeProjectile),
		},
		rules: GameRules{
			conVars: make(map[string]string),
		},
		demoInfo: demoInfo,
	}

	csInitTeamStates(&gs.tState, &gs.ctState, gs.Participants().TeamMembers, gs.demoInfo)
	csBomb(&gs.bomb).Provider = gs.demoInfo

	return gs
}

// GameRules provides information about the rules of the current match, such as round, freeze and bomb time.
//
// It's obtained from GameState.Rules() and is always up-to-date; the zero value is not usable.
type GameRules struct {
	conVars map[string]string
	entity  *st.Entity
}

// ErrFailedToRetrieveGameRule is returned by GameRules methods if the value isn't available (yet).
// It's recommended to have a fallback to a default value for this scenario.
var ErrFailedToRetrieveGameRule = errors.New("failed to retrieve GameRule value")

// RoundTime returns how long rounds in the current match last for (excluding freeze time).
// May return error if m_pGameRules.m_iRoundTime is not set.
func (gr *GameRules) RoundTime() (time.Duration, error) {
	if gr.entity == nil {
		return 0, ErrFailedToRetrieveGameRule
	}

	prop := gr.entity.Property(gameRulesPrefixS2 + ".m_iRoundTime")
	if prop == nil {
		return 0, ErrFailedToRetrieveGameRule
	}

	return time.Duration(prop.Value().Int()) * time.Second, nil
}

// FreezeTime returns how long freeze time lasts for in the current match (mp_freezetime).
// May return error if mp_freezetime cannot be converted to a time duration.
func (gr *GameRules) FreezeTime() (time.Duration, error) {
	t, err := strconv.Atoi(gr.conVars["mp_freezetime"])
	if err != nil {
		return 0, ErrFailedToRetrieveGameRule
	}

	return time.Duration(t) * time.Second, nil
}

// BombTime returns how long it takes for a planted bomb to explode in the current match (mp_c4timer).
// May return error if mp_c4timer cannot be converted to a time duration.
func (gr *GameRules) BombTime() (time.Duration, error) {
	t, err := strconv.Atoi(gr.conVars["mp_c4timer"])
	if err != nil {
		return 0, ErrFailedToRetrieveGameRule
	}

	return time.Duration(t) * time.Second, nil
}

// ConVars returns a map of CVar keys and values.
// Not all values might be set.
// See also: https://developer.valvesoftware.com/wiki/List_of_CS:GO_Cvars.
//
// Live: this is the parser's own map, it changes as parsing continues. Don't modify it and only read it inside
// handlers; copy it (e.g. maps.Clone) to keep it.
func (gr *GameRules) ConVars() map[string]string {
	return gr.conVars
}

// Entity returns the game's CCSGameRulesProxy entity.
func (gr *GameRules) Entity() *st.Entity {
	return gr.entity
}

// Participants provides helper functions on top of the currently connected players.
// E.g. ByUserID(), ByEntityID(), TeamMembers(), etc.
//
// It's obtained from GameState.Participants() and holds references to the parser's internal player maps,
// so it's always up-to-date. The maps and slices its methods return are new on every call and aren't updated afterwards.
// Like the Player getters, its methods keep what they read, so they aren't safe for concurrent use, also after parsing.
// The zero value has no participants.
type Participants struct {
	playersByUserID   map[int]*cs.Player // Maps user-IDs to players
	playersByEntityID map[int]*cs.Player // Maps entity-IDs to players
	sortedPlayers     *sortedPlayers     // keeps sorted(), nil to sort on every call
}

// ByUserID returns all currently connected players in a map where the key is the user-ID.
// The returned map is a snapshot and is not updated on changes (not a reference to the actual, underlying map).
// Includes spectators.
func (ptcp Participants) ByUserID() map[int]*cs.Player {
	res := make(map[int]*cs.Player)

	for k, v := range ptcp.playersByUserID {
		// We need to check if the player entity hasn't been destroyed yet
		// See https://github.com/markus-wa/demoinfocs-golang/issues/98
		if v.IsConnected() {
			res[k] = v
		}
	}

	return res
}

// ByEntityID returns all currently connected players in a map where the key is the entity-ID.
// The returned map is a snapshot and is not updated on changes (not a reference to the actual, underlying map).
// Includes spectators.
func (ptcp Participants) ByEntityID() map[int]*cs.Player {
	res := make(map[int]*cs.Player)
	for k, v := range ptcp.playersByEntityID {
		res[k] = v
	}

	return res
}

// AllByUserID returns all currently known players & spectators, including disconnected ones,
// in a map where the key is the user-ID.
// The returned map is a snapshot and is not updated on changes (not a reference to the actual, underlying map).
// Includes spectators.
func (ptcp Participants) AllByUserID() map[int]*cs.Player {
	res := make(map[int]*cs.Player)
	for k, v := range ptcp.playersByUserID {
		res[k] = v
	}

	return res
}

// All returns all currently known players & spectators, including disconnected ones, of the demo.
// The returned slice is a snapshot and is not updated on changes.
func (ptcp Participants) All() []*cs.Player {
	all := ptcp.sorted()

	return append(make([]*cs.Player, 0, len(all)), all...)
}

// sortedPlayers holds the players of a map by user-ID sorted by comparePlayers, with their keys in the map.
type sortedPlayers struct {
	players []*cs.Player
	userIDs []int
}

// sorted returns the players of playersByUserID sorted by comparePlayers, so that slice accessors are deterministic
// (the map's iteration order is random). The slice is kept for the next call while the players and their order stay
// the same, so it must not be modified or handed out.
func (ptcp Participants) sorted() []*cs.Player {
	kept := ptcp.sortedPlayers
	if kept != nil && ptcp.holdsSorted(kept) {
		return kept.players
	}

	byUserID := ptcp.playersByUserID

	userIDs := make([]int, 0, len(byUserID))
	for userID := range byUserID {
		userIDs = append(userIDs, userID)
	}

	slices.SortFunc(userIDs, func(a, b int) int { return comparePlayers(byUserID[a], byUserID[b]) })

	players := make([]*cs.Player, len(userIDs))
	for i, userID := range userIDs {
		players[i] = byUserID[userID]
	}

	if kept != nil {
		*kept = sortedPlayers{players: players, userIDs: userIDs}
	}

	return players
}

// holdsSorted reports whether s holds exactly the players of playersByUserID, in strictly ascending order of
// comparePlayers. Players in strictly ascending order are distinct, so with each under its user-ID in the map and as
// many as the map has, they are all of the map's.
func (ptcp Participants) holdsSorted(s *sortedPlayers) bool {
	if len(s.players) != len(ptcp.playersByUserID) {
		return false
	}

	for i, p := range s.players {
		if ptcp.playersByUserID[s.userIDs[i]] != p || i > 0 && comparePlayers(s.players[i-1], p) >= 0 {
			return false
		}
	}

	return true
}

// comparePlayers orders players by SteamID64, which is stable across demos;
// UserID breaks ties (e.g. between bots, whose SteamID64 is 0).
func comparePlayers(a, b *cs.Player) int {
	return cmp.Or(cmp.Compare(a.SteamID64(), b.SteamID64()), cmp.Compare(a.UserID(), b.UserID()))
}

// valuesSortedByKey returns a snapshot of m's values in ascending key order,
// so callers don't depend on Go's randomised map iteration order.
func valuesSortedByKey[K cmp.Ordered, V any](m map[K]V) []V {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	res := make([]V, 0, len(keys))
	for _, k := range keys {
		res = append(res, m[k])
	}

	return res
}

// Connected returns all currently connected players & spectators.
// The returned slice is a snapshot and is not updated on changes.
func (ptcp Participants) Connected() []*cs.Player {
	return ptcp.connected(func(*cs.Player) bool { return true })
}

// Playing returns all players that aren't spectating or unassigned.
// The returned slice is a snapshot and is not updated on changes.
func (ptcp Participants) Playing() []*cs.Player {
	return ptcp.connected(func(p *cs.Player) bool {
		team := p.Team()

		return team != cs.TeamSpectators && team != cs.TeamUnassigned
	})
}

// TeamMembers returns all players belonging to the requested team at this time.
// The returned slice is a snapshot and is not updated on changes.
func (ptcp Participants) TeamMembers(team cs.Team) []*cs.Player {
	return ptcp.connected(func(p *cs.Player) bool { return p.Team() == team })
}

// connected returns the players of ByUserID() for which keep returns true, sorted like All().
func (ptcp Participants) connected(keep func(*cs.Player) bool) []*cs.Player {
	all := ptcp.sorted()
	res := make([]*cs.Player, 0, len(all))

	for _, p := range all {
		if p.IsConnected() && keep(p) {
			res = append(res, p)
		}
	}

	return res
}

// FindByPawnHandle attempts to find a player by his pawn entity-handle.
// This works only for Source 2 demos.
//
// Returns nil if not found.
func (ptcp Participants) FindByPawnHandle(handle st.Handle) *cs.Player {
	return ptcp.byPawnEntityID(handle.EntityID())
}

// byPawnEntityID returns the player whose PlayerPawnEntity() has the given ID, the first one in the order of All()
// if there are several, nil if there is none.
func (ptcp Participants) byPawnEntityID(entityID int) *cs.Player {
	for _, player := range ptcp.sorted() {
		if pawn := player.PlayerPawnEntity(); pawn != nil && pawn.ID() == entityID {
			return player
		}
	}

	return nil
}

// FindByControllerHandle attempts to find a player by the entity-handle of its player controller (see FindByPawnHandle for pawns).
// The entity-handle is often used in entity-properties when referencing other entities such as a weapon's owner.
//
// Returns nil if not found or if the handle refers to no entity (handle.EntityID() == -1).
func (ptcp Participants) FindByControllerHandle(handle st.Handle) *cs.Player {
	return ptcp.playersByEntityID[handle.EntityID()]
}

// SpottersOf returns a list of all players who have spotted the passed player, sorted like All().
// This is NOT "Line of Sight" / FOV - look up "CSGO TraceRay" for that.
// May not behave as expected with multiple spotters.
// Returns a new slice on every call.
func (ptcp Participants) SpottersOf(spotted *cs.Player) []*cs.Player {
	var spotters []*cs.Player

	for _, other := range ptcp.sorted() {
		if spotted.IsSpottedBy(other) {
			spotters = append(spotters, other)
		}
	}

	return spotters
}

// SpottedBy returns a list of all players that the passed player has spotted, sorted like All().
// This is NOT "Line of Sight" / FOV - look up "CSGO TraceRay" for that.
// May not behave as expected with multiple spotters.
// Returns a new slice on every call.
func (ptcp Participants) SpottedBy(spotter *cs.Player) []*cs.Player {
	var spotted []*cs.Player

	for _, other := range ptcp.sorted() {
		if other.Entity() != nil && other.IsSpottedBy(spotter) {
			spotted = append(spotted, other)
		}
	}

	return spotted
}

func (gs *GameState) addThrownGrenade(p *cs.Player, wep *cs.Equipment) {
	if p == nil {
		// can happen for "unknown" players (see #162)
		return
	}

	if gs.thrownGrenades[p] == nil {
		gs.thrownGrenades[p] = make(map[cs.EquipmentType][]*cs.Equipment)
	}

	gs.thrownGrenades[p][wep.Type()] = append(gs.thrownGrenades[p][wep.Type()], wep)
}

func (gs *GameState) getThrownGrenade(p *cs.Player, wepType cs.EquipmentType) *cs.Equipment {
	if p == nil {
		// can happen for incendiaries or "unknown" players (see #162)
		return nil
	}

	// Use an iterative approach with a visited set to prevent infinite loops
	// caused by circular bot-controller relationships in demo data (see #620).
	visited := make(map[*cs.Player]bool)
	current := p

	for current != nil && !visited[current] {
		visited[current] = true

		playerGrenades := gs.thrownGrenades[current]
		grenades := playerGrenades[wepType]

		if len(grenades) == 0 {
			// Molotovs/incendiaries may be reported as the opposite type in game-events. (i.e. incendiary reported as molotov and vice versa)
			if alternative := fireGrenadeAlternative(wepType); alternative != cs.EqUnknown {
				grenades = playerGrenades[alternative]
			}
		}

		// The most recently thrown one. Grenades that already detonated may still be in the list for a while
		// (e.g. an HE projectile entity lingers after the explosion), so the oldest one is often not the right one.
		if len(grenades) > 0 {
			return grenades[len(grenades)-1]
		}

		// The player might be controlling a bot, in such case the thrown grenade is stored in the bot's state.
		bot := current.ControlledBot()
		if bot == nil || bot.SteamID64() == current.SteamID64() {
			break
		}

		current = bot
	}

	return nil
}

// deleteThrownGrenade deletes the grenade getThrownGrenade() returns for the player and grenade type.
// Use removeThrownGrenade() instead if the grenade is known.
func (gs *GameState) deleteThrownGrenade(p *cs.Player, wepType cs.EquipmentType) {
	gs.removeThrownGrenade(gs.getThrownGrenade(p, wepType))
}

// removeThrownGrenade removes the given grenade from the thrown grenades.
// It's looked up across all players, as the player it was stored for (the projectile's thrower when it was
// thrown, or a bot they controlled) isn't necessarily the one an event reports.
func (gs *GameState) removeThrownGrenade(wep *cs.Equipment) {
	if wep == nil {
		return
	}

	for _, playerGrenades := range gs.thrownGrenades {
		grenades := playerGrenades[wep.Type()]

		i := slices.Index(grenades, wep)
		if i < 0 {
			continue
		}

		playerGrenades[wep.Type()] = slices.Delete(grenades, i, i+1)
		if len(playerGrenades[wep.Type()]) == 0 {
			delete(playerGrenades, wep.Type())
		}

		return
	}
}
