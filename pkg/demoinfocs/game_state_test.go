package demoinfocs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
)

func TestNewGameState(t *testing.T) {
	gs := newGameState(demoInfoProvider{})

	assert.NotNil(t, gs.playersByEntityID)
	assert.NotNil(t, gs.playersByUserID)
	assert.NotNil(t, gs.grenadeProjectiles)
	assert.NotNil(t, gs.infernos)
	assert.NotNil(t, gs.weapons)
	assert.NotNil(t, gs.hostages)
	assert.NotNil(t, gs.entities)
	assert.NotNil(t, gs.rules.conVars)
	assert.Equal(t, common.TeamTerrorists, gs.tState.Team())
	assert.Equal(t, common.TeamCounterTerrorists, gs.ctState.Team())
}

func TestNewGameState_TeamState_Pointers(t *testing.T) {
	gs := newGameState(demoInfoProvider{})

	assert.True(t, gs.TeamCounterTerrorists() == &gs.ctState)
	assert.True(t, gs.TeamTerrorists() == &gs.tState)
}

func TestNewGameState_TeamState_Opponent(t *testing.T) {
	gs := newGameState(demoInfoProvider{})

	assert.Same(t, &gs.ctState, gs.tState.Opponent())
	assert.Same(t, &gs.tState, gs.ctState.Opponent())
}

func TestGameState_Participants(t *testing.T) {
	gs := newGameState(demoInfoProvider{})
	ptcp := gs.Participants()
	byEntity := ptcp.ByEntityID()
	byUserID := ptcp.ByUserID()
	allByUserID := ptcp.AllByUserID()

	// Should update ptcp as well since it uses the same map
	gs.playersByEntityID[0] = newPlayer()
	gs.playersByUserID[0] = newPlayer()

	assert.Equal(t, gs.playersByEntityID, ptcp.ByEntityID())
	assert.Equal(t, gs.playersByUserID, ptcp.ByUserID())
	assert.Equal(t, gs.playersByUserID, ptcp.AllByUserID())

	// But should not update byEntity or byUserID since they're copies
	assert.NotEqual(t, byEntity, ptcp.ByEntityID())
	byUserID2 := ptcp.ByUserID()
	assert.NotEqual(t, byUserID, byUserID2)
	assert.Equal(t, gs.playersByUserID, ptcp.AllByUserID())

	gs.playersByEntityID[1] = newDisconnectedPlayer()
	gs.playersByUserID[1] = newDisconnectedPlayer()

	assert.Equal(t, gs.playersByUserID, ptcp.AllByUserID())

	assert.NotEqual(t, byEntity, ptcp.ByEntityID())
	// Should be equal since ByUserID() do not return disconnected users
	assert.Equal(t, byUserID2, ptcp.ByUserID())
	assert.NotEqual(t, allByUserID, ptcp.ByUserID())
}

func TestParticipants_All(t *testing.T) {
	pl := newPlayer()
	ptcps := Participants{
		playersByUserID: map[int]*common.Player{0: pl},
	}

	allPlayers := ptcps.All()

	assert.ElementsMatch(t, []*common.Player{pl}, allPlayers)
}

func TestParticipants_SortedDeterministically(t *testing.T) {
	steamA := uint64(76561198198570973)
	steamB := uint64(76561198199343350)

	bot := newPlayerOnTeam(common.TeamTerrorists)
	commonbridge.Player(bot).SteamID64 = 0
	commonbridge.Player(bot).UserID = 7

	playerWithHighSteamID := newPlayerOnTeam(common.TeamTerrorists)
	commonbridge.Player(playerWithHighSteamID).SteamID64 = steamB
	commonbridge.Player(playerWithHighSteamID).UserID = 1

	playerA := newPlayerOnTeam(common.TeamTerrorists)
	commonbridge.Player(playerA).SteamID64 = steamA
	commonbridge.Player(playerA).UserID = 5

	// Two bots (SteamID64 == 0) must be ordered by UserID.
	bot2 := newPlayerOnTeam(common.TeamTerrorists)
	commonbridge.Player(bot2).SteamID64 = 0
	commonbridge.Player(bot2).UserID = 3

	ptcps := Participants{
		playersByUserID: map[int]*common.Player{
			9:  bot,
			3:  playerWithHighSteamID,
			6:  playerA,
			11: bot2,
		},
	}

	// Python-style: sort criteria are SteamID64 ascending, then UserID ascending for ties.
	// Two bots share SteamID64=0 so they're ordered by UserID (3 before 7). SteamID64 76561198198570973
	// < 76561198199343350, so playerA comes before playerWithHighSteamID.
	expectedAll := []*common.Player{bot2, bot, playerA, playerWithHighSteamID}

	assert.Equal(t, expectedAll, ptcps.All())
	assert.Equal(t, expectedAll, ptcps.Connected())
	assert.Equal(t, expectedAll, ptcps.Playing())
	assert.Equal(t, expectedAll, ptcps.TeamMembers(common.TeamTerrorists))
}

func TestParticipants_Playing(t *testing.T) {
	terrorist := newPlayerOnTeam(common.TeamTerrorists)
	ct := newPlayerOnTeam(common.TeamCounterTerrorists)
	unassigned := newPlayerOnTeam(common.TeamUnassigned)
	spectator := newPlayerOnTeam(common.TeamSpectators)
	def := newPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*common.Player{
			0: terrorist,
			1: ct,
			2: unassigned,
			3: spectator,
			4: def,
		},
	}

	playing := ptcps.Playing()

	assert.Len(t, playing, 2)
	assert.ElementsMatch(t, []*common.Player{terrorist, ct}, playing)
}

func TestParticipants_TeamMembers(t *testing.T) {
	terrorist := newPlayerOnTeam(common.TeamTerrorists)
	ct := newPlayerOnTeam(common.TeamCounterTerrorists)
	unassigned := newPlayerOnTeam(common.TeamUnassigned)
	spectator := newPlayerOnTeam(common.TeamSpectators)
	def := newPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*common.Player{
			0: terrorist,
			1: ct,
			2: unassigned,
			3: spectator,
			4: def,
		},
	}

	cts := ptcps.TeamMembers(common.TeamCounterTerrorists)

	assert.ElementsMatch(t, []*common.Player{ct}, cts)
}

func TestParticipants_FindByHandle(t *testing.T) {
	pl := newPlayerOnTeam(common.TeamTerrorists)

	ptcps := Participants{
		playersByEntityID: map[int]*common.Player{
			3000 & constants.EntityHandleIndexMaskSource2: pl,
		},
	}

	found := ptcps.FindByControllerHandle(3000)

	assert.Equal(t, pl, found)
}

// A handle whose entity was deleted mustn't resolve to the entity that re-used its index (#781).
// Handles only carry the lower constants.EntityHandleSerialNumberBits bits of the serial number.
func TestGameState_EntityByHandle_Serial(t *testing.T) {
	const id = 7

	handle := func(serial int) uint64 { return uint64(serial)<<constants.MaxEdictBitsSource2 | id }

	gs := newGameState(demoInfoProvider{})
	entity := stfake.New(stfake.Spec{ID: id, Serial: 1029}) // handle serial 1029 & 1023 = 5
	gs.entities[id] = entity

	assert.Same(t, entity, gs.EntityByHandle(handle(5)))
	assert.Nil(t, gs.EntityByHandle(handle(4)))
	assert.Nil(t, gs.EntityByHandle(constants.InvalidEntityHandleSource2))
}

func TestParticipants_FindByHandle_InvalidEntityHandle(t *testing.T) {
	pl := newPlayerOnTeam(common.TeamTerrorists)
	ptcps := Participants{
		playersByEntityID: map[int]*common.Player{
			constants.InvalidEntityHandleSource2 & constants.EntityHandleIndexMaskSource2: pl,
		},
	}

	found := ptcps.FindByControllerHandle(constants.InvalidEntityHandleSource2)

	assert.Nil(t, found)
}

func TestParticipants_Connected_SuppressNoEntity(t *testing.T) {
	pl := newPlayer()
	pl2 := new(common.Player)

	ptcps := Participants{
		playersByUserID: map[int]*common.Player{
			0: pl,
			1: pl2,
		},
	}

	allPlayers := ptcps.Connected()

	assert.ElementsMatch(t, []*common.Player{pl}, allPlayers)
}

func TestParticipants_Connected_SuppressNotConnected(t *testing.T) {
	pl := newPlayer()
	pl2 := newDisconnectedPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*common.Player{
			0: pl,
			1: pl2,
		},
	}

	allPlayers := ptcps.Connected()

	assert.ElementsMatch(t, []*common.Player{pl}, allPlayers)
}

func TestGameRules_ConVars(t *testing.T) {
	cvars := make(map[string]string)
	gr := GameRules{conVars: cvars}

	assert.Equal(t, cvars, gr.ConVars())
}

func TestGameRules_Entity(t *testing.T) {
	ent := stfake.NewEntity(1, stfake.P("m_iGameMode", int32(1)))
	gr := GameRules{
		entity: ent,
	}

	assert.Equal(t, ent, gr.Entity())
}

func TestGameRules_BombTime(t *testing.T) {
	gs := GameRules{conVars: map[string]string{"mp_c4timer": "5"}}

	bt, err := gs.BombTime()

	assert.Nil(t, err)
	assert.Equal(t, 5*time.Second, bt)
}

func TestGameRules_FreezeTime(t *testing.T) {
	gs := GameRules{conVars: map[string]string{"mp_freezetime": "5"}}

	bt, err := gs.FreezeTime()

	assert.Nil(t, err)
	assert.Equal(t, 5*time.Second, bt)
}

func TestGameRules_RoundTime(t *testing.T) {
	ent := stfake.NewEntity(1, stfake.P("m_pGameRules.m_iRoundTime", int32(115)))
	gr := GameRules{entity: ent}

	rt, err := gr.RoundTime()

	assert.Nil(t, err)
	assert.Equal(t, 115*time.Second, rt)
}

func TestGameRules(t *testing.T) {
	gr := GameRules{
		conVars: map[string]string{},
	}

	_, err := gr.RoundTime()
	assert.Equal(t, ErrFailedToRetrieveGameRule, err)

	_, err = gr.BombTime()
	assert.Equal(t, ErrFailedToRetrieveGameRule, err)

	_, err = gr.FreezeTime()
	assert.Equal(t, ErrFailedToRetrieveGameRule, err)

	ent := stfake.NewEntity(1) // no m_pGameRules.m_iRoundTime
	gr = GameRules{entity: ent}

	_, err = gr.RoundTime()
	assert.Equal(t, ErrFailedToRetrieveGameRule, err)
}

func TestGameRules_IsFreezetimePeriod(t *testing.T) {
	gs := GameState{isFreezetime: true}

	assert.Equal(t, true, gs.IsFreezetimePeriod())
}

// newPlayer returns a connected player without a team.
func newPlayer() *common.Player {
	return newPlayerOnTeam(common.TeamUnassigned)
}

// newPlayerOnTeam returns a connected player on the given team.
func newPlayerOnTeam(team common.Team) *common.Player {
	return newPlayerWithController(newParser(), 1, stfake.P("m_iTeamNum", uint64(team)))
}

// newPlayerWithController returns a connected player whose controller entity, registered in the parser's entities,
// has the given properties.
func newPlayerWithController(p *Parser, entityID int, props ...stfake.Prop) *common.Player {
	controller := stfake.NewEntity(entityID, append(props, stfake.P("m_iConnected", uint32(0)))...)
	p.gameState.entities[entityID] = controller

	pl := commonbridge.NewPlayer(p.demoInfoProvider).(*common.Player)
	state := commonbridge.Player(pl)
	state.Entity, state.EntityID = controller, entityID

	return pl
}

// namedPlayer returns a player that has nothing but the given name.
func namedPlayer(name string) *common.Player {
	pl := new(common.Player)
	commonbridge.Player(pl).Name = name

	return pl
}

func newDisconnectedPlayer() *common.Player {
	pl := newPlayer()
	stfake.Set(pl.Entity(), stfake.P("m_iConnected", uint32(8)))

	return pl
}

func TestGameState_Hostages(t *testing.T) {
	hostageA := commonbridge.NewHostage(nil, stfake.NewEntity(1)).(*common.Hostage)
	hostageB := commonbridge.NewHostage(nil, stfake.NewEntity(2)).(*common.Hostage)
	hostageC := commonbridge.NewHostage(nil, stfake.NewEntity(3)).(*common.Hostage)
	hostages := map[int]*common.Hostage{7: hostageC, 0: hostageA, 3: hostageB}
	gs := GameState{hostages: hostages}

	// sorted by entity-ID, regardless of map iteration order
	for range 20 {
		assert.Equal(t, []*common.Hostage{hostageA, hostageB, hostageC}, gs.Hostages())
	}
}

// newSpottablePlayer returns a connected player with a controller and pawn entity (registered in the
// parser's entities) whose m_bSpottedByMask is the given mask.
func newSpottablePlayer(p *Parser, entityID int, steamID uint64, spottedByMask uint64) *common.Player {
	pawnID := entityID + 100

	p.gameState.entities[pawnID] = stfake.NewPawn(pawnID, stfake.P("m_bSpottedByMask.0000", spottedByMask))

	pl := newPlayerWithController(p, entityID,
		stfake.P("m_hPawn", uint64(pawnID)),
		stfake.P("m_hPlayerPawn", uint64(pawnID)),
	)
	commonbridge.Player(pl).SteamID64 = steamID
	commonbridge.Player(pl).UserID = entityID

	return pl
}

func TestParticipants_SpottersOf_SpottedBy_Sorted(t *testing.T) {
	p := newParser()

	// spotter (entity-ID 1, i.e. bit 0) has spotted a, b and c, which in turn have all spotted spotter
	spotter := newSpottablePlayer(p, 1, 50, 1<<1|1<<2|1<<3)
	a := newSpottablePlayer(p, 2, 30, 1<<0)
	b := newSpottablePlayer(p, 3, 10, 1<<0)
	c := newSpottablePlayer(p, 4, 40, 1<<0)

	ptcp := Participants{
		playersByUserID: map[int]*common.Player{9: c, 1: spotter, 7: a, 3: b},
	}

	// sorted like All(), regardless of map iteration order
	expected := []*common.Player{b, a, c}

	for range 20 {
		assert.Equal(t, expected, ptcp.SpottersOf(spotter))
		assert.Equal(t, expected, ptcp.SpottedBy(spotter))
	}
}
