package cstest

import (
	"sync/atomic"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/steamid"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// PlayerOption sets state of a Player.
type PlayerOption func(*playerSpec)

type playerSpec struct {
	name      string
	teamState *cs.TeamState
	health    int
	steamID64 uint64
}

// Name sets the player's Name().
func Name(name string) PlayerOption {
	return func(s *playerSpec) { s.name = name }
}

// Team puts the player in the team of ts, one of the TeamStates from Teams(): Team() is ts.Team(),
// TeamState() is ts and the player is one of ts.Members().
func Team(ts *cs.TeamState) PlayerOption {
	return func(s *playerSpec) { s.teamState = ts }
}

// Health sets the player's Health(). The player is alive (IsAlive()) if it's above 0.
func Health(health int) PlayerOption {
	return func(s *playerSpec) { s.health = health }
}

// SteamID64 sets the player's SteamID64(). 0 makes the player a bot (IsBot()).
func SteamID64(id uint64) PlayerOption {
	return func(s *playerSpec) { s.steamID64 = id }
}

var (
	lastEntityID  atomic.Int64
	lastSteamID32 atomic.Uint32
)

// Player returns a connected player with the given options. Without options it has no Name(), no team
// (TeamUnassigned), 100 Health() and a SteamID64() that's unique within the process (not a bot).
//
// It has a player controller and pawn entity, each with an EntityID() unique within the process.
func Player(opts ...PlayerOption) *cs.Player {
	spec := playerSpec{health: 100, steamID64: steamid.To64(lastSteamID32.Add(1))}
	for _, opt := range opts {
		opt(&spec)
	}

	team := cs.TeamUnassigned
	if spec.teamState != nil {
		team = spec.teamState.Team()
	}

	lifeState := uint64(0) // LIFE_ALIVE
	if spec.health <= 0 {
		lifeState = 2 // LIFE_DEAD
	}

	pawn := stfake.NewPawn(int(lastEntityID.Add(1)),
		stfake.P("m_iHealth", int32(spec.health)),
		stfake.P("m_lifeState", lifeState),
		stfake.P("m_fFlags", uint64(1)), // FL_ONGROUND, so IsAirborne() and Flags().OnGround() agree
	)
	pawnHandle := uint64(pawn.ID())
	controller := stfake.New(stfake.Spec{
		Class: "CCSPlayerController",
		ID:    int(lastEntityID.Add(1)),
		Props: []stfake.Prop{
			stfake.P("m_iTeamNum", uint64(team)),
			stfake.P("m_iConnected", uint32(0)), // connected
			stfake.P("m_hPawn", pawnHandle),
			stfake.P("m_hPlayerPawn", pawnHandle),
		},
	})

	p := csbridge.NewPlayer(&demoInfo{controller: controller, pawn: pawn, teamState: spec.teamState}).(*cs.Player)
	*csbridge.Player(p) = csbridge.PlayerState{
		Entity:    controller,
		EntityID:  controller.ID(),
		Name:      spec.name,
		SteamID64: spec.steamID64,
	}

	if r, ok := rosters.Load(spec.teamState); ok {
		r.(*roster).add(p)
	}

	return p
}

// demoInfo is a Player's demo info provider: the player's entities, its TeamState and nothing else.
type demoInfo struct {
	controller, pawn *st.Entity
	teamState        *cs.TeamState
}

// EntitiesVersion is 0: the entities can be changed without counting.
func (d *demoInfo) EntitiesVersion() uint64 {
	return 0
}

func (d *demoInfo) FindEntityByHandle(handle st.Handle) *st.Entity {
	return d.FindEntityByID(int(handle))
}

func (d *demoInfo) FindEntityByID(id int) *st.Entity {
	switch id {
	case d.controller.ID():
		return d.controller
	case d.pawn.ID():
		return d.pawn
	default:
		return nil
	}
}

func (d *demoInfo) TeamState(team cs.Team) *cs.TeamState {
	switch {
	case team != cs.TeamTerrorists && team != cs.TeamCounterTerrorists:
		return nil
	case d.teamState.Team() == team:
		return d.teamState
	default:
		return d.teamState.Opponent()
	}
}

func (*demoInfo) IngameTick() int                                   { return 0 }
func (*demoInfo) TickRate() float64                                 { return 0 }
func (*demoInfo) FindPlayerByControllerHandle(st.Handle) *cs.Player { return nil }
func (*demoInfo) FindPlayerByPawnHandle(st.Handle) *cs.Player       { return nil }
func (*demoInfo) FindWeaponByEntityID(int) *cs.Equipment            { return nil }
func (*demoInfo) NetworkProtocol() int                              { return 0 }
func (*demoInfo) RecordingPlayerSlot() int                          { return -1 }
func (*demoInfo) EagerVelocityTracking() bool                       { return false }
func (*demoInfo) SnapshotTick() int                                 { return -1 }
func (*demoInfo) ProcessingSnapshot() bool                          { return false }
func (*demoInfo) TrackFramePosition(func() (keep bool), bool)       {}
func (*demoInfo) PropertyMissing(*st.Entity, string)                {}
