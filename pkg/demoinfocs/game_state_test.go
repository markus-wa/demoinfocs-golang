package demoinfocs

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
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
	assert.Equal(t, cs.TeamTerrorists, gs.tState.Team())
	assert.Equal(t, cs.TeamCounterTerrorists, gs.ctState.Team())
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
		playersByUserID: map[int]*cs.Player{0: pl},
	}

	allPlayers := ptcps.All()

	assert.ElementsMatch(t, []*cs.Player{pl}, allPlayers)
}

func TestParticipants_SortedDeterministically(t *testing.T) {
	steamA := uint64(76561198198570973)
	steamB := uint64(76561198199343350)

	bot := newPlayerOnTeam(cs.TeamTerrorists)
	csPlayer(bot).SteamID64 = 0
	csPlayer(bot).UserID = 7

	playerWithHighSteamID := newPlayerOnTeam(cs.TeamTerrorists)
	csPlayer(playerWithHighSteamID).SteamID64 = steamB
	csPlayer(playerWithHighSteamID).UserID = 1

	playerA := newPlayerOnTeam(cs.TeamTerrorists)
	csPlayer(playerA).SteamID64 = steamA
	csPlayer(playerA).UserID = 5

	// Two bots (SteamID64 == 0) must be ordered by UserID.
	bot2 := newPlayerOnTeam(cs.TeamTerrorists)
	csPlayer(bot2).SteamID64 = 0
	csPlayer(bot2).UserID = 3

	ptcps := Participants{
		playersByUserID: map[int]*cs.Player{
			9:  bot,
			3:  playerWithHighSteamID,
			6:  playerA,
			11: bot2,
		},
	}

	// Python-style: sort criteria are SteamID64 ascending, then UserID ascending for ties.
	// Two bots share SteamID64=0 so they're ordered by UserID (3 before 7). SteamID64 76561198198570973
	// < 76561198199343350, so playerA comes before playerWithHighSteamID.
	expectedAll := []*cs.Player{bot2, bot, playerA, playerWithHighSteamID}

	assert.Equal(t, expectedAll, ptcps.All())
	assert.Equal(t, expectedAll, ptcps.Connected())
	assert.Equal(t, expectedAll, ptcps.Playing())
	assert.Equal(t, expectedAll, ptcps.TeamMembers(cs.TeamTerrorists))
}

// Participants keeps All()'s order between calls: its results must stay those of one that sorts on every call while,
// within a frame, players connect, disconnect, change team, user-ID or SteamID, and changing them mustn't change later
// results.
func TestParticipants_KeptOrderMatchesUncached(t *testing.T) {
	p := newParser()
	gs := p.gameState
	kept, uncached := gs.Participants(), Participants{playersByUserID: gs.playersByUserID}

	add := func(userID, entityID int, steamID uint64, team cs.Team) *cs.Player {
		pl := newPlayerWithController(p, entityID, stfake.P("m_iTeamNum", uint64(team)))
		csPlayer(pl).UserID, csPlayer(pl).SteamID64 = userID, steamID
		gs.playersByUserID[userID] = pl

		return pl
	}

	results := func(ptcp Participants) [][]*cs.Player {
		return [][]*cs.Player{ptcp.All(), ptcp.Connected(), ptcp.Playing(), ptcp.TeamMembers(cs.TeamCounterTerrorists)}
	}

	assertUncached := func(step string) {
		t.Helper()

		for range 2 { // the second call reads what the first kept
			want, got := results(uncached), results(kept)
			for i := range want {
				assert.True(t, slices.Equal(want[i], got[i]), "%s, result %d: %v, want %v", step, i, got[i], want[i])
				assert.NotNil(t, got[i], step)
			}
		}
	}

	assertUncached("no players")

	a := add(5, 1, 300, cs.TeamTerrorists)
	b := add(3, 2, 100, cs.TeamCounterTerrorists)
	c := add(9, 3, 0, cs.TeamSpectators)
	add(7, 4, 0, cs.TeamTerrorists)
	assertUncached("connected")

	stfake.Set(a.Entity(), stfake.P("m_iTeamNum", uint64(cs.TeamCounterTerrorists)))
	assertUncached("team change")

	stfake.Set(b.Entity(), stfake.P("m_iConnected", uint32(8)))
	assertUncached("disconnect")

	gs.deleteEntity(c.EntityID())
	assertUncached("controller destroyed")

	d := add(1, 5, 200, cs.TeamTerrorists)
	assertUncached("connect")

	delete(gs.playersByUserID, 7)
	assertUncached("player removed")

	e := add(5, 6, 50, cs.TeamCounterTerrorists)
	assertUncached("other player under the same user-ID")

	csPlayer(d).UserID = 11
	assertUncached("user-ID changed")

	bot := add(13, 7, 0, cs.TeamTerrorists) // sorted after c, the other one with SteamID 0
	assertUncached("bot connected")

	csPlayer(bot).UserID = 2
	assertUncached("user-ID changed the order")

	csPlayer(e).SteamID64 = 500
	assertUncached("SteamID changed")

	changed, unchanged := results(kept), results(kept)
	for _, res := range changed {
		clear(res)
	}

	want := results(uncached)
	for i := range want {
		assert.True(t, slices.Equal(want[i], unchanged[i]), "result %d changed with another: %v, want %v", i, unchanged[i], want[i])
	}

	assertUncached("results changed")
}

// With several players on one pawn (e.g. a stale player after a reconnect), the first one of All() wins.
// The lookup runs on weapon and game events, so it mustn't allocate.
//
//nolint:paralleltest // AllocsPerRun
func TestParticipants_FindByPawnHandle(t *testing.T) {
	const pawnID, sharedPawnID, missingPawnID = 50, 51, 52

	p := newParser()
	newTestPawn(p, pawnID)
	newTestPawn(p, sharedPawnID)

	pl := newTestPlayer(p, 1, pawnID, 1)

	for userID := 10; userID > 1; userID-- {
		csPlayer(newTestPlayer(p, userID, sharedPawnID, userID)).UserID = userID
	}

	ptcp := p.gameState.Participants()

	assert.Same(t, pl, ptcp.FindByPawnHandle(pawnID))
	assert.Same(t, p.gameState.playersByUserID[2], ptcp.FindByPawnHandle(sharedPawnID))
	assert.Nil(t, ptcp.FindByPawnHandle(missingPawnID))
	assert.Nil(t, ptcp.FindByPawnHandle(constants.InvalidEntityHandleSource2))

	if !raceEnabled {
		assert.Zero(t, testing.AllocsPerRun(100, func() { ptcp.FindByPawnHandle(sharedPawnID) }))
	}
}

// A controller's pawn properties have no value until they're sent.
func TestParticipants_FindByPawnHandle_ControllerWithoutPawnValue(t *testing.T) {
	const pawnID = 50

	p := newParser()
	newTestPawn(p, pawnID)

	pl := newTestPlayer(p, 1, pawnID, 1)

	for i, prop := range []string{"m_hPawn", "m_hPlayerPawn"} {
		other := newTestPlayer(p, 2+i, pawnID, 2+i)
		csPlayer(other).UserID = 2 + i
		stfake.Set(other.Entity(), stfake.P(prop, nil))
	}

	assert.Same(t, pl, p.gameState.Participants().FindByPawnHandle(pawnID))
}

func TestParticipants_Playing(t *testing.T) {
	terrorist := newPlayerOnTeam(cs.TeamTerrorists)
	ct := newPlayerOnTeam(cs.TeamCounterTerrorists)
	unassigned := newPlayerOnTeam(cs.TeamUnassigned)
	spectator := newPlayerOnTeam(cs.TeamSpectators)
	def := newPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*cs.Player{
			0: terrorist,
			1: ct,
			2: unassigned,
			3: spectator,
			4: def,
		},
	}

	playing := ptcps.Playing()

	assert.Len(t, playing, 2)
	assert.ElementsMatch(t, []*cs.Player{terrorist, ct}, playing)
}

func TestParticipants_TeamMembers(t *testing.T) {
	terrorist := newPlayerOnTeam(cs.TeamTerrorists)
	ct := newPlayerOnTeam(cs.TeamCounterTerrorists)
	unassigned := newPlayerOnTeam(cs.TeamUnassigned)
	spectator := newPlayerOnTeam(cs.TeamSpectators)
	def := newPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*cs.Player{
			0: terrorist,
			1: ct,
			2: unassigned,
			3: spectator,
			4: def,
		},
	}

	cts := ptcps.TeamMembers(cs.TeamCounterTerrorists)

	assert.ElementsMatch(t, []*cs.Player{ct}, cts)
}

func TestParticipants_FindByHandle(t *testing.T) {
	pl := newPlayerOnTeam(cs.TeamTerrorists)

	ptcps := Participants{
		playersByEntityID: map[int]*cs.Player{
			3000: pl,
		},
	}

	found := ptcps.FindByControllerHandle(3000)

	assert.Equal(t, pl, found)
}

// A handle whose entity was deleted mustn't resolve to the entity that re-used its index (#781).
// Handles only carry the lower constants.EntityHandleSerialNumberBits bits of the serial number.
func TestGameState_EntityByHandle_Serial(t *testing.T) {
	const id = 7

	handle := func(serial int) st.Handle { return st.Handle(serial)<<constants.MaxEdictBitsSource2 | id }

	gs := newGameState(demoInfoProvider{})
	entity := stfake.New(stfake.Spec{ID: id, Serial: 1029}) // handle serial 1029 & 1023 = 5
	gs.setEntity(id, entity)

	assert.Same(t, entity, gs.EntityByHandle(handle(5)))
	assert.Nil(t, gs.EntityByHandle(handle(4)))
	assert.Nil(t, gs.EntityByHandle(constants.InvalidEntityHandleSource2))
}

// Game events have a 15-bit index field before the serial, networked handles a 14-bit one.
func TestNetworkedHandleFromGameEvent(t *testing.T) {
	assert.Equal(t, st.Handle(5<<14|7), networkedHandleFromGameEvent(5<<15|7))
	assert.Equal(t, st.Handle(0xFFFFFF), networkedHandleFromGameEvent(0xFFFFFFFF), "invalid")
	assert.Equal(t, st.Handle(511<<14|0x3FFF), networkedHandleFromGameEvent(0xFFFFFF), "the networked layout's invalid handle isn't special")
}

func TestParticipants_FindByHandle_InvalidEntityHandle(t *testing.T) {
	pl := newPlayerOnTeam(cs.TeamTerrorists)
	ptcps := Participants{
		playersByEntityID: map[int]*cs.Player{
			0x3FFF: pl, // the index bits of the invalid handle
		},
	}

	found := ptcps.FindByControllerHandle(constants.InvalidEntityHandleSource2)

	assert.Nil(t, found)
}

func TestParticipants_Connected_SuppressNoEntity(t *testing.T) {
	pl := newPlayer()
	pl2 := new(cs.Player)

	ptcps := Participants{
		playersByUserID: map[int]*cs.Player{
			0: pl,
			1: pl2,
		},
	}

	allPlayers := ptcps.Connected()

	assert.ElementsMatch(t, []*cs.Player{pl}, allPlayers)
}

func TestParticipants_Connected_SuppressNotConnected(t *testing.T) {
	pl := newPlayer()
	pl2 := newDisconnectedPlayer()

	ptcps := Participants{
		playersByUserID: map[int]*cs.Player{
			0: pl,
			1: pl2,
		},
	}

	allPlayers := ptcps.Connected()

	assert.ElementsMatch(t, []*cs.Player{pl}, allPlayers)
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
func newPlayer() *cs.Player {
	return newPlayerOnTeam(cs.TeamUnassigned)
}

// newPlayerOnTeam returns a connected player on the given team.
func newPlayerOnTeam(team cs.Team) *cs.Player {
	return newPlayerWithController(newParser(), 1, stfake.P("m_iTeamNum", uint64(team)))
}

// newPlayerWithController returns a connected player whose controller entity, registered in the parser's entities,
// has the given properties.
func newPlayerWithController(p *Parser, entityID int, props ...stfake.Prop) *cs.Player {
	controller := stfake.NewEntity(entityID, append(props, stfake.P("m_iConnected", uint32(0)))...)
	p.gameState.setEntity(entityID, controller)

	pl := csNewPlayer(p.demoInfoProvider)
	state := csPlayer(pl)
	state.Entity, state.EntityID = controller, entityID

	return pl
}

// namedPlayer returns a player that has nothing but the given name.
func namedPlayer(name string) *cs.Player {
	pl := new(cs.Player)
	csPlayer(pl).Name = name

	return pl
}

func newDisconnectedPlayer() *cs.Player {
	pl := newPlayer()
	stfake.Set(pl.Entity(), stfake.P("m_iConnected", uint32(8)))

	return pl
}

func TestGameState_Hostages(t *testing.T) {
	hostageA := csNewHostage(demoInfoProvider{}, stfake.NewEntity(1))
	hostageB := csNewHostage(demoInfoProvider{}, stfake.NewEntity(2))
	hostageC := csNewHostage(demoInfoProvider{}, stfake.NewEntity(3))
	hostages := map[int]*cs.Hostage{7: hostageC, 0: hostageA, 3: hostageB}
	gs := GameState{hostages: hostages}

	// sorted by entity-ID, regardless of map iteration order
	for range 20 {
		assert.Equal(t, []*cs.Hostage{hostageA, hostageB, hostageC}, gs.Hostages())
	}
}

// newSpottablePlayer returns a connected player with a controller and pawn entity (registered in the
// parser's entities) whose m_bSpottedByMask is the given mask.
func newSpottablePlayer(p *Parser, entityID int, steamID uint64, spottedByMask uint64) *cs.Player {
	pawnID := entityID + 100

	p.gameState.setEntity(pawnID, stfake.NewPawn(pawnID, stfake.P("m_bSpottedByMask.0000", spottedByMask)))

	pl := newPlayerWithController(p, entityID,
		stfake.P("m_hPawn", uint64(pawnID)),
		stfake.P("m_hPlayerPawn", uint64(pawnID)),
	)
	csPlayer(pl).SteamID64 = steamID
	csPlayer(pl).UserID = entityID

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
		playersByUserID: map[int]*cs.Player{9: c, 1: spotter, 7: a, 3: b},
	}

	// sorted like All(), regardless of map iteration order
	expected := []*cs.Player{b, a, c}

	for range 20 {
		assert.Equal(t, expected, ptcp.SpottersOf(spotter))
		assert.Equal(t, expected, ptcp.SpottedBy(spotter))
	}
}

// entity() reads what the entities map has, also for IDs beyond the dense ones.
func TestGameState_Entity(t *testing.T) {
	gs := newGameState(demoInfoProvider{})
	a, b, c := stfake.NewEntity(1), stfake.NewEntity(5), stfake.NewEntity(maxDenseEntityID)

	gs.setEntity(5, b)
	gs.setEntity(1, a)
	gs.setEntity(maxDenseEntityID, c)
	gs.setEntity(-1, c)

	assert.Same(t, a, gs.entity(1))
	assert.Same(t, b, gs.entity(5))
	assert.Same(t, c, gs.entity(maxDenseEntityID))
	assert.Same(t, c, gs.entity(-1))
	assert.Nil(t, gs.entity(3))
	assert.Nil(t, gs.entity(6))

	gs.deleteEntity(5)
	gs.deleteEntity(maxDenseEntityID)

	assert.Nil(t, gs.entity(5))
	assert.Nil(t, gs.entity(maxDenseEntityID))
	assert.Equal(t, map[int]*st.Entity{1: a, -1: c}, gs.Entities())
}

// PlayerPawnEntity() keeps its result, but follows the controller's handles and the entities.
func TestPlayerPawnEntity_FollowsControllerAndEntities(t *testing.T) {
	p := newParser()
	pawnA, pawnB := stfake.NewPawn(5), stfake.NewPawn(6)
	p.gameState.setEntity(5, pawnA)

	pl := newPlayerWithController(p, 1, stfake.P("m_hPawn", uint64(5)), stfake.P("m_hPlayerPawn", uint64(5)))
	controller := csPlayer(pl).Entity

	assert.Same(t, pawnA, pl.PlayerPawnEntity())
	assert.Same(t, pawnA, pl.PlayerPawnEntity())

	stfake.Set(controller, stfake.P("m_hPlayerPawn", uint64(6)))
	assert.Nil(t, pl.PlayerPawnEntity(), "pawn B doesn't exist yet")

	p.gameState.setEntity(6, pawnB)
	assert.Same(t, pawnB, pl.PlayerPawnEntity())

	p.gameState.deleteEntity(6)
	assert.Nil(t, pl.PlayerPawnEntity())

	p.gameState.setEntity(6, pawnB)
	assert.Same(t, pawnB, pl.PlayerPawnEntity())

	p.gameState.setEntity(6, stfake.NewEntity(6))
	assert.Nil(t, pl.PlayerPawnEntity(), "not a CCSPlayerPawn")
}
