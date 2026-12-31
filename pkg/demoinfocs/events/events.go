// Package events contains all events that can be sent out from demoinfocs.Parser.
//
// Events are generally named in the tense that fits the best for each event.
// E.g. SmokeExpired is in the past tense because it's sent out when the smoke has completely faded away
// while SmokeStart is in the present tense because it's sent out when the smoke starts to bloom.
package events

import (
	"time"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/steamid"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// FrameDone signals that a demo-frame has been processed.
// A frame can contain multiple ticks (usually 2 or 4) if the tv_snapshotrate differs from the tick-rate the game was played at.
type FrameDone struct{}

// POVRecordingPlayerDetected signals that a player started recording the demo locally.
// If this event is dispatched, it means it's a client-side (POV) demo.
type POVRecordingPlayerDetected struct {
	PlayerSlot int
	PlayerInfo cs.PlayerInfo
}

// MatchStart signals that the match has started.
type MatchStart struct{}

// RoundStart signals that a new round has started.
type RoundStart struct {
	TimeLimit int
	FragLimit int
	Objective string
}

// RoundFreezetimeEnd signals that the freeze time is over.
type RoundFreezetimeEnd struct{}

// RoundFreezetimeChanged signals that the freeze time period has changed.
type RoundFreezetimeChanged struct {
	OldIsFreezetime bool
	NewIsFreezetime bool
}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=RoundEndReason -trimprefix=RoundEndReason

// RoundEndReason is the type for the various RoundEndReasonXYZ constants.
//
// See RoundEnd.
type RoundEndReason byte

// RoundEndReason constants give information about why a round ended (Bomb defused, exploded etc.).
const (
	RoundEndReasonStillInProgress      RoundEndReason = 0
	RoundEndReasonTargetBombed         RoundEndReason = 1
	RoundEndReasonVIPEscaped           RoundEndReason = 2
	RoundEndReasonVIPKilled            RoundEndReason = 3
	RoundEndReasonTerroristsEscaped    RoundEndReason = 4
	RoundEndReasonCTStoppedEscape      RoundEndReason = 5
	RoundEndReasonTerroristsStopped    RoundEndReason = 6
	RoundEndReasonBombDefused          RoundEndReason = 7
	RoundEndReasonCTWin                RoundEndReason = 8
	RoundEndReasonTerroristsWin        RoundEndReason = 9
	RoundEndReasonDraw                 RoundEndReason = 10
	RoundEndReasonHostagesRescued      RoundEndReason = 11
	RoundEndReasonTargetSaved          RoundEndReason = 12
	RoundEndReasonHostagesNotRescued   RoundEndReason = 13
	RoundEndReasonTerroristsNotEscaped RoundEndReason = 14
	RoundEndReasonVIPNotEscaped        RoundEndReason = 15
	RoundEndReasonGameStart            RoundEndReason = 16
	RoundEndReasonTerroristsSurrender  RoundEndReason = 17
	RoundEndReasonCTSurrender          RoundEndReason = 18
	RoundEndReasonTerroristsPlanted    RoundEndReason = 19
	RoundEndReasonCTsReachedHostage    RoundEndReason = 20
)

// RoundEnd signals that a round just finished.
// Attention: TeamState.Score() won't be up to date yet after this.
// Add +1 to the winner's score as a workaround.
type RoundEnd struct {
	Message     string
	Reason      RoundEndReason
	Winner      cs.Team
	WinnerState *cs.TeamState // TeamState of the winner. May be nil if it's a draw (Winner == TeamSpectators)
	LoserState  *cs.TeamState // TeamState of the loser. May be nil if it's a draw (Winner == TeamSpectators)
}

// RoundEndOfficial signals that the round has 'officially' ended.
// After RoundEnd and before this players are still able to walk around.
type RoundEndOfficial struct{}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=RoundMVPReason -trimprefix=MVPReason

// RoundMVPReason is the type for the various MVPReasonYXZ constants.
//
// See RoundMVPAnnouncement.
type RoundMVPReason byte

// RoundMVPReasons constants give information about why a player got the MVP award.
const (
	MVPReasonMostEliminations RoundMVPReason = 1
	MVPReasonBombDefused      RoundMVPReason = 2
	MVPReasonBombPlanted      RoundMVPReason = 3
)

// RoundMVPAnnouncement signals the announcement of the last rounds MVP.
type RoundMVPAnnouncement struct {
	Player *cs.Player
	Reason RoundMVPReason
}

// AnnouncementMatchStarted signals that the announcement "Match Started" has been displayed.
type AnnouncementMatchStarted struct{}

// AnnouncementLastRoundHalf signals the last round of the first half.
type AnnouncementLastRoundHalf struct{}

// AnnouncementFinalRound signals the 30th round, not raised if the match ends before that.
type AnnouncementFinalRound struct{}

// AnnouncementWinPanelMatch signals that the 'win panel' has been displayed. I guess that's the final scoreboard.
type AnnouncementWinPanelMatch struct{}

// Footstep occurs when a player makes a footstep.
type Footstep struct {
	Player *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
}

// PlayerTeamChange occurs when a player swaps teams.
type PlayerTeamChange struct {
	Player *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).

	// TeamState of the new team.
	// May be nil if player changed to spectators/unassigned (NewTeam == TeamSpectators || NewTeam == TeamUnassigned).
	NewTeamState *cs.TeamState

	// TeamState of the old team.
	// May be nil if player changed from spectators/unassigned (OldTeam == TeamSpectators || OldTeam == TeamUnassigned).
	OldTeamState *cs.TeamState

	NewTeam cs.Team
	OldTeam cs.Team

	Silent bool
	IsBot  bool
}

// PlayerJump signals that a player has jumped.
type PlayerJump struct {
	Player *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).

	// Position of the player at the moment of the jump. Zero vector if Player is nil.
	Position r3.Vector
}

// PlayerSound signals that a player emitted a sound.
type PlayerSound struct {
	Player   *cs.Player
	Radius   int
	Duration time.Duration
}

// Kill signals that a player has been killed.
//
// If a grenade killed the player, Weapon is the one that was thrown. If it can't be found (e.g. for an inferno whose
// projectile isn't known), it's a new Equipment with a nil Entity(), see ItemEquip.
type Kill struct {
	Weapon            *cs.Equipment
	Victim            *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Killer            *cs.Player // May be nil for world damage (EqWorld) or if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Assister          *cs.Player
	PenetratedObjects int
	IsHeadshot        bool
	AssistedFlash     bool
	KillerBlind       bool
	NoScope           bool
	ThroughSmoke      bool
	Distance          float32
}

// IsWallBang returns true if PenetratedObjects is larger than 0.
func (k Kill) IsWallBang() bool {
	return k.PenetratedObjects > 0
}

// BotTakenOver signals that a player took over a bot.
type BotTakenOver struct {
	Taker *cs.Player
}

// WeaponFire signals that a weapon has been fired.
type WeaponFire struct {
	Shooter *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Weapon  *cs.Equipment
}

// WeaponReload signals that a player started to reload his weapon.
type WeaponReload struct {
	Player *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
}

// GrenadeEvent is the interface for all grenade events (except GrenadeProjectile* events).
// Used to catch the different events with the same handler.
type GrenadeEvent interface {
	Base() GrenadeEventBase
}

// GrenadeEventBase contains the common attributes of grenade events.
// It's never dispatched itself: to handle all grenade events, register a handler for GrenadeEvent.
type GrenadeEventBase struct {
	// GrenadeType is the type of grenade the event is about.
	// For FireGrenadeStart & FireGrenadeExpired it's always EqIncendiary, see Grenade.Type() to tell molotovs and incendiaries apart.
	GrenadeType cs.EquipmentType
	// Grenade is the weapon that was thrown - a per-throw copy of the inventory item, so it's not the same pointer
	// as the one in Player.Weapons() (but has the same UniqueID()).
	// If Projectile is known this is Projectile.WeaponInstance(), otherwise it's the last grenade of
	// GrenadeType thrown by Thrower whose projectile, or the inferno it spawned, still exists (nil if there is none).
	// That may be the wrong one if they have multiple of them in flight / active.
	//
	// Note that Grenade.UniqueID() identifies the weapon entity, not the throw - multiple grenades
	// thrown from the same inventory slot (e.g. two flashbangs) can share it.
	// Use Projectile.UniqueID() to track an individual grenade.
	Grenade *cs.Equipment
	// Projectile is the projectile of the grenade this event is about,
	// i.e. the same instance as in GrenadeProjectileThrow / GrenadeProjectileDestroy and GameState().GrenadeProjectiles().
	// Use Projectile.UniqueID() to follow an individual grenade from throw to effect.
	//
	// For FireGrenadeStart & FireGrenadeExpired, GrenadeEntityID is the entity-ID of the inferno, not of the projectile.
	// The projectile has already been destroyed then and is linked to the inferno by thrower and frame of
	// detonation; it's nil if that link isn't unambiguous (more than one counterpart from the same thrower
	// seen in that frame so far). In POV demos FireGrenadeStart.Projectile is always nil, as the game-event
	// is sent before the inferno entity is created (FireGrenadeExpired is linked); see InfernoStart.Projectile.
	// May also be nil if the projectile entity isn't known (anymore), e.g. events after the end of a round,
	// a recording that started mid-round, or in POV demos for entities outside of the recording player's PVS.
	Projectile      *cs.GrenadeProjectile
	Position        r3.Vector
	Thrower         *cs.Player // May be nil with POV demos or if the demo is partially corrupt (player is 'unconnected', see #156 and #172). Taken from Projectile if the event itself doesn't contain it.
	GrenadeEntityID int
}

// Base returns the GrenadeEventBase itself, used for catching all events with GrenadeEvent.
func (ne GrenadeEventBase) Base() GrenadeEventBase {
	return ne
}

// HeExplode signals the explosion of a HE.
type HeExplode struct {
	GrenadeEventBase
}

// FlashExplode signals the explosion of a Flash.
// It's dispatched once per flashbang, when its projectile is destroyed (Position is the projectile's last position).
// With demoinfocs.WithDisableMimicSource1Events(true) it's dispatched for the flashbang_detonate game-event instead.
type FlashExplode struct {
	GrenadeEventBase
}

// DecoyStart signals the start of a decoy.
type DecoyStart struct {
	GrenadeEventBase
}

// DecoyExpired signals the end of a decoy.
type DecoyExpired struct {
	GrenadeEventBase
}

// SmokeStart signals the start of a smoke (pop).
type SmokeStart struct {
	GrenadeEventBase
}

// SmokeExpired signals that a smoke as completely faded away.
type SmokeExpired struct {
	GrenadeEventBase
}

// FireGrenadeStart signals the start of a molly/incendiary.
// GrenadeType will always be EqIncendiary as it's not networked whether it's an incendiary or molotov.
// The game-event doesn't contain the thrower, Thrower and Grenade are taken from Projectile if it's known.
// May not be triggered with Source 2 demos and contain missing/incorrect data, it's recommended to use InfernoStart instead.
type FireGrenadeStart struct {
	GrenadeEventBase
}

// FireGrenadeExpired signals that all fires of a molly/incendiary have extinguished.
// GrenadeType will always be EqIncendiary as it's not networked whether it's an incendiary or molotov.
// The game-event doesn't contain the thrower, Thrower and Grenade are taken from Projectile if it's known.
// May not be triggered with Source 2 demos and contain missing/incorrect data, it's recommended to use InfernoExpired instead.
type FireGrenadeExpired struct {
	GrenadeEventBase
}

// GrenadeProjectileBounce signals that a nade has just bounced off a wall/floor/ceiling or object.
type GrenadeProjectileBounce struct {
	Projectile *cs.GrenadeProjectile
	BounceNr   int
}

// GrenadeProjectileThrow signals that a nade has just been thrown.
// This is different from WeaponFire because it's sent out when the projectile entity is created.
type GrenadeProjectileThrow struct {
	Projectile *cs.GrenadeProjectile
}

// GrenadeProjectileDestroy signals that a nade entity is being destroyed (i.e. it detonated / expired).
// This is different from the other Grenade events because it's sent out when the projectile entity is destroyed.
//
// Projectiles left over at round_officially_ended are destroyed in ascending entity-ID order,
// which isn't the order they were thrown in (entity IDs are reused).
//
// Mainly useful for getting the full trajectory of the projectile.
type GrenadeProjectileDestroy struct {
	Projectile *cs.GrenadeProjectile
}

// PlayerFlashed signals that a player was flashed.
type PlayerFlashed struct {
	Player     *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Attacker   *cs.Player // May be nil if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Projectile *cs.GrenadeProjectile
}

// FlashDuration returns the duration of the blinding effect.
// This is just a shortcut for Player.BlindDuration(), 0 if Player is nil.
//
// Note: this is the effective-blindness duration (the m_flFlashDuration netprop), not necessarily
// the full window during which the engine considers the player flash-affected. Empirically the
// netprop is cleared to 0 at roughly ~1.4x this value (a fade-out tail), and the engine's
// player_death.assistedflash logic appears to use that wider window. There is no continuous
// remaining-intensity netprop to expose (m_flFlashMaxAlpha is a constant render-opacity cap), so
// time-in-window is the only available signal.
func (e PlayerFlashed) FlashDuration() time.Duration {
	if e.Player == nil {
		return 0
	}

	return e.Player.BlindDuration()
}

// BombEvent is the interface for all bomb events.
// Used to catch the different events with the same handler.
type BombEvent interface {
	Base() BombEventBase
}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=Bombsite -trimprefix=Bombsite

// Bombsite is the type for the BombsiteXYZ constants: the site's letter as a rune ('A', 'B'), or 0 if unknown.
type Bombsite rune

// Bombsite identifiers
const (
	BombsiteUnknown Bombsite = 0
	BombsiteA       Bombsite = 'A'
	BombsiteB       Bombsite = 'B'
)

// BombEventBase contains the common attributes of bomb events.
// It's never dispatched itself: to handle all bomb events, register a handler for BombEvent.
type BombEventBase struct {
	Player *cs.Player // Can be nil with POV demos
}

// Base returns the BombEventBase itself, used for catching all events with BombEvent.
func (be BombEventBase) Base() BombEventBase {
	return be
}

// BombPlantBegin signals the start of a plant.
type BombPlantBegin struct {
	BombEventBase
	Site Bombsite
}

// BombPlantAborted signals the abortion of a plant.
type BombPlantAborted struct {
	BombEventBase
}

// BombPlanted signals that the bomb has been planted.
type BombPlanted struct {
	BombEventBase
	Site Bombsite
}

// BombDefused signals that the bomb has been defused.
type BombDefused struct {
	BombEventBase
	Site Bombsite
}

// BombExplode signals that the bomb has exploded.
type BombExplode struct {
	BombEventBase
	Site Bombsite
}

// BombDefuseStart signals the start of defusing.
type BombDefuseStart struct {
	BombEventBase
	HasKit bool
	Site   Bombsite // The bomb site being defused. Same value as the preceding BombPlanted / following BombDefused.
}

// BombDefuseAborted signals that the defuser aborted the action.
type BombDefuseAborted struct {
	BombEventBase
}

// BombDropped signals that the bomb (C4) has been dropped onto the ground.
// Not fired if it has been dropped to another player (see BombPickup for this).
type BombDropped struct {
	BombEventBase
	// EntityID is the entity-ID of the C4.
	EntityID int
}

// BombPickup signals that the bomb (C4) has been picked up.
type BombPickup struct {
	BombEventBase
}

// HostageRescued signals that a hostage has been rescued.
type HostageRescued struct {
	Player  *cs.Player
	Hostage *cs.Hostage
}

// HostageRescuedAll signals that all hostages have been rescued.
type HostageRescuedAll struct{}

// HostageHurt signals that a hostage has been hurt.
type HostageHurt struct {
	Attacker *cs.Player
	Hostage  *cs.Hostage
}

// HostageKilled signals that a hostage has been killed.
type HostageKilled struct {
	Killer  *cs.Player
	Hostage *cs.Hostage
}

// HostageStateChanged signals that the state of a hostage has changed.
// e.g. being untied, picked up, rescued etc.
// See HostageState for all possible values.
type HostageStateChanged struct {
	OldState cs.HostageState
	NewState cs.HostageState
	Hostage  *cs.Hostage
}

// BulletDamage signals that a bullet did some damage.
// Available only with CS2 demos after the 22/07/2024 update.
// Note: may not be available in all demos - https://github.com/markus-wa/demoinfocs-golang/issues/618
//
// This (and the sibling sub-tick ballistics data such as bullet_impact and TE FireBullets'
// aim-punch/inaccuracy Extra) is gated by the recording configuration: it is emitted in
// match-making / POV / full-tick recordings but not in broadcast-GOTV (e.g. HLTV) streams, where
// the records simply aren't on the wire. The event descriptors appearing in a demo's game-event
// list do not imply the events are emitted. The handler is always wired, so it fires whenever the
// data is present.
type BulletDamage struct {
	Attacker          *cs.Player
	Victim            *cs.Player
	Distance          float32
	DamageDir         r3.Vector
	PenetratedObjects int
	NoScope           bool
	AttackerInAir     bool
}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=HitGroup -trimprefix=HitGroup

// HitGroup is the type for the various HitGroupXYZ constants.
//
// See PlayerHurt.
type HitGroup byte

// HitGroup constants give information about where a player got hit.
// e.g. head, chest, legs etc.
const (
	HitGroupGeneric  HitGroup = 0
	HitGroupHead     HitGroup = 1
	HitGroupChest    HitGroup = 2
	HitGroupStomach  HitGroup = 3
	HitGroupLeftArm  HitGroup = 4
	HitGroupRightArm HitGroup = 5
	HitGroupLeftLeg  HitGroup = 6
	HitGroupRightLeg HitGroup = 7
	HitGroupNeck     HitGroup = 8
	HitGroupGear     HitGroup = 10
)

// PlayerHurt signals that a player has been damaged.
//
// HealthDamage is the raw dmg_health of the game event, HealthDamageTaken the HP the hit actually removed.
// On many demos a hit removes HealthDamage+1 HP (dmg_health is rounded down, the HP loss isn't).
// This depends on the server build and is seen on demos from 2023 to 2026, but not on all of them.
// HealthDamageTaken always equals the victim's actual HP loss, matching the game's own damage stats
// (m_pActionTrackingServices.m_iDamage); HLTV's ADR sums HealthDamage instead. When the demo doesn't
// network the pawn that was hit, it falls back to HealthDamage.
//
// For damage by a grenade, Weapon can be a new Equipment with a nil Entity(), see Kill.
type PlayerHurt struct {
	Victim            *cs.Player // May be nil with POV demos or if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Attacker          *cs.Player // May be nil if the victim is taking world damage (e.g. fall damage) or if the demo is partially corrupt (player is 'unconnected', see #156 and #172).
	Health            int
	Armor             int
	Weapon            *cs.Equipment // May be EqUnknown for world-damage (falling / bomb).
	WeaponString      string        // Wrong for CZ, M4A1-S etc.
	HealthDamage      int
	ArmorDamage       int
	HealthDamageTaken int // HP actually removed: health before the hit minus Health. Excludes over-damage (e.g. if player has 5 health and is hit for 15 damage this would be 5 instead of 15). Falls back to HealthDamage if the hit pawn isn't networked.
	ArmorDamageTaken  int // ArmorDamage excluding over-damage (e.g. if player has 5 armor and is hit for 15 armor damage this would be 5 instead of 15)
	HitGroup          HitGroup
}

// PlayerConnect signals that a player connected.
type PlayerConnect struct {
	Player *cs.Player
}

// BotConnect signals that a bot (a player with SteamID 0) has connected.
// In GOTV demos this includes the GOTV proxy clients (e.g. "SourceTV");
// the PlayerInfo event whose Info.UserID equals Player.UserID() has Info.IsHLTV set for them.
type BotConnect struct {
	Player *cs.Player
}

// PlayerDisconnected signals that a player has disconnected.
type PlayerDisconnected struct {
	Player *cs.Player
}

// PlayerNameChange signals that a player's in-game name (the player controller's m_iszPlayerName) has changed.
// Not dispatched for bots. OldName is the player's previous name.
type PlayerNameChange struct {
	Player  *cs.Player
	OldName string
	NewName string
}

// StringTablePlayerUpdateApplied signals that changed userinfo string-table info has been applied to a player
// (used to map the player to its user-ID). Player.Name() and Player.SteamID64() come from the player controller
// and aren't changed by string-table updates.
type StringTablePlayerUpdateApplied struct {
	Player *cs.Player
}

// SayText signals a chat message. It contains the raw
// network message data for admin / console messages.
// See ChatMessage and SayText2 for player chat messages.
type SayText struct {
	PlayerIndex int // The net-message's player index, -1 if it isn't set
	Text        string
	IsChat      bool // Not sure, from the net-message
	IsChatAll   bool // Seems to always be false, team chat might not be recorded
}

// SayText2 signals a chat message. It just contains the raw network message.
// For player chat messages, ChatMessage may be more interesting.
// Team chat is generally not recorded so IsChatAll will probably always be false.
// See SayText for admin / console messages.
type SayText2 struct {
	EntityIndex int      // Entity-ID of the sender's player controller, see ChatMessage.Sender
	MsgName     string   // The message type, e.g. Cstrike_Chat_All for global chat
	Params      []string // The message's parameters, for Cstrike_Chat_All parameter 1 is the player and 2 the message for example
	IsChat      bool     // Not sure, from the net-message
	IsChatAll   bool     // Seems to always be false, team chat might not be recorded
}

// TickRateInfoAvailable signals that the tick-rate information has been received via CSVCMsg_ServerInfo.
// This can be useful for corrupt demo headers where the tick-rate is missing in the beginning of the demo.
type TickRateInfoAvailable struct {
	TickRate float64       // See Parser.TickRate()
	TickTime time.Duration // See Parser.TickTime()
}

// ChatMessage signals a player generated chat message.
// Since team chat is generally not recorded IsChatAll will probably always be false.
// See SayText for admin / console messages and SayText2 for raw network package data.
type ChatMessage struct {
	Sender    *cs.Player
	Text      string
	IsChatAll bool
}

// RankUpdate signals the new rank. Not sure if this
// only occurs if the rank changed.
type RankUpdate struct {
	SteamID32  uint32 // 32-bit variant of the SteamID. See https://developer.valvesoftware.com/wiki/SteamID
	RankChange float32
	RankOld    int
	RankNew    int
	WinCount   int
	Player     *cs.Player // may be nil if the player has already disconnected
}

// SteamID64 converts SteamID32 to the 64-bit SteamID variant and returns the result.
// See https://developer.valvesoftware.com/wiki/SteamID
func (ru RankUpdate) SteamID64() uint64 {
	return steamid.To64(ru.SteamID32)
}

// OtherDeath signals that there has occurred a death of something that is not a player.
// For example chickens.
//
// This event has two producers with different field coverage and a different OtherType vocabulary:
//   - CS:GO / CS2 match-server SourceTV "other_death": all fields populated; OtherType is the game's
//     type string (e.g. "chicken").
//   - CS2 broadcast-GOTV "entity_killed": only Killer, OtherType, OtherID, OtherPosition and
//     InflictorType are populated; OtherType is the entity's server-class name (e.g. "CChicken"), and
//     Weapon / PenetratedObjects / NoScope / KillerBlind / ThroughSmoke are zero (indistinguishable
//     from genuine zeros, so IsWallBang() is always false here).
type OtherDeath struct {
	Killer            *cs.Player // May be nil
	Weapon            *cs.Equipment
	PenetratedObjects int
	NoScope           bool
	KillerBlind       bool
	ThroughSmoke      bool

	OtherType     string
	OtherID       int32
	OtherPosition r3.Vector

	// InflictorType is the server-class name of the entity that caused the death - e.g.
	// "CCSPlayerPawn" (bullet), "CInferno" (fire), "CHEGrenadeProjectile" (HE), "CPlantedC4" (bomb).
	// Populated only on the CS2 entity_killed path; empty on source1 other_death.
	InflictorType string
}

// IsWallBang returns true if PenetratedObjects is larger than 0.
// It's always false for deaths from the "entity_killed" game-event, see OtherDeath.
func (od OtherDeath) IsWallBang() bool {
	return od.PenetratedObjects > 0
}

// ItemEquip signals an item was equipped.
// This event is not available in all demos.
//
// Weapon is the player's equipment if they have it, see Player.Weapons().
// Otherwise it's a new Equipment with a nil Entity() and a new UniqueID() for every event,
// that isn't part of GameState().Weapons().
// That's the case for most items in POV demos, and for armor and defuse kits in all demos.
type ItemEquip struct {
	Player *cs.Player
	Weapon *cs.Equipment
}

// ItemPickup signals an item was bought or picked up.
// This event is not available in all demos.
//
// Weapon can be a new Equipment with a nil Entity(), see ItemEquip.
type ItemPickup struct {
	Player *cs.Player
	Weapon *cs.Equipment
}

// VoteCast signals that a player cast a vote in a call-vote (e.g. surrender, kick, pause).
// This event is not available in all demos.
type VoteCast struct {
	Player     *cs.Player // May be nil if the voter can't be resolved.
	VoteOption int        // 0-based index of the chosen option (0 = the first option, typically "Yes").
	Team       cs.Team    // Team the vote applies to.
}

// ItemDrop signals an item was dropped.
// This event is not available in all demos.
//
// Weapon can be a new Equipment with a nil Entity(), see ItemEquip.
type ItemDrop struct {
	Player *cs.Player
	Weapon *cs.Equipment
}

// DataTablesParsed signals that the datatables were parsed.
// You can use the Parser.ServerClasses() after this event to register update notification on entities & properties.
type DataTablesParsed struct{}

// StringTableCreated signals that a string table was created via net message.
// Can be useful for figuring out when player-info is available via Parser.GameState().Participants().
// E.g. after the table 'userinfo' has been created the player-data should be available after the next FrameDone.
// The reason it's not immediately available is because we need to do some post-processing to prep that data after a tick has finished.
type StringTableCreated struct {
	TableName string
}

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=WarnType -trimprefix=WarnType

// WarnType identifies a kind of warning for the ParserWarn event.
type WarnType int

const (
	WarnTypeUndefined                     WarnType = iota
	WarnTypeBombsiteUnknown                        // may occur on de_grind for bombsite B as the bounding box of the bombsite is wrong
	WarnTypeTeamSwapPlayerNil                      // TODO: figure out why this happens
	WarnTypeGameEventBeforeDescriptors             // may occur in POV demos
	WarnTypeUnknownDemoCommandMessageType          // occurs when a demo-command message type is unknown (the protobuf messages probably need to be updated) - contact a maintainer
	WarnTypeUnknownEquipmentIndex
	WarnTypeMissingItemDefinitionIndex
	WarnTypeStringTableParsingFailure // Should happen only with CS2 POV demos
	WarnTypePacketEntitiesPanic       // A PacketEntities net-message couldn't be decoded and was skipped, see demoinfocs.WithIgnorePacketEntitiesPanic()
	WarnTypeUnknownProtobufMessage
	// WarnTypeUserCommandDeltaDecodeFailed occurs when a delta-encoded user command (CMsgServerUserCmd.delta_data) can't be decoded.
	WarnTypeUserCommandDeltaDecodeFailed
	// WarnTypeUserCommandBaselineMissing occurs when a delta arrives without a prior full command.
	WarnTypeUserCommandBaselineMissing
	// WarnTypeUserCommandBaselineMismatch occurs when a delta's command number is lower than that of the player's current command.
	WarnTypeUserCommandBaselineMismatch

	WarnTypeUnknownGrenadeModel // a grenade projectile's model hash isn't in the item->model map (e.g. a post-patch model variant)

	// WarnTypeMissingNetMessageDecryptionKey occurs when encrypted net-messages are encountered and the decryption key is missing.
	// See demoinfocs.WithNetMessageDecryptionKey()
	WarnTypeMissingNetMessageDecryptionKey

	// WarnTypeCantReadEncryptedNetMessage occurs when an encrypted net-message can't be decrypted even though the decryption key is set.
	// May occur because the decryption key used is incorrect.
	// See demoinfocs.WithNetMessageDecryptionKey()
	WarnTypeCantReadEncryptedNetMessage

	// WarnTypeVelocityTrackingStartedLazily occurs (once per parse) when Player.Velocity() starts recording
	// positions for a player on a demo that doesn't network the player velocity. Velocity() returns a zero
	// vector for that player until the next entity snapshot has been applied; use
	// demoinfocs.WithEagerVelocityTracking(true) to record from the start.
	WarnTypeVelocityTrackingStartedLazily

	// WarnTypeBrokenFullPacket occurs when the content of a DEM_FullPacket frame can't be decoded (corrupt compression,
	// protobuf or embedded net-messages), it's skipped. Some Valve matchmaking demos (~10% in 2023) contain one,
	// the game skips them as well, see https://github.com/markus-wa/demoinfocs-golang/issues/409.
	// Skipping drops the whole full packet, incl. its embedded string tables and entity snapshot (like the game does).
	// Full packets are snapshots of the game state that's also sent with the regular packets: in the demos we tested,
	// skipping one didn't change any other event - but that may not hold for all demos, especially if the very first
	// full packet is broken (string tables and entities may then be missing until they're sent again).
	// The frame is still counted (FrameDone is dispatched), ParserWarn.Err is a *demoinfocs.DecodeError.
	// Only a full packet whose raw payload size (in the frame header) exceeds the frame size limit isn't skipped:
	// that size is corrupt, so the rest of the demo can't be read, and parsing fails with demoinfocs.ErrDecodeFailed
	// like for other frames. A decoded (snappy) length over the limit is broken content and is skipped like the other variants.
	WarnTypeBrokenFullPacket

	// WarnTypeMissingProperty occurs (once per server-class and property) when a cs getter, e.g.
	// Player.ViewmodelFOV(), reads a property the demo doesn't have; the getter returns the zero value.
	// Expected for properties newer than the demo (e.g. viewmodel props in 2023 demos), otherwise the
	// property may have been renamed in a game update. ParserWarn.Err is a *sendtables.PropertyNotFoundError.
	WarnTypeMissingProperty

	// WarnTypeUnknownGameEvent occurs when a game-event has no handler entry, i.e. its name is new to this parser version.
	// The event is still dispatched as GenericGameEvent.
	WarnTypeUnknownGameEvent

	// WarnTypeXUIDParsingFailure occurs when the XUID of a player can't be parsed from the networkid of a player_connect game-event,
	// the XUID is then 0. ParserWarn.Err is the parse error.
	WarnTypeXUIDParsingFailure

	// WarnTypeUnknownSayText2MsgName occurs when a SayText2 net-message has an unknown MsgName.
	// No ChatMessage is dispatched for it, the SayText2 event still is.
	WarnTypeUnknownSayText2MsgName

	// WarnTypeRankUpdateUnknownPlayer occurs when a rank update is for a player (by SteamID32) the parser doesn't know.
	// The RankUpdate event is still dispatched, with a nil Player.
	WarnTypeRankUpdateUnknownPlayer

	// WarnTypeBrokenGameEvent occurs when a game-event doesn't match the game-event descriptors:
	// its ID has no descriptor, or it has fewer keys than its descriptor. The event is skipped, no GenericGameEvent is dispatched.
	WarnTypeBrokenGameEvent
)

// ParserWarn signals that a non-fatal problem occurred during parsing.
type ParserWarn struct {
	Message string
	Type    WarnType
	Err     error // The underlying error, if any (e.g. a *demoinfocs.DecodeError for WarnTypePacketEntitiesPanic)
}

// GenericGameEvent signals any game-event.
// It contains the raw data as received from the net-message.
//
// Data and its values are shared with the parser, which reads some of them again at the end of the frame.
// They must not be modified, as that changes the events that are dispatched afterwards.
// Use maps.Clone() (and proto.Clone() for the values) to get a copy that can be modified.
type GenericGameEvent struct {
	Name string
	Data map[string]*msg.CMsgSource1LegacyGameEventKeyT
}

// InfernoStart signals that the fire of a incendiary or Molotov is starting.
// This is different from the FireGrenadeStart because it's sent out when the inferno entity is created instead of on the game-event
// (at the end of the frame it was created in, so the projectile it was spawned from can be linked).
type InfernoStart struct {
	Inferno *cs.Inferno
	// Projectile is the molotov / incendiary projectile the inferno was spawned from.
	// May be nil, see GrenadeEventBase.Projectile.
	Projectile *cs.GrenadeProjectile
}

// InfernoFireOut signals that all fires of an inferno (incendiary/Molotov) have gone out, i.e.
// Inferno.Fires().Active() first reached zero. Unlike InfernoExpired - which fires when the inferno
// entity is destroyed, seconds later - this marks the actual flame-out / smoke-extinguish moment.
type InfernoFireOut struct {
	Inferno *cs.Inferno
}

// InfernoExpired signals that the inferno (incendiary/Molotov) entity has been removed.
//
// Note: this fires when the CInferno entity is destroyed - roughly the entity's lifetime (~20s) or
// round end - NOT when the fire actually goes out. For the true flame-out / smoke-extinguish moment
// use InfernoFireOut instead.
// This is different from the FireGrenadeExpired event because it's sent out when the inferno entity is destroyed instead of on the game-event.
//
// Infernos left over at round_officially_ended expire in ascending entity-ID order, after the leftover projectiles,
// which isn't the order they were started in (entity IDs are reused).
//
// Mainly useful for getting the final area of an inferno.
type InfernoExpired struct {
	Inferno *cs.Inferno
	// Projectile is the molotov / incendiary projectile the inferno was spawned from.
	// May be nil, see GrenadeEventBase.Projectile.
	Projectile *cs.GrenadeProjectile
}

// ScoreUpdated signals that the score of one of the teams has been updated.
// It has been observed that some demos do not always trigger the RoundEnd event as one would expect.
//
// ScoreUpdated can be used to circumvent missing RoundEnd events in some cases, as (we assume) it is required in order to show the correct score in-game.
type ScoreUpdated struct {
	OldScore  int
	NewScore  int
	TeamState *cs.TeamState
}

// GamePhaseChanged signals that the game phase has changed. This event is for advanced usage, as more
// user friendly events are available for important game phase changes, such as TeamSideSwitch and GameHalfEnded.
type GamePhaseChanged struct {
	OldGamePhase cs.GamePhase
	NewGamePhase cs.GamePhase
}

// TeamSideSwitch signals that teams are switching sides, i.e. swapping between T and CT.
// TeamSideSwitch is usually dispatched in the beginning of a round, just before RoundStart.
type TeamSideSwitch struct {
}

// GameHalfEnded signals that the currently ongoing game half has ended.
// GameHalfEnded is usually dispatched in the end of a round, just before RoundEndOfficial.
type GameHalfEnded struct {
}

// MatchStartedChanged signals that the value of data table DT_GameRulesProxy.m_bHasMatchStarted has changed
// This can be useful for some demos where the MatchStart event is not sent.
type MatchStartedChanged struct {
	OldIsStarted bool
	NewIsStarted bool
}

// IsWarmupPeriodChanged signals that the value of data table DT_GameRulesProxy.m_bIsWarmupPeriod has changed.
// This can be useful to ignore things that happen during the warmup.
type IsWarmupPeriodChanged struct {
	OldIsWarmupPeriod bool
	NewIsWarmupPeriod bool
}

// PlayerSpottersChanged signals that a player's spotters (other players that can se him) changed.
type PlayerSpottersChanged struct {
	Spotted *cs.Player
}

// PlayerButtonsStateUpdate signals that a player's buttons state (pressed buttons) has been updated.
type PlayerButtonsStateUpdate struct {
	Player       *cs.Player
	ButtonsState cs.ButtonBitMask
}

// UserCmd signals that a complete CS2 user command was reconstructed from a
// CMsgServerUserCmd full payload or delta_data. Command contains the merged
// snapshot, including buttons, mouse movement, weapon selection, view angles,
// movement, subtick moves, and input history. Player may be nil when the demo
// does not yet have a player object for the command's slot.
//
// Command is the decoder's baseline for the player's next delta, it must not be modified.
// Use proto.Clone() to get a copy that can be modified.
type UserCmd struct {
	Player             *cs.Player
	PlayerSlot         int32
	CommandNumber      int32
	ServerTickExecuted int32
	ClientTick         int32
	Command            *msg.CSGOUserCmdPB
}

// ConVarsUpdated signals that ConVars/CVars have been updated.
// See GameRules.ConVars().
type ConVarsUpdated struct {
	UpdatedConVars map[string]string
}

// PlayerInfo signals that basic player information was read via stringtables (or the player_connect game-event).
// Only dispatched when the information for a slot changes, not for identical re-sends.
// Info.Name is the Steam name, which may differ from the in-game Player.Name() (e.g. on FACEIT).
type PlayerInfo struct {
	// Index is the player's slot for info from the userinfo string-table (in regular demos the controller's
	// entity ID - 1), and the user ID as in Info.UserID for info from the player_connect game-event.
	Index int
	Info  cs.PlayerInfo
}

// OvertimeNumberChanged signals that the number of overtime periods has changed.
type OvertimeNumberChanged struct {
	OldCount int
	NewCount int
}

// ItemRefund signals a player was refunded for an item.
// Available with CS2 demos only.
type ItemRefund struct {
	Player *cs.Player
	Weapon *cs.Equipment
}

// TeamClanNameUpdated signals that a team's clan name has been changed.
type TeamClanNameUpdated struct {
	OldName   string
	NewName   string
	TeamState *cs.TeamState
}
