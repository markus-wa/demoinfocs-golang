package cs

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/steamid"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Player contains mostly game-relevant player information.
type Player struct {
	demoInfoProvider demoInfoProvider // provider for demo info such as tick-rate or current tick

	state csbridge.PlayerState // parser state, set by package demoinfocs

	// positionHistory holds the pawn position after the last two entity snapshots ([0] = most recent).
	// Used by Velocity() to derive the velocity when m_vecVelocity isn't networked.
	positionHistory [2]positionSample
	// trackingPosition is set once the parser records this player's position at the end of every frame,
	// see startPositionTracking().
	trackingPosition bool
	// recordedTick is the SnapshotTick() recordFramePosition() last ran in full for, reset to -1 when tracking
	// starts so the next snapshot is recorded.
	recordedTick int

	// props keeps the properties the getters read most often, see propRef.
	props struct {
		pawn, playerPawn, connected, team, money propRef // of the controller
		// of the pawn (PlayerPawnEntity())
		health, armor, lifeState, helmet, defuseKit, walking, scoped, flags, eyeAngles, lastPlace propRef
		velocity                                                                                  [3]propRef
		activeWeapon                                                                              propRef // of actingPawn()
	}
	// knownPawn is the last entity pawnByHandle() found to be a CCSPlayerPawn, an entity's class doesn't change.
	knownPawn *st.Entity
	// playerPawn is what PlayerPawnEntity() last returned: its result changes only with the controller (at
	// stbridge.Version controllerVersion) or the entities (at EntitiesVersion() entitiesVersion), 0 = nothing kept.
	playerPawn struct {
		controller                         *st.Entity
		controllerVersion, entitiesVersion uint64
		pawn                               *st.Entity
	}
}

// positionSample is a pawn position recorded at the end of a frame.
type positionSample struct {
	pos         r3.Vector
	tick        int        // server tick of the entity snapshot, see demoInfoProvider.SnapshotTick()
	pawn        *st.Entity // compared by identity: a pawn re-created in the same slot is a new entity
	interpFrame any        // m_ubInterpolationFrame, changes when the pawn is teleported
	valid       bool
}

// isPawnAlive returns whether the pawn's m_lifeState is LIFE_ALIVE.
func isPawnAlive(pawnEntity *st.Entity) bool {
	v, ok := pawnEntity.PropertyValue("m_lifeState")
	if !ok {
		return true
	}

	switch lifeState := v.Any.(type) {
	case uint64:
		return lifeState == 0
	case uint32:
		return lifeState == 0
	case int32:
		return lifeState == 0
	default:
		return true
	}
}

// interpolationFrame returns the pawn's m_ubInterpolationFrame value (nil if unavailable).
// The engine changes it whenever an entity is teleported, so that clients don't interpolate.
func interpolationFrame(pawnEntity *st.Entity) any {
	v, ok := pawnEntity.PropertyValue("m_ubInterpolationFrame")
	if !ok {
		return nil
	}

	return v.Any
}

// PlayerPawnEntity returns the player's own pawn (m_hPlayerPawn of the controller), also while the player is dead or
// controls a bot: the pawn the player acts through is the bot's then, see ControlledBot().
//
// Returns nil if there's no controller entity (see Entity()), if the controller has no pawn at all (m_hPawn is invalid)
// or if the pawn entity doesn't exist.
func (p *Player) PlayerPawnEntity() *st.Entity {
	if p == nil || p.state.Entity == nil {
		return nil
	}

	if p.demoInfoProvider == nil { // e.g. in tests
		return p.findPlayerPawn()
	}

	kept := &p.playerPawn
	controller := p.state.Entity
	controllerVersion, entitiesVersion := stbridge.Version(controller), p.demoInfoProvider.EntitiesVersion()

	if kept.controller != controller || kept.controllerVersion != controllerVersion || kept.entitiesVersion != entitiesVersion ||
		controllerVersion == 0 || entitiesVersion == 0 {
		kept.controller, kept.controllerVersion, kept.entitiesVersion = controller, controllerVersion, entitiesVersion
		kept.pawn = p.findPlayerPawn()
	}

	return kept.pawn
}

// findPlayerPawn is PlayerPawnEntity() without Player.playerPawn, p.state.Entity must be set.
func (p *Player) findPlayerPawn() *st.Entity {
	pawn, ok := p.props.pawn.handle(p.state.Entity, "m_hPawn")
	if !ok || pawn == constants.InvalidEntityHandleSource2 {
		return nil
	}

	playerPawn, ok := p.props.playerPawn.handle(p.state.Entity, "m_hPlayerPawn")
	if !ok {
		return nil
	}

	return p.pawnByHandle(playerPawn)
}

// actingPawn returns the pawn the player acts through: the pawn the player controls (m_hPawn) if it's a player
// pawn - the bot's while controlling a bot - else the player's own pawn (PlayerPawnEntity(), e.g. while dead and
// controlling an observer pawn). So during a bot take-over the human and the bot both act through the bot's pawn:
// CS2 credits the human for its hits and kills, mimicked events.WeaponFire names the bot.
// Its weapons and weapon state are the player's, see Weapons().
func (p *Player) actingPawn() *st.Entity {
	if p == nil || p.state.Entity == nil {
		return nil
	}

	if pawn, ok := p.props.pawn.handle(p.state.Entity, "m_hPawn"); ok {
		if pawnEntity := p.pawnByHandle(pawn); pawnEntity != nil {
			return pawnEntity
		}
	}

	return p.PlayerPawnEntity()
}

// pawnByHandle returns the CCSPlayerPawn with the given handle, nil if there is none.
func (p *Player) pawnByHandle(handle st.Handle) *st.Entity {
	pawnEntity := p.demoInfoProvider.FindEntityByHandle(handle)
	if pawnEntity == nil || pawnEntity != p.knownPawn && pawnEntity.ServerClass().Name() != "CCSPlayerPawn" {
		return nil
	}

	p.knownPawn = pawnEntity

	return pawnEntity
}

// Entity returns the player controller entity.
// It's kept after the controller is destroyed (disconnect) and nil once a different person took the
// controller over in place.
func (p *Player) Entity() *st.Entity {
	return p.state.Entity
}

// EntityID returns the player controller's entity ID, see Entity().
// It's kept when Entity() is nil.
func (p *Player) EntityID() int {
	return p.state.EntityID
}

// UserID returns the user-ID, mostly used in game-events to address this player.
func (p *Player) UserID() int {
	return p.state.UserID
}

// Name returns the in-game name as enforced by the server & shown on the scoreboard (the player controller's
// m_iszPlayerName). May differ from the Steam name in PlayerInfo / PlayerConnect, e.g. on FACEIT.
// Until the controller has a name, it's the name from the userinfo string table if available, else "unknown"
// (see IsUnknown()). It's kept after the controller is destroyed.
func (p *Player) Name() string {
	return p.state.Name
}

// SteamID64 returns the 64-bit representation of the user's Steam ID (the player controller's m_steamID),
// 0 for bots. It never changes for a *Player and is kept after the controller is destroyed.
// See https://developer.valvesoftware.com/wiki/SteamID
func (p *Player) SteamID64() uint64 {
	return p.state.SteamID64
}

// IsBot returns true if this is a bot (the player controller's m_steamID is 0).
// In GOTV demos the GOTV proxy clients (e.g. "SourceTV") have SteamID 0 too, so they count as bots;
// PlayerInfo.IsHLTV, delivered via the events.PlayerInfo whose Info.UserID equals UserID(), identifies them.
// See also IsControllingBot() and ControlledBot().
func (p *Player) IsBot() bool {
	return p.state.SteamID64 == 0
}

// IsUnknown returns true for unknown/broken players without a name ("unknown").
// See https://github.com/markus-wa/demoinfocs-golang/issues/162
func (p *Player) IsUnknown() bool {
	return p.state.IsUnknown
}

// IsConnected returns true if the player controller's m_iConnected says the player is connected.
// It's false once the controller is destroyed, and while the controller has no m_iConnected value.
func (p *Player) IsConnected() bool {
	ctl := p.state.Entity
	if ctl == nil || p.demoInfoProvider.FindEntityByID(ctl.ID()) != ctl {
		return false
	}

	if prop := p.props.connected.property(ctl, "m_iConnected"); prop != nil {
		if bits, ok := stbridge.Number(prop, stbridge.NumberUint32); ok {
			return bits == 0
		}
	}

	v, ok := p.props.connected.value(ctl, "m_iConnected")
	connected, _ := v.Any.(uint32)

	return ok && v.Any != nil && connected == 0
}

// Team returns the player's team (the player controller's m_iTeamNum),
// e.g. TeamTerrorists, TeamCounterTerrorists or TeamSpectators.
// It's TeamUnassigned without a controller, i.e. once a different person took it over in place, see Entity().
func (p *Player) Team() Team {
	return Team(getKept(p.demoInfoProvider, &p.props.team, p.state.Entity, "m_iTeamNum", readUint64))
}

// TeamState returns the state of the player's team, nil unless Team() is TeamTerrorists or TeamCounterTerrorists.
// When keeping the reference make sure you notice when the player changes teams.
func (p *Player) TeamState() *TeamState {
	return p.demoInfoProvider.TeamState(p.Team())
}

// IsDefusing returns true if the player is defusing the bomb (m_bIsDefusing of the pawn the player acts through,
// the bot's while controlling a bot).
func (p *Player) IsDefusing() bool {
	return getBool(p.demoInfoProvider, p.actingPawn(), "m_bIsDefusing")
}

// IsPlanting returns true if the player is planting the bomb (the active C4's m_bStartedArming, see ActiveWeapon()).
// It's still true in events.BombPlanted handlers: the C4 is removed later in the same tick.
func (p *Player) IsPlanting() bool {
	return getBoolIfExists(p.activeWeaponEntity(), "m_bStartedArming")
}

// IsReloading returns true while the active weapon's reload animation plays (its m_bInReload, see ActiveWeapon()),
// for shotguns per shell.
//
// It's set one tick after events.WeaponReload, so it's still false in its handlers,
// and it ends with the animation, not when the clip is refilled.
func (p *Player) IsReloading() bool {
	return getBoolIfExists(p.activeWeaponEntity(), "m_bInReload")
}

// ButtonsPressedState returns the bitmask of the buttons the player is pressing.
// You can use IsPressingButton(buttonMask) to check for specific buttons.
func (p *Player) ButtonsPressedState() ButtonBitMask {
	return ButtonBitMask(p.state.ButtonsPressedState)
}

// activeWeaponEntity returns the entity of the player's active weapon, nil if there is none.
func (p *Player) activeWeaponEntity() *st.Entity {
	handle, ok := p.activeWeaponHandle()
	if !ok {
		return nil
	}

	return p.demoInfoProvider.FindEntityByHandle(handle)
}

// activeWeaponHandle returns the handle of the active weapon of actingPawn(), false if there's no pawn or it has none.
func (p *Player) activeWeaponHandle() (st.Handle, bool) {
	pawn := p.actingPawn()
	if pawn == nil {
		return 0, false
	}

	handle, ok := p.props.activeWeapon.handle(pawn, constants.ActiveWeaponProp)
	if !ok || handle == constants.InvalidEntityHandleSource2 {
		return 0, false
	}

	return handle, true
}

// String returns the player's name.
// Implements fmt.Stringer.
func (p *Player) String() string {
	if p == nil {
		return "(nil)"
	}

	return p.state.Name
}

// SteamID32 converts SteamID64 to the 32-bit SteamID variant and returns the result.
// See https://developer.valvesoftware.com/wiki/SteamID
func (p *Player) SteamID32() uint32 {
	return steamid.To32(p.state.SteamID64)
}

// IsAlive returns true if the player is alive.
func (p *Player) IsAlive() bool {
	if p.Health() > 0 {
		return true
	}

	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity != nil {
		return getKept(p.demoInfoProvider, &p.props.lifeState, pawnEntity, "m_lifeState", readUint64) == 0
	}

	return getBool(p.demoInfoProvider, p.state.Entity, "m_bPawnIsAlive")
}

// IsBlinded returns true if the player is currently flashed.
// It takes into account when the player was flashed, Parser.TickRate() and GameState.IngameTick().
func (p *Player) IsBlinded() bool {
	return p.FlashDurationRemaining() > 0
}

// IsAirborne returns true if the player is jumping or falling.
func (p *Player) IsAirborne() bool {
	groundEntityHandle := getHandle(p.demoInfoProvider, p.PlayerPawnEntity(), "m_hGroundEntity")

	return groundEntityHandle == constants.InvalidEntityHandleSource2
}

// FlashDuration returns the effective blindness duration from the flashbang currently affecting the player, or 0 if
// IsBlinded() returns false (m_flFlashDuration of the pawn the player acts through: the bot's while controlling a bot,
// the player's own pawn while dead).
// The engine's flash-affected window (e.g. for assist attribution) runs ~1.4x longer; there is no continuous
// remaining-intensity netprop.
// See also FlashDurationRemaining().
func (p *Player) FlashDuration() time.Duration {
	if !p.IsBlinded() {
		return 0
	}

	return p.networkedFlashDuration()
}

// networkedFlashDuration returns m_flFlashDuration, which is still set after the flash ended.
func (p *Player) networkedFlashDuration() time.Duration {
	return time.Duration(float64(getFloat(p.demoInfoProvider, p.actingPawn(), "m_flFlashDuration")) * float64(time.Second))
}

// FlashDurationRemaining returns the remaining duration of the blinding effect (or 0 if the player is not currently blinded).
// It takes into consideration the flash's full duration, when the player was flashed, Parser.TickRate() and GameState.IngameTick().
func (p *Player) FlashDurationRemaining() time.Duration {
	// In case the demo header is broken
	tickRate := p.demoInfoProvider.TickRate()
	if tickRate == 0 {
		return p.networkedFlashDuration()
	}

	timeSinceFlash := time.Duration(float64(p.demoInfoProvider.IngameTick()-p.state.FlashTick) / tickRate * float64(time.Second))
	remaining := p.networkedFlashDuration() - timeSinceFlash

	if remaining < 0 {
		return 0
	}

	return remaining
}

/*
Some interesting data regarding flashes.

player time flash-duration
10 49m0.613347564s 0
10 49m50.54364714s 3.4198754
10 49m53.122207212s 3.8876143
10 49m54.84124726s 2.1688643
10 49m58.552811s 0

Going by the last two lines, the player should not have been blinded at ~49m57.0, but he was only cleared at ~49m58.5

This isn't very conclusive but it looks like IsFlashed isn't super reliable currently.
*/

// activeWeaponID returns the entity ID of the player's active weapon, 0 if there is none.
func (p *Player) activeWeaponID() int {
	handle, ok := p.activeWeaponHandle()
	if !ok {
		return 0
	}

	return handle.EntityID()
}

// ActiveWeapon returns the currently active / equipped weapon of the player (m_hActiveWeapon of the pawn the player
// acts through, like Weapons()).
// ! Can be nil
func (p *Player) ActiveWeapon() *Equipment {
	return p.demoInfoProvider.FindWeaponByEntityID(p.activeWeaponID())
}

// Weapons returns all weapons in the player's possession, sorted by entity-ID: m_hMyWeapons of the pawn the player
// acts through, the bot's while controlling a bot. A bot being controlled has the same weapons: CS2 credits the
// human for the bot pawn's hits and kills, mimicked events.WeaponFire names the bot.
// "Weapon" as in the game's CBasePlayerWeapon: guns, knife, Zeus, grenades, C4 and the Medi-Shot.
// Never armor, helmet or defuse kit (see Armor(), HasHelmet(), HasDefuseKit()).
// Inside events.BombPlanted handlers the planter's list may already lack the C4.
// Called mid-packet (from an event handler), an element may be an EqUnknown placeholder with a nil Entity
// if the pawn received the weapon before the weapon entity was created.
// Returns a new slice on every call, nil if the player has no pawn.
func (p *Player) Weapons() []*Equipment {
	pawn := p.actingPawn()
	if pawn == nil {
		return nil
	}

	// on the stack, unlike the slice of slices.Sorted()
	var buf [csbridge.MaxPawnWeapons]int

	ids := slices.AppendSeq(buf[:0], csbridge.PawnWeaponIDs(pawn))
	slices.Sort(ids)

	res := make([]*Equipment, 0, len(ids))

	for _, id := range ids {
		if wep := p.demoInfoProvider.FindWeaponByEntityID(id); wep != nil {
			res = append(res, wep)
		}
	}

	return res
}

// FlashbangCount returns the amount of flashbangs the player currently has in his inventory.
func (p *Player) FlashbangCount() int {
	pawn := p.actingPawn()
	if pawn == nil {
		return 0
	}

	flashCountProp, ok := pawn.PropertyValue("m_pWeaponServices.m_iAmmo.0014")
	if !ok {
		return 0
	}

	return int(flashCountProp.Uint64())
}

// IsSpottedBy returns true if the player has been spotted by the other player.
// This is NOT "Line of Sight" / FOV - look up "CSGO TraceRay" for that.
// May not behave as expected with multiple spotters.
func (p *Player) IsSpottedBy(other *Player) bool {
	if p.state.Entity == nil {
		return false
	}

	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity == nil {
		return false
	}

	clientSlot := other.state.EntityID - 1
	bit := uint(clientSlot)

	var mask *st.Property

	if bit < 32 {
		mask = pawnEntity.Property("m_bSpottedByMask.0000")
	} else {
		bit -= 32
		mask = pawnEntity.Property("m_bSpottedByMask.0001")
	}

	if mask == nil {
		return false
	}

	return (mask.Value().Uint64() & (1 << bit)) != 0
}

// HasSpotted returns true if the player has spotted the other player.
// This is NOT "Line of Sight" / FOV - look up "CSGO TraceRay" for that.
// May not behave as expected with multiple spotters.
func (p *Player) HasSpotted(other *Player) bool {
	return other.IsSpottedBy(p)
}

// IsInBombZone returns whether the player is currently in the bomb zone or not.
func (p *Player) IsInBombZone() bool {
	return getBool(p.demoInfoProvider, p.PlayerPawnEntity(), "m_bInBombZone")
}

// IsInBuyZone returns whether the player is currently in the buy zone or not.
func (p *Player) IsInBuyZone() bool {
	return getBool(p.demoInfoProvider, p.PlayerPawnEntity(), "m_bInBuyZone")
}

// IsWalking returns whether the player is holding the walk (sneak) key,
// i.e. is in sneak mode.
//
// Note: this does not indicate that the player is actually moving - it is true
// even while standing still, as long as the walk key is held.
// For actual movement detection use Velocity() instead.
//
// See https://github.com/markus-wa/demoinfocs-golang/issues/318
func (p *Player) IsWalking() bool {
	return getKept(p.demoInfoProvider, &p.props.walking, p.PlayerPawnEntity(), "m_bIsWalking", readBool)
}

// IsScoped returns whether the player is currently scoped in or not.
func (p *Player) IsScoped() bool {
	return getKept(p.demoInfoProvider, &p.props.scoped, p.PlayerPawnEntity(), "m_bIsScoped", readBool)
}

// IsDucking returns true if the player is currently fully crouching.
// See also: Flags().Ducking() & Flags().DuckingKeyPressed()
func (p *Player) IsDucking() bool {
	return p.Flags().Ducking()
}

// IsDuckingInProgress returns true if the player is currently in the progress of going from standing to crouched.
// See also: Flags().Ducking() & Flags().DuckingKeyPressed()
func (p *Player) IsDuckingInProgress() bool {
	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity == nil {
		return false
	}

	duckAmount := getFloat(p.demoInfoProvider, pawnEntity, "m_pMovementServices.m_flDuckAmount")
	wantToDuck := getBool(p.demoInfoProvider, pawnEntity, "m_pMovementServices.m_bDesiresDuck")

	return !p.Flags().Ducking() && wantToDuck && duckAmount > 0
}

// IsUnDuckingInProgress returns true if the player is currently in the progress of going from crouched to standing.
// See also: Flags().Ducking() & Flags().DuckingKeyPressed()
func (p *Player) IsUnDuckingInProgress() bool {
	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity == nil {
		return false
	}

	duckAmount := getFloat(p.demoInfoProvider, pawnEntity, "m_pMovementServices.m_flDuckAmount")
	wantToDuck := getBool(p.demoInfoProvider, pawnEntity, "m_pMovementServices.m_bDesiresDuck")

	return !p.Flags().Ducking() && !wantToDuck && duckAmount > 0
}

// IsStanding returns true if the player is currently fully standing upright.
// See also: Flags().Ducking() & Flags().DuckingKeyPressed()
func (p *Player) IsStanding() bool {
	return !p.Flags().Ducking() && !p.Flags().DuckingKeyPressed()
}

// HasDefuseKit returns true if the player currently has a defuse kit in his inventory.
func (p *Player) HasDefuseKit() bool {
	return getKept(p.demoInfoProvider, &p.props.defuseKit, p.PlayerPawnEntity(), "m_pItemServices.m_bHasDefuser", readBool)
}

// HasHelmet returns true if the player is currently wearing head armor.
func (p *Player) HasHelmet() bool {
	return getKept(p.demoInfoProvider, &p.props.helmet, p.PlayerPawnEntity(), "m_pItemServices.m_bHasHelmet", readBool)
}

// IsControllingBot returns true if the player is currently controlling a bot.
// See also ControlledBot().
func (p *Player) IsControllingBot() bool {
	return getBool(p.demoInfoProvider, p.state.Entity, "m_bControllingBot")
}

// ControlledBot returns the player instance of the bot that the player is controlling, if any.
// Returns nil if the player is not controlling a bot.
func (p *Player) ControlledBot() *Player {
	if p.state.Entity == nil {
		return nil
	}

	controllerHandle := getHandle(p.demoInfoProvider, p.state.Entity, "m_hOriginalControllerOfCurrentPawn")

	return p.demoInfoProvider.FindPlayerByControllerHandle(controllerHandle)
}

// Health returns the player's health points, normally 0-100.
func (p *Player) Health() int {
	return getKept(p.demoInfoProvider, &p.props.health, p.PlayerPawnEntity(), "m_iHealth", readInt)
}

// Armor returns the player's armor points, normally 0-100.
func (p *Player) Armor() int {
	return getKept(p.demoInfoProvider, &p.props.armor, p.PlayerPawnEntity(), "m_ArmorValue", readInt)
}

// RankType returns the current rank type that the player is playing for.
// CS:GO values:
// -1 -> Information not present, the demo is too old
// 0 -> None/not available
// 6 -> Classic Competitive
// 7 -> Wingman 2v2
// 10 -> Danger zone
//
// CS2 values:
// -1 -> Not available, demo probably not coming from a Valve server
// 0 -> None?
// 7 -> Wingman 2v2
// 11 -> Premier mode
// 12 -> Classic Competitive
func (p *Player) RankType() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_iCompetitiveRankType")
}

// Rank returns the current rank of the player for the current RankType.
// CS:GO demos -> from 0 to 18 (0 = unranked/unknown, 18 = Global Elite)
// CS2 demos -> Number representation of the player's rank.
func (p *Player) Rank() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_iCompetitiveRanking")
}

// CompetitiveWins returns the amount of competitive wins the player has for the current RankType.
func (p *Player) CompetitiveWins() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_iCompetitiveWins")
}

// Money returns the amount of money in the player's bank.
func (p *Player) Money() int {
	return getKept(p.demoInfoProvider, &p.props.money, p.state.Entity, "m_pInGameMoneyServices.m_iAccount", readInt)
}

// EquipmentValueCurrent returns the current value of equipment in the player's inventory.
func (p *Player) EquipmentValueCurrent() int {
	return int(getUint64(p.demoInfoProvider, p.PlayerPawnEntity(), "m_unCurrentEquipmentValue")) //#nosec G115
}

// EquipmentValueRoundStart returns the value of equipment in the player's inventory at the time of the round start.
// This is before the player has bought any new items in the freeze time.
// See also Player.EquipmentValueFreezeTimeEnd().
func (p *Player) EquipmentValueRoundStart() int {
	return int(getUint64(p.demoInfoProvider, p.PlayerPawnEntity(), "m_unRoundStartEquipmentValue"))
}

// EquipmentValueFreezeTimeEnd returns the value of equipment in the player's inventory at the end of the freeze time.
func (p *Player) EquipmentValueFreezeTimeEnd() int {
	return int(getUint64(p.demoInfoProvider, p.PlayerPawnEntity(), "m_unFreezetimeEndEquipmentValue"))
}

// ViewDirectionX returns the Yaw value in degrees, 0 to 360.
func (p *Player) ViewDirectionX() float32 {
	return float32(getKept(p.demoInfoProvider, &p.props.eyeAngles, p.PlayerPawnEntity(), "m_angEyeAngles", readR3Vec).Y)
}

// ViewDirectionY returns the Pitch value in degrees, 270 to 90 (270=-90).
func (p *Player) ViewDirectionY() float32 {
	return float32(getKept(p.demoInfoProvider, &p.props.eyeAngles, p.PlayerPawnEntity(), "m_angEyeAngles", readR3Vec).X)
}

// Velocity returns the player's velocity in game units per second.
//
// The velocity is read from the pawn's m_vecVelocity property when it is networked, which is the case
// for GOTV demos recorded since the CS2 "AnimGraph 2" update (28/07/2025, network protocol 14089),
// and as far as known for POV demos too. On older demos the property isn't populated on GOTV demos, and
// holds stale values for everybody but the recording player on POV demos - only the recording player's
// networked value is used there. For everybody else on those demos, the velocity is derived from the
// position delta between two entity snapshots, divided by the server time elapsed between them (server
// ticks, see TickRate()).
//
// Positions are only recorded for players Velocity() has been called for, so the fallback costs nothing
// unless it's used. Calls for a player therefore return a zero vector until the entity snapshot after the
// first call has been applied, and the parser dispatches a ParserWarn (WarnTypeVelocityTrackingStartedLazily)
// the first time this happens. Use demoinfocs.WithEagerVelocityTracking(true) to record all players from the start
// instead. On those demos Velocity() thus registers the player with the parser - like the parser itself,
// it must not be called concurrently with parsing (e.g. from another goroutine).
//
// The fallback:
//   - returns a zero vector until the next entity snapshot has been applied after a player (re-)spawned,
//     while dead, and when a pawn was teleported (m_ubInterpolationFrame changed, or a delta above
//     sv_maxvelocity);
//   - keeps the last value during frames without an entity snapshot (e.g. the user command frames of POV
//     demos), and returns the value of the previous snapshot while one is applied (e.g. in WeaponFire
//     handlers) - for every player, since a pawn's position may or may not be updated yet at that point.
//     Values there lag by one snapshot (e.g. a median of ~5 u/s on POV and ~20 u/s on older GOTV demos
//     at WeaponFire) instead of reading as a standstill;
//   - lags the networked value by up to one snapshot and is noisier, since it is a finite difference over
//     the snapshot interval (e.g. 3 ticks on older GOTV demos) - e.g. Z briefly spikes when a pawn steps up
//     stairs or lands.
func (p *Player) Velocity() r3.Vector {
	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity == nil {
		return r3.Vector{}
	}

	if !p.isVelocityNetworked(pawnEntity) {
		// not lazy if the config flag is set but tracking stopped (the controller is gone, e.g. Velocity()
		// called on a Player kept from before a disconnect - a reconnect creates a new Player)
		p.startPositionTracking(!p.demoInfoProvider.EagerVelocityTracking())

		return p.positionDeltaVelocity(pawnEntity)
	}

	x, _ := getFloatIfExistsKept(&p.props.velocity[0], pawnEntity, "m_vecVelocity.m_vecX")
	y, _ := getFloatIfExistsKept(&p.props.velocity[1], pawnEntity, "m_vecVelocity.m_vecY")
	z, _ := getFloatIfExistsKept(&p.props.velocity[2], pawnEntity, "m_vecVelocity.m_vecZ")

	return r3.Vector{
		X: float64(x),
		Y: float64(y),
		Z: float64(z),
	}
}

// isVelocityNetworked returns whether the pawn's m_vecVelocity property holds the actual velocity.
//
// The decision is made per demo (network protocol) and per pawn (property presence) - never on the
// value itself - so the source doesn't flip between frames for a player legitimately standing still.
// Before AnimGraph 2 the property is either never populated (GOTV) or holds stale values for everybody but
// the recording player (POV), so it's ignored for everybody but the recording player.
// An unknown network protocol (0, i.e. no file header with a patch version parsed yet) is decided by
// property presence alone.
func (p *Player) isVelocityNetworked(pawnEntity *st.Entity) bool {
	protocol := p.demoInfoProvider.NetworkProtocol()
	if protocol > 0 && protocol < constants.NetworkProtocolAnimGraph2 && !p.isRecordingPlayer() {
		return false
	}

	_, ok := getFloatIfExistsKept(&p.props.velocity[0], pawnEntity, "m_vecVelocity.m_vecX")

	return ok
}

// isRecordingPlayer returns whether the player recorded the (POV) demo.
func (p *Player) isRecordingPlayer() bool {
	slot := p.demoInfoProvider.RecordingPlayerSlot()

	return slot >= 0 && p.state.EntityID-1 == slot
}

// maxVelocity is the default value of the sv_maxvelocity convar, the maximum velocity (per axis, in
// game units per second) the engine allows for any entity.
const maxVelocity = 3500

// positionDeltaVelocity derives the velocity from the position history recorded by recordFramePosition().
//
// Time is measured in server ticks of entity snapshots (see demoInfoProvider.SnapshotTick()), not in-game
// ticks: on POV demos the latter advance in frames without a snapshot and jitter against the snapshots,
// which made the velocity alternate between the real value and zero and produced spikes.
func (p *Player) positionDeltaVelocity(pawnEntity *st.Entity) r3.Vector {
	last, prev := p.positionHistory[0], p.positionHistory[1]
	tick := p.demoInfoProvider.SnapshotTick()

	if !last.valid || last.tick > tick {
		// no history, or the tick went backwards
		return r3.Vector{}
	}

	// While a snapshot is being processed (e.g. in a WeaponFire handler), the pawn's position may or may not
	// be updated yet - use the velocity between the last two samples instead, which lags by one snapshot.
	// Without a new snapshot since the last sample (e.g. a user command frame of a POV demo), the position
	// hasn't changed since, so that's the current velocity as well.
	if p.demoInfoProvider.ProcessingSnapshot() || last.tick == tick {
		return p.velocitySince(prev, last.pos, last.tick, pawnEntity)
	}

	return p.velocitySince(last, pawnEntity.Position(), tick, pawnEntity)
}

// velocitySince returns the average velocity from the reference sample to the given position and tick
// of the same pawn, or a zero vector if they can't be compared.
func (p *Player) velocitySince(ref positionSample, pos r3.Vector, tick int, pawnEntity *st.Entity) r3.Vector {
	tickRate := p.demoInfoProvider.TickRate()

	if tickRate <= 0 || !ref.valid || ref.tick >= tick || ref.pawn != pawnEntity {
		return r3.Vector{}
	}

	if ref.interpFrame != interpolationFrame(pawnEntity) {
		// teleported (e.g. round restart) since the reference sample - not a real movement
		return r3.Vector{}
	}

	dt := float64(tick-ref.tick) / tickRate
	v := pos.Sub(ref.pos).Mul(1 / dt)

	if math.Abs(v.X) > maxVelocity || math.Abs(v.Y) > maxVelocity || math.Abs(v.Z) > maxVelocity {
		// physically impossible, must be a teleport that wasn't flagged as such
		return r3.Vector{}
	}

	return v
}

// startPositionTracking makes the parser record this player's position at the end of every frame,
// used by Velocity() when the velocity isn't networked. Registered at most once per player.
func (p *Player) startPositionTracking(lazy bool) {
	if p.trackingPosition {
		return
	}

	p.trackingPosition = true
	p.recordedTick = -1
	p.demoInfoProvider.TrackFramePosition(p.recordFramePosition, lazy)
}

// recordFramePosition records the pawn position at the end of a frame.
// Returns false once the player's controller entity is gone (disconnect) and recording should stop -
// a reconnect creates a new Player.
func (p *Player) recordFramePosition() (keep bool) {
	// Entities (including the controller and pawn) only change with an entity snapshot,
	// skip frames without one (e.g. the user command frames of POV demos).
	tick := p.demoInfoProvider.SnapshotTick()
	if tick == p.recordedTick {
		return true
	}

	p.recordedTick = tick

	if p.state.Entity == nil || p.demoInfoProvider.FindEntityByID(p.state.Entity.ID()) != p.state.Entity {
		p.positionHistory = [2]positionSample{}
		p.trackingPosition = false

		return false
	}

	pawnEntity := p.PlayerPawnEntity()

	// The position lookup is relatively expensive, skip it when the networked velocity is available anyway.
	if pawnEntity == nil || !isPawnAlive(pawnEntity) || p.isVelocityNetworked(pawnEntity) {
		p.positionHistory = [2]positionSample{}

		return true
	}

	sample := positionSample{
		pos:         pawnEntity.Position(),
		tick:        tick,
		pawn:        pawnEntity,
		interpFrame: interpolationFrame(pawnEntity),
		valid:       true,
	}

	last := p.positionHistory[0]

	switch {
	case last.valid && last.pawn == sample.pawn && sample.tick > last.tick:
		p.positionHistory = [2]positionSample{sample, last}
	default:
		// first sample, new pawn or tick went backwards
		p.positionHistory = [2]positionSample{sample}
	}

	return true
}

// Position returns the in-game coordinates.
// Note: the Z value is not on the player's eye height but instead at his feet.
// See also PositionEyes().
func (p *Player) Position() r3.Vector {
	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity != nil {
		return pawnEntity.Position()
	}

	return r3.Vector{}
}

// PositionEyes returns the best available in-game coordinates for the player's eye position
// and whether the CS2 eye-offset fields were available.
//
// The bool result is true only when the returned vector includes the pawn eye offset. If the pawn
// exists but the eye-offset fields are unavailable, the returned vector is the pawn base position
// and the bool result is false. If there is no pawn, it returns the zero vector and false.
func (p *Player) PositionEyes() (r3.Vector, bool) {
	pawnEntity := p.PlayerPawnEntity()
	if pawnEntity == nil {
		return r3.Vector{}, false
	}

	pos := pawnEntity.Position()

	offset, ok := p.eyePositionOffset(pawnEntity)
	if !ok {
		return pos, false
	}

	return pos.Add(offset), true
}

func getViewOffsetComponent(pawnEntity *st.Entity, component string) (float32, bool) {
	if v, ok := getFloatIfExists(pawnEntity, "m_vecViewOffset."+component); ok {
		return v, true
	}

	return getFloatIfExists(pawnEntity, component)
}

func (p *Player) eyePositionOffset(pawnEntity *st.Entity) (r3.Vector, bool) {
	x, ok := getViewOffsetComponent(pawnEntity, "m_vecX")
	if !ok {
		return r3.Vector{}, false
	}

	y, ok := getViewOffsetComponent(pawnEntity, "m_vecY")
	if !ok {
		return r3.Vector{}, false
	}

	z, ok := getViewOffsetComponent(pawnEntity, "m_vecZ")
	if !ok {
		return r3.Vector{}, false
	}

	return r3.Vector{
		X: float64(x),
		Y: float64(y),
		Z: float64(z),
	}, true
}

// see https://github.com/ValveSoftware/source-sdk-2013/blob/master/mp/src/public/const.h#L146-L188
const (
	flOnGround = 1 << iota
	flDucking
	flAnimDucking
)

// PlayerFlags wraps m_fFlags and provides accessors for the various known flags a player may have set.
type PlayerFlags uint32

// Get returns true if any of the bits of f are set, e.g. 1<<0 for FL_ONGROUND.
// See https://github.com/ValveSoftware/source-sdk-2013/blob/master/mp/src/public/const.h#L146-L188
func (pf PlayerFlags) Get(f PlayerFlags) bool {
	return pf&f != 0
}

// OnGround returns true if the player is touching the ground.
// See m_fFlags FL_ONGROUND https://github.com/ValveSoftware/source-sdk-2013/blob/master/mp/src/public/const.h#L146-L188
func (pf PlayerFlags) OnGround() bool {
	return pf.Get(flOnGround)
}

// Ducking returns true if the player is/was fully crouched.
//
//	Fully ducked: Ducking() && DuckingKeyPressed()
//	Previously fully ducked, unducking in progress: Ducking() && !DuckingKeyPressed()
//	Fully unducked: !Ducking() && !DuckingKeyPressed()
//	Previously fully unducked, ducking in progress: !Ducking() && DuckingKeyPressed()
//
// See m_fFlags FL_DUCKING https://github.com/ValveSoftware/source-sdk-2013/blob/master/mp/src/public/const.h#L146-L188
func (pf PlayerFlags) Ducking() bool {
	return pf.Get(flDucking)
}

// DuckingKeyPressed returns true if the player is holding the crouch key pressed.
//
//	Fully ducked: Ducking() && DuckingKeyPressed()
//	Previously fully ducked, unducking in progress: Ducking() && !DuckingKeyPressed()
//	Fully unducked: !Ducking() && !DuckingKeyPressed()
//	Previously fully unducked, ducking in progress: !Ducking() && DuckingKeyPressed()
//
// See m_fFlags FL_ANIMDUCKING https://github.com/ValveSoftware/source-sdk-2013/blob/master/mp/src/public/const.h#L146-L188
func (pf PlayerFlags) DuckingKeyPressed() bool {
	return pf.Get(flAnimDucking)
}

// Flags returns flags currently set on m_fFlags.
func (p *Player) Flags() PlayerFlags {
	return PlayerFlags(getKept(p.demoInfoProvider, &p.props.flags, p.PlayerPawnEntity(), "m_fFlags", readUint64))
}

// ///////////////////
// Scoreboard stuff //
// ///////////////////

// ClanTag returns the player's individual clan tag (Steam Groups etc.).
func (p *Player) ClanTag() string {
	return getString(p.demoInfoProvider, p.state.Entity, "m_szClan")
}

// CrosshairCode returns the player's crosshair code or an empty string if there isn't one.
func (p *Player) CrosshairCode() string {
	return getString(p.demoInfoProvider, p.state.Entity, "m_szCrosshairCodes")
}

// ViewmodelOffset returns the player's viewmodel offset as a 3D vector (X, Y, Z).
// Returns zero vector if not available (CS:GO demos or player not alive).
func (p *Player) ViewmodelOffset() r3.Vector {
	pawn := p.PlayerPawnEntity()
	if pawn == nil {
		return r3.Vector{}
	}

	return r3.Vector{
		X: float64(getFloat(p.demoInfoProvider, pawn, "m_flViewmodelOffsetX")),
		Y: float64(getFloat(p.demoInfoProvider, pawn, "m_flViewmodelOffsetY")),
		Z: float64(getFloat(p.demoInfoProvider, pawn, "m_flViewmodelOffsetZ")),
	}
}

// ViewmodelFOV returns the player's viewmodel field of view.
// Returns 0 if not available (CS:GO demos or player not alive).
func (p *Player) ViewmodelFOV() float32 {
	pawn := p.PlayerPawnEntity()
	if pawn == nil {
		return 0
	}

	return getFloat(p.demoInfoProvider, pawn, "m_flViewmodelFOV")
}

// Ping returns the players latency to the game server.
func (p *Player) Ping() int {
	return int(getUint64(p.demoInfoProvider, p.state.Entity, "m_iPing"))
}

// Score returns the players score as shown on the scoreboard.
func (p *Player) Score() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_iScore")
}

var (
	// ErrDataNotAvailable is returned if some data is not (yet) available.
	// Reading the same data later during parsing may work.
	ErrDataNotAvailable = errors.New("some data is not (yet) available")

	// ErrNotSupportedByDemo is returned if some data is not supported by the demo, e.g. because the demo is too old.
	ErrNotSupportedByDemo = errors.New("this data is not supported by the demo (this may be because the demo is too old)")
)

// Color returns the players color as shown on the minimap.
// Returns ErrDataNotAvailable if the resource entity does not exist (it may exist later during parsing).
// Returns ErrNotSupportedByDemo if the demo does not support player colors (e.g. very old demos).
func (p *Player) Color() (Color, error) {
	if p.state.Entity == nil {
		return 0, ErrDataNotAvailable
	}

	value, ok := p.state.Entity.PropertyValue("m_iCompTeammateColor")
	if !ok {
		return 0, ErrNotSupportedByDemo
	}

	if value.Any == nil {
		return 0, ErrDataNotAvailable
	}

	return Color(value.Int()), nil
}

// Kills returns the amount of kills the player has as shown on the scoreboard.
func (p *Player) Kills() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pActionTrackingServices.m_iKills")
}

// Deaths returns the amount of deaths the player has as shown on the scoreboard.
func (p *Player) Deaths() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pActionTrackingServices.m_iDeaths")
}

// Assists returns the amount of assists the player has as shown on the scoreboard.
func (p *Player) Assists() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pActionTrackingServices.m_iAssists")
}

// MVPs returns the amount of Most-Valuable-Player awards the player has as shown on the scoreboard.
func (p *Player) MVPs() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_iMVPs")
}

// TotalDamage returns the total health damage done by the player.
func (p *Player) TotalDamage() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pActionTrackingServices.m_iDamage")
}

// UtilityDamage returns the total damage done by the player with grenades.
func (p *Player) UtilityDamage() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pActionTrackingServices.m_iUtilityDamage")
}

// IsPressingButton returns true if the player is currently pressing the given button.
// ! "Button" doesn't refer to the key on the keyboard/mouse but rather to an in-game action such as "move forward", "attack", "jump", etc.
func (p *Player) IsPressingButton(buttonBitMask ButtonBitMask) bool {
	return p.ButtonsPressedState()&buttonBitMask != 0
}

// MoneySpentTotal returns the total amount of money the player has spent in the current match.
func (p *Player) MoneySpentTotal() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pInGameMoneyServices.m_iTotalCashSpent")
}

// MoneySpentThisRound returns the amount of money the player has spent in the current round.
func (p *Player) MoneySpentThisRound() int {
	return getInt(p.demoInfoProvider, p.state.Entity, "m_pInGameMoneyServices.m_iCashSpentThisRound")
}

// purchasesProp is the player pawn's array of purchases, one element per item definition index.
const purchasesProp = "m_pActionTrackingServices.m_weaponPurchasesThisMatch.m_weaponPurchases"

// purchaseProps are the property names of purchasesProp's elements.
// shortcut: elements past 64 are ignored, CS2 has fewer purchasable items; grow it if that changes.
var purchaseProps = func() (names [64]struct{ itemDefIndex, count string }) {
	for i := range names {
		names[i].itemDefIndex = fmt.Sprintf("%s.%04d.m_nItemDefIndex", purchasesProp, i)
		names[i].count = fmt.Sprintf("%s.%04d.m_nCount", purchasesProp, i)
	}

	return names
}()

// Purchases returns how often the player bought each item (weapons, grenades, armor, defuse kit), net of refunds.
// Picked-up items don't count, including ones a teammate bought and dropped. Buying Kevlar + Helmet and upgrading
// to a helmet both count as EqHelmet. Unknown item definition indexes count as EqUnknown.
// The counts are cumulative and kept on the player's pawn: they reset on a match restart and when the player gets
// a new pawn (e.g. on reconnect), and restoring a round backup sets them to the backup's counts.
// Diff two calls, e.g. at RoundStart and RoundEnd, to get the purchases in between.
// Returns a new map on every call, nil if the player has no pawn or the pawn lacks the property.
func (p *Player) Purchases() map[EquipmentType]int {
	pawn := p.PlayerPawnEntity()

	n := getArrayLen(p.demoInfoProvider, pawn, purchasesProp)
	if n < 0 {
		return nil
	}

	res := make(map[EquipmentType]int, n)

	for _, el := range purchaseProps[:min(n, len(purchaseProps))] {
		count := getUint64(p.demoInfoProvider, pawn, el.count)
		if count == 0 {
			continue
		}

		eq, _ := EquipmentTypeByItemIndex(getUint64(p.demoInfoProvider, pawn, el.itemDefIndex))
		res[eq] += int(count) //#nosec G115
	}

	return res
}

// LastPlaceName returns the string value of the player's position.
func (p *Player) LastPlaceName() string {
	return getKept(p.demoInfoProvider, &p.props.lastPlace, p.PlayerPawnEntity(), "m_szLastPlaceName", readString)
}

// IsGrabbingHostage returns true if the player is currently grabbing a hostage.
func (p *Player) IsGrabbingHostage() bool {
	return getBool(p.demoInfoProvider, p.PlayerPawnEntity(), "m_bIsGrabbingHostage")
}

type demoInfoProvider interface {
	IngameTick() int   // current in-game tick, used for IsBlinded()
	TickRate() float64 // in-game tick rate, used for Player.IsBlinded()
	FindPlayerByControllerHandle(handle st.Handle) *Player
	FindPlayerByPawnHandle(handle st.Handle) *Player
	FindWeaponByEntityID(id int) *Equipment
	FindEntityByHandle(handle st.Handle) *st.Entity
	FindEntityByID(id int) *st.Entity
	NetworkProtocol() int     // demo network protocol (patch version), 0 if unknown, used for Player.Velocity()
	RecordingPlayerSlot() int // player slot of the POV demo's recording player, -1 for GOTV demos
	// EagerVelocityTracking returns whether demoinfocs.WithEagerVelocityTracking(true) is set.
	EagerVelocityTracking() bool
	// SnapshotTick returns the server tick of the last entity snapshot (svc_PacketEntities), -1 if none yet.
	// Unlike IngameTick() it only advances with entity data, used for Player.Velocity().
	SnapshotTick() int
	// ProcessingSnapshot returns whether an entity snapshot is currently being applied
	// (e.g. while dispatching events triggered by entity updates).
	ProcessingSnapshot() bool
	// TrackFramePosition registers a function the parser calls at the end of every frame (after FrameDone),
	// until it returns false.
	// lazy is true if tracking was started by a Velocity() call rather than by the config.
	TrackFramePosition(record func() (keep bool), lazy bool)
	// TeamState returns the state of the given team, nil unless it's TeamTerrorists or TeamCounterTerrorists.
	TeamState(team Team) *TeamState
	// PropertyMissing is called when a getter reads a property the entity doesn't have, the getter returns
	// the zero value. The parser dispatches a ParserWarn once per server-class and property.
	// Like the getters' entity reads, it's not safe for concurrent use with parsing or other getters.
	PropertyMissing(entity *st.Entity, name string)
	// EntitiesVersion counts the changes of the entities FindEntityByHandle() and FindEntityByID() find,
	// it's 0 before the first.
	EntitiesVersion() uint64
}

// newPlayer creates a *Player.
func newPlayer(demoInfoProvider demoInfoProvider) *Player {
	pl := &Player{
		demoInfoProvider: demoInfoProvider,
	}

	// demoinfocs.WithEagerVelocityTracking(true): record positions from the start on demos that don't network
	// the velocity, instead of lazily on the first Velocity() call.
	// Not with an unknown protocol (0, i.e. no file header with a patch version parsed yet) - Velocity() still
	// falls back lazily then if the velocity isn't networked.
	if demoInfoProvider != nil && demoInfoProvider.EagerVelocityTracking() &&
		demoInfoProvider.NetworkProtocol() > 0 && demoInfoProvider.NetworkProtocol() < constants.NetworkProtocolAnimGraph2 {
		pl.startPositionTracking(false)
	}

	return pl
}

// PlayerInfo contains information about a player such as their name and SteamID.
// Primarily intended for internal use.
type PlayerInfo struct {
	XUID   uint64 // SteamID64
	Name   string
	UserID int
	GUID   string // Network ID from the player_connect game-event, e.g. "BOT"; empty if the info came from the userinfo string-table
	// Bots
	IsFakePlayer bool
	// HLTV Proxy
	IsHLTV bool
}
