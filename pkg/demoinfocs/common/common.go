// Package common contains common types, constants and functions used over different demoinfocs packages.
//
// Getters that read an entity property the demo doesn't have (e.g. Player.ViewmodelFOV() on 2023 demos)
// return the zero value, the parser then dispatches events.ParserWarn with events.WarnTypeMissingProperty
// once per server-class and property.
package common

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=Team -trimprefix=Team

// Team is the type for the various TeamXYZ constants.
type Team byte

// Team constants give information about which team a player is on.
const (
	TeamUnassigned        Team = 0
	TeamSpectators        Team = 1
	TeamTerrorists        Team = 2
	TeamCounterTerrorists Team = 3
)

// GrenadeProjectile is a grenade thrown intentionally by a player. It is used to track grenade projectile
// positions between the time at which they are thrown and until they detonate.
type GrenadeProjectile struct {
	entity           *st.Entity
	state            commonbridge.GrenadeProjectileState // parser state, set by package demoinfocs
	demoInfoProvider demoInfoProvider

	// uniqueID is used to distinguish different grenades (which potentially have the same, reused entityID) from each other.
	uniqueID UniqueID
}

// Entity returns the projectile's game entity.
func (g *GrenadeProjectile) Entity() *st.Entity {
	return g.entity
}

// WeaponInstance returns the thrown grenade weapon.
func (g *GrenadeProjectile) WeaponInstance() *Equipment {
	wep, _ := g.state.WeaponInstance.(*Equipment)

	return wep
}

// Thrower returns the player who threw the grenade, even if they picked it up from someone else.
// If the thrower can't be resolved anymore (e.g. after a disconnect) it's the last one that could be, which may be nil.
func (g *GrenadeProjectile) Thrower() *Player {
	// a closure, so a nil provider (e.g. in mocks) isn't dereferenced unless there's a handle to look up
	findThrower := func(handle uint64) *Player { return g.demoInfoProvider.FindPlayerByPawnHandle(handle) }

	if thrower := playerByHandleProp(g.entity, "m_hThrower", findThrower); thrower != nil {
		return thrower
	}

	thrower, _ := g.state.Thrower.(*Player)

	return thrower
}

// Trajectory returns a copy of all known locations of the projectile and the points in time
// up to the current point.
func (g *GrenadeProjectile) Trajectory() []TrajectoryEntry {
	trajectory, _ := g.state.Trajectory.([]TrajectoryEntry)

	return slices.Clone(trajectory)
}

// Position returns the current position of the grenade projectile in world coordinates.
func (g *GrenadeProjectile) Position() r3.Vector {
	return g.entity.Position()
}

func getVelocityComponent(entity *st.Entity, component string) (float32, bool) {
	if v, ok := getFloatIfExists(entity, "m_vecVelocity."+component); ok {
		return v, true
	}

	return getFloatIfExists(entity, component)
}

// Velocity returns the projectile's velocity.
// Returns a zero vector if the velocity is not networked.
//
// Note: on CS2 broadcast/GOTV demos the m_vecVelocity property is not present on grenade
// projectile entities and this returns a zero vector. The throw kinematics are instead captured
// at entity creation via m_vInitialVelocity / m_vInitialPosition; use those for release velocity.
func (g *GrenadeProjectile) Velocity() r3.Vector {
	x, okX := getVelocityComponent(g.entity, "m_vecX")
	y, okY := getVelocityComponent(g.entity, "m_vecY")
	z, okZ := getVelocityComponent(g.entity, "m_vecZ")

	if !okX || !okY || !okZ {
		return r3.Vector{}
	}

	return r3.Vector{
		X: float64(x),
		Y: float64(y),
		Z: float64(z),
	}
}

// UniqueID returns the unique id of the grenade, see [UniqueID] for its guarantees.
//
// Unlike WeaponInstance().UniqueID(), which identifies the thrown weapon (and may be shared by
// multiple throws), this identifies an individual thrown grenade. Grenade events (see events.GrenadeEventBase.Projectile)
// refer to the same projectile, so it can be used to follow a grenade from throw to effect.
func (g *GrenadeProjectile) UniqueID() UniqueID {
	return g.uniqueID
}

// NewGrenadeProjectile creates a grenade projectile for the entity and sets the Unique-ID.
// thrower is the player who threw it, as known when the projectile is created (may be nil).
//
// The id must come from the creating Parser's unique-id source so that it is unique within that
// parse and reproducible across parses of the same demo.
//
// For tests and mocks; parser wiring is internal and not covered by API stability guarantees.
func NewGrenadeProjectile(demoInfoProvider demoInfoProvider, entity *st.Entity, thrower *Player, id UniqueID) *GrenadeProjectile {
	return &GrenadeProjectile{
		entity:           entity,
		state:            commonbridge.GrenadeProjectileState{Thrower: thrower},
		demoInfoProvider: demoInfoProvider,
		uniqueID:         id,
	}
}

// Bomb tracks the bomb's position, and the player carrying it, if any.
type Bomb struct {
	state commonbridge.BombState // parser state, set by package demoinfocs
}

// Carrier returns the player carrying the bomb (the CC4's m_hOwnerEntity), nil if nobody carries it.
func (b *Bomb) Carrier() *Player {
	if b.state.C4 == nil {
		return nil
	}

	return playerByHandleProp(b.state.C4, "m_hOwnerEntity", b.state.Provider.(demoInfoProvider).FindPlayerByPawnHandle)
}

// Position returns the current position of the bomb:
// the planted bomb's position, the position of the player carrying it, or the position of the dropped bomb.
func (b *Bomb) Position() r3.Vector {
	if b.state.PlantedC4 != nil {
		return b.state.PlantedC4.Position()
	}

	if carrier := b.Carrier(); carrier != nil {
		return carrier.Position()
	}

	if b.state.C4 != nil {
		return b.state.C4.Position()
	}

	return b.state.LastPosition
}

// TeamState contains a team's ID, score, clan name & country flag.
type TeamState struct {
	team             Team
	membersCallback  func(Team) []*Player
	demoInfoProvider demoInfoProvider
	entity           *st.Entity // CCSTeam, set by package demoinfocs
	opponent         *TeamState
}

// Entity returns the team's game entity (CCSTeam), nil until it's known.
func (ts *TeamState) Entity() *st.Entity {
	return ts.entity
}

// Opponent returns the Terrorist TeamState for CTs and the CT TeamState for Terrorists.
func (ts *TeamState) Opponent() *TeamState {
	return ts.opponent
}

// Team returns the team for which the TeamState contains data.
func (ts *TeamState) Team() Team {
	return ts.team
}

// ID returns the team ID, this stays the same even after switching sides.
func (ts *TeamState) ID() int {
	return int(getUint64(ts.demoInfoProvider, ts.entity, "m_iTeamNum"))
}

// Score returns the current score of the team (usually 0-16 without overtime).
func (ts *TeamState) Score() int {
	return getInt(ts.demoInfoProvider, ts.entity, "m_iScore")
}

// ClanName returns the team name (e.g. Fnatic).
func (ts *TeamState) ClanName() string {
	return getString(ts.demoInfoProvider, ts.entity, "m_szClanTeamname")
}

// Flag returns the flag code (e.g. DE, FR, etc.).
//
// Watch out, in some demos this is upper-case and in some lower-case.
func (ts *TeamState) Flag() string {
	return getString(ts.demoInfoProvider, ts.entity, "m_szTeamFlagImage")
}

// Members returns the players that are members of the team.
// Returns a new slice on every call.
func (ts *TeamState) Members() []*Player {
	return ts.membersCallback(ts.team)
}

// CurrentEquipmentValue returns the cumulative value of all equipment currently owned by the members of the team.
func (ts *TeamState) CurrentEquipmentValue() int {
	var value int

	for _, pl := range ts.Members() {
		value += pl.EquipmentValueCurrent()
	}

	return value
}

// RoundStartEquipmentValue returns the cumulative value of all equipment owned by the members of the team at the start of the current round.
func (ts *TeamState) RoundStartEquipmentValue() int {
	var value int

	for _, pl := range ts.Members() {
		value += pl.EquipmentValueRoundStart()
	}

	return value
}

// FreezeTimeEndEquipmentValue returns the cumulative value of all equipment owned by the members of the team at the end of the freeze-time of the current round.
func (ts *TeamState) FreezeTimeEndEquipmentValue() int {
	var value int

	for _, pl := range ts.Members() {
		value += pl.EquipmentValueFreezeTimeEnd()
	}

	return value
}

// MoneySpentThisRound returns the total amount of cash spent by the whole team in the current round.
func (ts *TeamState) MoneySpentThisRound() int {
	var value int

	for _, pl := range ts.Members() {
		value += pl.MoneySpentThisRound()
	}

	return value
}

// MoneySpentTotal returns the total amount of cash spent by the whole team during the whole game up to the current point.
func (ts *TeamState) MoneySpentTotal() int {
	var value int

	for _, pl := range ts.Members() {
		value += pl.MoneySpentTotal()
	}

	return value
}

// NewTeamState creates a new TeamState with the given Team, members callback function and opponent.
//
// For tests and mocks; parser wiring is internal and not covered by API stability guarantees.
func NewTeamState(team Team, membersCallback func(Team) []*Player, demoInfoProvider demoInfoProvider, opponent *TeamState) TeamState {
	return TeamState{
		team:             team,
		membersCallback:  membersCallback,
		demoInfoProvider: demoInfoProvider,
		opponent:         opponent,
	}
}

// TrajectoryEntry represents the location of a grenade's trajectory at a specific point in time.
type TrajectoryEntry struct {
	Tick     int
	Position r3.Vector
	FrameID  int
	Time     time.Duration
}

// ParseSteamID32 converts a Steam-ID in text format to a 32-bit variant.
// See https://developer.valvesoftware.com/wiki/SteamID
func ParseSteamID32(steamID string) (uint32, error) {
	steamID = strings.TrimSuffix(steamID, "]") // Source 2 has [U:1:397560266] instead of STEAM_0:1:198780133

	arr := strings.Split(steamID, ":")

	if len(arr) != 3 {
		return 0, fmt.Errorf("SteamID '%s' not well formed", steamID)
	}

	Y, err := strconv.ParseUint(arr[1], 10, 32)
	if err != nil {
		return 0, err
	}

	Z, err := strconv.ParseUint(arr[2], 10, 32)
	if err != nil {
		return 0, err
	}

	return uint32((Z << 1) + Y), nil
}

const steamID64IndividualIdentifier = 0x0110000100000000

// ConvertSteamID32To64 converts a Steam-ID in 32-bit format to a 64-bit variant.
// See https://developer.valvesoftware.com/wiki/SteamID
func ConvertSteamID32To64(steamID32 uint32) uint64 {
	return steamID64IndividualIdentifier + uint64(steamID32)
}

// ConvertSteamID64To32 converts a Steam-ID in 64-bit format to a 32-bit variant.
// See https://developer.valvesoftware.com/wiki/SteamID
func ConvertSteamID64To32(steamID64 uint64) uint32 {
	return uint32(steamID64 - steamID64IndividualIdentifier)
}

// Color is the type for the various colors constants.
type Color int

// Color constants give information about which color a player has.
const (
	Grey Color = iota - 1
	Yellow
	Purple
	Green
	Blue
	Orange
)

var strColors = map[Color]string{
	Grey:   "Grey",
	Yellow: "Yellow",
	Purple: "Purple",
	Green:  "Green",
	Blue:   "Blue",
	Orange: "Orange",
}

func (c Color) String() string {
	if _, exists := strColors[c]; !exists {
		return "Unknown-Color"
	}

	return strColors[c]
}

// ButtonBitMask represents the bitmask for player button states.
type ButtonBitMask uint64

// https://github.com/SteamDatabase/GameTracking-CS2/blob/master/DumpSource2/schemas/client/InputBitMask_t.h
const (
	ButtonNone          ButtonBitMask = 0x0
	ButtonAttack        ButtonBitMask = 0x1
	ButtonJump          ButtonBitMask = 0x2
	ButtonDuck          ButtonBitMask = 0x4
	ButtonForward       ButtonBitMask = 0x8
	ButtonBack          ButtonBitMask = 0x10
	ButtonUse           ButtonBitMask = 0x20
	ButtonTurnLeft      ButtonBitMask = 0x80
	ButtonTurnRight     ButtonBitMask = 0x100
	ButtonMoveLeft      ButtonBitMask = 0x200
	ButtonMoveRight     ButtonBitMask = 0x400
	ButtonAttack2       ButtonBitMask = 0x800
	ButtonReload        ButtonBitMask = 0x2000
	ButtonSpeed         ButtonBitMask = 0x10000
	ButtonJoyAutoSprint ButtonBitMask = 0x20000
	ButtonUseOrReload   ButtonBitMask = 0x100000000
	ButtonScore         ButtonBitMask = 0x200000000
	ButtonZoom          ButtonBitMask = 0x400000000
	ButtonLookAtWeapon  ButtonBitMask = 0x800000000
)

var buttonNames = []struct {
	button ButtonBitMask
	name   string
}{
	{ButtonAttack, "Attack"},
	{ButtonJump, "Jump"},
	{ButtonDuck, "Duck"},
	{ButtonForward, "Forward"},
	{ButtonBack, "Back"},
	{ButtonUse, "Use"},
	{ButtonTurnLeft, "TurnLeft"},
	{ButtonTurnRight, "TurnRight"},
	{ButtonMoveLeft, "MoveLeft"},
	{ButtonMoveRight, "MoveRight"},
	{ButtonAttack2, "Attack2"},
	{ButtonReload, "Reload"},
	{ButtonSpeed, "Speed"},
	{ButtonJoyAutoSprint, "JoyAutoSprint"},
	{ButtonUseOrReload, "UseOrReload"},
	{ButtonScore, "Score"},
	{ButtonZoom, "Zoom"},
	{ButtonLookAtWeapon, "LookAtWeapon"},
}

// String returns the names of the pressed buttons joined by '|', e.g. "Attack|Jump".
// Unknown bits are appended in hex, e.g. "Duck|0x40".
func (b ButtonBitMask) String() string {
	if b == ButtonNone {
		return "None"
	}

	var names []string

	for _, bn := range buttonNames {
		if b&bn.button != 0 {
			names = append(names, bn.name)
			b &^= bn.button
		}
	}

	if b != 0 {
		names = append(names, fmt.Sprintf("%#x", uint64(b)))
	}

	return strings.Join(names, "|")
}
