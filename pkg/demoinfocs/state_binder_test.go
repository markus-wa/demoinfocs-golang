package demoinfocs

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/golang/geo/r3"
	dp "github.com/markus-wa/godispatch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// rulesOptions configures the synthetic CCSGameRulesProxy the harness binds.
type rulesOptions struct {
	hasBombTarget bool
	hasRescueZone bool
	disableMimic  bool
}

// binderHarness exercises stateBinder families without running a Parser: a bare GameState, a real
// dispatcher and a fake send-tables parser that knows only the given server-classes. It captures
// everything the families dispatch or hand back to the Parser.
type binderHarness struct {
	gameState *GameState
	stParser  stfake.Parser
	binder    stateBinder
	frame     int // the binder's current frame

	clearedGrenadeProjectiles int
	bombExplodedFrames        []int
	dispatched                []any
	errs                      []error
	delayed                   []func()
}

func newBinderHarness(classes ...string) *binderHarness {
	// A bare Parser that never parses: it backs the GameState's demoInfoProvider (see the shortcut on
	// stateBinder), through which players look up their pawns, and tracks created entities like a parse does.
	p := new(Parser)
	p.gameState = newGameState(demoInfoProvider{parser: p})

	h := &binderHarness{
		gameState: p.gameState,
		stParser:  stfake.NewParser(classes...),
	}
	h.stParser.OnEntity(p.onEntity)

	dispatcher := new(dp.Dispatcher)
	dispatcher.RegisterHandler(func(e any) { h.dispatched = append(h.dispatched, e) })

	var lastID cs.UniqueID

	h.binder = stateBinder{
		gameState:               h.gameState,
		eventDispatcher:         dispatcher,
		serverClasses:           h.stParser.ServerClasses,
		bombsiteA:               bombsite{index: -1},
		bombsiteB:               bombsite{index: -1},
		triggers:                make(map[int]*boundingBoxInformation),
		clearGrenadeProjectiles: func() { h.clearedGrenadeProjectiles++ },
		setError:                func(err error) { h.errs = append(h.errs, err) },
		delay:                   func(handler func()) { h.delayed = append(h.delayed, handler) },
		currentFrame:            func() int { return h.frame },
		bombExploded:            func() { h.bombExplodedFrames = append(h.bombExplodedFrames, h.frame) },
		nextUniqueID: func() cs.UniqueID {
			lastID++

			return lastID
		},
		hasUserCmdMessages:    func() bool { return false },
		currentTime:           func() time.Duration { return time.Duration(h.frame) * time.Second },
		rawPlayers:            make(map[int]*cs.PlayerInfo),
		dirtyControllers:      make(map[int]*dirtyPlayerController),
		provisionalNames:      make(map[*cs.Player]struct{}),
		equipmentTypePerModel: make(map[uint64]cs.EquipmentType),
	}

	return h
}

// endFrame runs the handlers the binder delayed to the end of the frame.
func (h *binderHarness) endFrame() {
	for _, handler := range h.delayed {
		handler()
	}

	h.delayed = nil
}

func (h *binderHarness) resetCaptured() {
	h.clearedGrenadeProjectiles = 0
	h.dispatched = nil
}

// dispatchedOf returns the captured events of type T, in dispatch order.
func dispatchedOf[T any](dispatched []any) []T {
	var out []T

	for _, e := range dispatched {
		if v, ok := e.(T); ok {
			out = append(out, v)
		}
	}

	return out
}

// rulesHarness binds the GameRules family to a synthetic CCSGameRulesProxy entity.
type rulesHarness struct {
	*binderHarness
	entity *st.Entity
}

func newRulesHarness(t *testing.T, opts rulesOptions) *rulesHarness {
	t.Helper()

	h := &rulesHarness{binderHarness: newBinderHarness("CCSGameRulesProxy")}
	h.binder.disableMimicSource1GameEvents = opts.disableMimic
	h.binder.bindGameRules()

	h.entity = newRulesEntity(h.stParser, opts)
	stfake.Create(h.entity)

	// the create packet fires the initial property updates - clear them so tests see only their own input
	h.resetCaptured()

	return h
}

// newRulesEntity returns a CCSGameRulesProxy (not created yet) with every property the family reads.
func newRulesEntity(stParser stfake.Parser, opts rulesOptions) *st.Entity {
	return stfake.New(stfake.Spec{
		Parser: stParser,
		Class:  "CCSGameRulesProxy",
		ID:     10,
		Props: []stfake.Prop{
			rulesProp("m_iRoundTime", int32(115)),
			rulesProp("m_bMapHasRescueZone", opts.hasRescueZone),
			rulesProp("m_bMapHasBombTarget", opts.hasBombTarget),
			rulesProp("m_bFreezePeriod", false),
			rulesProp("m_gamePhase", int32(0)),
			rulesProp("m_totalRoundsPlayed", int32(0)),
			rulesProp("m_bWarmupPeriod", false),
			rulesProp("m_bHasMatchStarted", false),
			rulesProp("m_nOvertimePlaying", int32(0)),
			rulesProp("m_eRoundWinReason", int32(events.RoundEndReasonStillInProgress)),
		},
	})
}

func rulesProp(name string, val any) stfake.Prop {
	return stfake.P(gameRulesPrefixS2+"."+name, val)
}

func (h *rulesHarness) updateProp(name string, val any) {
	stfake.Update(h.entity, rulesProp(name, val))
}

func TestStateBinder_BindGameRules(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	assert.Same(t, h.entity, h.gameState.Rules().Entity())

	// RoundTime() reads the entity property live, so an update is visible without rebinding.
	roundTime, err := h.gameState.Rules().RoundTime()
	require.NoError(t, err)
	assert.Equal(t, 115*time.Second, roundTime)

	h.updateProp("m_iRoundTime", int32(130))

	roundTime, err = h.gameState.Rules().RoundTime()
	require.NoError(t, err)
	assert.Equal(t, 130*time.Second, roundTime)

	// The create packet already consumed the first m_eRoundWinReason update, so this one is a round start.
	h.updateProp("m_totalRoundsPlayed", int32(1))
	h.updateProp("m_eRoundWinReason", int32(events.RoundEndReasonStillInProgress))

	assert.Equal(t, 1, h.clearedGrenadeProjectiles)
	require.Len(t, dispatchedOf[events.RoundEndOfficial](h.dispatched), 1)
	require.NotNil(t, h.gameState.lastRoundStartEvent)
	assert.Equal(t, 130, h.gameState.lastRoundStartEvent.TimeLimit)
	assert.Equal(t, "BOMB TARGET", h.gameState.lastRoundStartEvent.Objective)
}

func TestStateBinder_BindGameRules_Objective(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts rulesOptions
		want string
	}{
		{"bomb target", rulesOptions{hasBombTarget: true}, "BOMB TARGET"},
		{"hostage rescue", rulesOptions{hasRescueZone: true}, "HOSTAGE RESCUE"},
		{"deathmatch", rulesOptions{}, "DEATHMATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRulesHarness(t, tc.opts)

			h.updateProp("m_eRoundWinReason", int32(events.RoundEndReasonStillInProgress))

			require.NotNil(t, h.gameState.lastRoundStartEvent)
			assert.Equal(t, tc.want, h.gameState.lastRoundStartEvent.Objective)
		})
	}
}

func TestStateBinder_BindGameRules_RoundEndReasons(t *testing.T) {
	cases := []struct {
		reason  events.RoundEndReason
		winner  cs.Team
		message string
	}{
		{events.RoundEndReasonTargetBombed, cs.TeamTerrorists, "#SFUI_Notice_Target_Bombed"},
		{events.RoundEndReasonTerroristsEscaped, cs.TeamTerrorists, "#SFUI_Notice_Terrorists_Escaped"},
		{events.RoundEndReasonTerroristsWin, cs.TeamTerrorists, "#SFUI_Notice_Terrorists_Win"},
		{events.RoundEndReasonHostagesNotRescued, cs.TeamTerrorists, "#SFUI_Notice_Hostages_Not_Rescued"},
		{events.RoundEndReasonTerroristsPlanted, cs.TeamTerrorists, "#SFUI_Notice_Terrorists_Planted"},
		{events.RoundEndReasonCTSurrender, cs.TeamTerrorists, "#SFUI_Notice_CTs_Surrender"},
		{events.RoundEndReasonCTsReachedHostage, cs.TeamCounterTerrorists, "#SFUI_Notice_CTs_ReachedHostage"},
		{events.RoundEndReasonCTStoppedEscape, cs.TeamCounterTerrorists, "#SFUI_Notice_CTs_PreventEscape"},
		{events.RoundEndReasonTerroristsStopped, cs.TeamCounterTerrorists, "#SFUI_Notice_Escaping_Terrorists_Neutralized"},
		{events.RoundEndReasonBombDefused, cs.TeamCounterTerrorists, "#SFUI_Notice_Bomb_Defused"},
		{events.RoundEndReasonCTWin, cs.TeamCounterTerrorists, "#SFUI_Notice_CTs_Win"},
		{events.RoundEndReasonHostagesRescued, cs.TeamCounterTerrorists, "#SFUI_Notice_All_Hostages_Rescued"},
		{events.RoundEndReasonTargetSaved, cs.TeamCounterTerrorists, "#SFUI_Notice_Target_Saved"},
		{events.RoundEndReasonTerroristsNotEscaped, cs.TeamCounterTerrorists, "#SFUI_Notice_Terrorists_Not_Escaped"},
		{events.RoundEndReasonTerroristsSurrender, cs.TeamCounterTerrorists, "#SFUI_Notice_Terrorists_Surrender"},
		{events.RoundEndReasonGameStart, cs.TeamSpectators, "#SFUI_Notice_Game_Commencing"},
		{events.RoundEndReasonDraw, cs.TeamSpectators, "#SFUI_Notice_Round_Draw"},
		// a reason outside the switch keeps the defaults
		{events.RoundEndReasonVIPKilled, cs.TeamUnassigned, "UNKNOWN"},
	}

	// one harness for all cases: each update is a new round end, as in a real match
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	for _, tc := range cases {
		t.Run(tc.message, func(t *testing.T) {
			h.gameState.currentPlanter = &cs.Player{}

			h.updateProp("m_eRoundWinReason", int32(tc.reason))

			end := h.gameState.lastRoundEndEvent
			require.NotNil(t, end)
			assert.Equal(t, tc.reason, end.Reason)
			assert.Equal(t, tc.winner, end.Winner)
			assert.Equal(t, tc.message, end.Message)

			if tc.winner == cs.TeamUnassigned || tc.winner == cs.TeamSpectators {
				assert.Nil(t, end.WinnerState)
				assert.Nil(t, end.LoserState)
			} else {
				require.NotNil(t, end.WinnerState)
				require.NotNil(t, end.LoserState)
				assert.Same(t, end.WinnerState.Opponent(), end.LoserState)
			}

			assert.Nil(t, h.gameState.currentPlanter)
		})
	}
}

func TestStateBinder_BindGameRules_DisableMimic(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true, disableMimic: true})

	// round start clears the grenade projectiles but records no round-start event
	h.updateProp("m_eRoundWinReason", int32(events.RoundEndReasonStillInProgress))
	assert.Equal(t, 1, h.clearedGrenadeProjectiles)
	assert.Nil(t, h.gameState.lastRoundStartEvent)

	// round end records no round-end event
	h.gameState.currentPlanter = &cs.Player{}
	h.updateProp("m_eRoundWinReason", int32(events.RoundEndReasonTargetBombed))
	assert.Nil(t, h.gameState.lastRoundEndEvent)
	assert.Nil(t, h.gameState.currentPlanter)

	// freeze time is dispatched instead of recorded
	h.updateProp("m_bFreezePeriod", true)
	assert.Equal(t, []events.RoundFreezetimeChanged{{NewIsFreezetime: true}}, dispatchedOf[events.RoundFreezetimeChanged](h.dispatched))
	assert.True(t, h.gameState.isFreezetime)

	// match start is dispatched and stored
	h.updateProp("m_bHasMatchStarted", true)
	assert.Equal(t, []events.MatchStartedChanged{{NewIsStarted: true}}, dispatchedOf[events.MatchStartedChanged](h.dispatched))
	assert.True(t, h.gameState.isMatchStarted)
}

func TestStateBinder_BindGameRules_GamePhase(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	h.updateProp("m_gamePhase", int32(cs.GamePhaseTeamSideSwitch))
	assert.Len(t, dispatchedOf[events.TeamSideSwitch](h.dispatched), 1)

	h.updateProp("m_gamePhase", int32(cs.GamePhaseGameHalfEnded))
	assert.Len(t, dispatchedOf[events.GameHalfEnded](h.dispatched), 1)
	assert.Equal(t, []events.GamePhaseChanged{
		{OldGamePhase: 0, NewGamePhase: cs.GamePhaseTeamSideSwitch},
		{OldGamePhase: cs.GamePhaseTeamSideSwitch, NewGamePhase: cs.GamePhaseGameHalfEnded},
	}, dispatchedOf[events.GamePhaseChanged](h.dispatched))
}

func TestStateBinder_BindGameRules_FreezeWarmupOvertime(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	h.updateProp("m_bFreezePeriod", true)
	require.NotNil(t, h.gameState.lastFreezeTimeChangedEvent)
	assert.False(t, h.gameState.lastFreezeTimeChangedEvent.OldIsFreezetime)
	assert.True(t, h.gameState.lastFreezeTimeChangedEvent.NewIsFreezetime)
	assert.Empty(t, dispatchedOf[events.RoundFreezetimeChanged](h.dispatched), "without mimic the event is recorded, not dispatched")
	assert.True(t, h.gameState.isFreezetime)

	h.updateProp("m_bWarmupPeriod", true)
	assert.Equal(t, []events.IsWarmupPeriodChanged{{NewIsWarmupPeriod: true}}, dispatchedOf[events.IsWarmupPeriodChanged](h.dispatched))
	assert.True(t, h.gameState.isWarmupPeriod)

	h.updateProp("m_nOvertimePlaying", int32(2))
	assert.Equal(t, []events.OvertimeNumberChanged{{NewCount: 2}}, dispatchedOf[events.OvertimeNumberChanged](h.dispatched))
	assert.Equal(t, 2, h.gameState.overtimeCount)
}

func TestStateBinder_BindGameRules_MatchStarted(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	// m_eRoundWinReason is still "in progress" (as at create), so starting the match starts the first round
	h.updateProp("m_bHasMatchStarted", true)

	require.NotNil(t, h.gameState.lastMatchStartedChangedEvent)
	assert.False(t, h.gameState.lastMatchStartedChangedEvent.OldIsStarted)
	assert.True(t, h.gameState.lastMatchStartedChangedEvent.NewIsStarted)
	assert.Empty(t, dispatchedOf[events.MatchStartedChanged](h.dispatched), "without mimic the event is recorded, not dispatched")

	require.NotNil(t, h.gameState.lastRoundStartEvent)
	assert.Equal(t, 1, h.clearedGrenadeProjectiles)
}

func TestStateBinder_BindTeamStates(t *testing.T) {
	for _, tc := range []struct {
		team    string
		state   func(*GameState) *cs.TeamState
		wantErr bool
	}{
		{"CT", (*GameState).TeamCounterTerrorists, false},
		{"TERRORIST", (*GameState).TeamTerrorists, false},
		{"Unassigned", nil, false},
		{"Spectator", nil, false},
		{"Bots", nil, true},
	} {
		t.Run(tc.team, func(t *testing.T) {
			h := newBinderHarness("CCSTeam")
			h.binder.bindTeamStates()

			entity := stfake.New(stfake.Spec{Parser: h.stParser, Class: "CCSTeam", ID: 5, Props: []stfake.Prop{
				stfake.P("m_szTeamname", tc.team),
				stfake.P("m_iScore", int32(0)),
				stfake.P("m_szClanTeamname", ""),
			}})
			stfake.Create(entity)

			if tc.wantErr {
				require.Len(t, h.errs, 1)
				assert.ErrorContains(t, h.errs[0], `unexpected team "Bots"`)
			} else {
				assert.Empty(t, h.errs)
			}

			stfake.Update(entity, stfake.P("m_iScore", int32(3)), stfake.P("m_szClanTeamname", "Vitality"))

			if tc.state == nil {
				assert.Nil(t, h.gameState.TeamCounterTerrorists().Entity())
				assert.Nil(t, h.gameState.TeamTerrorists().Entity())
				assert.Empty(t, h.dispatched)

				return
			}

			state := tc.state(h.gameState)
			assert.Same(t, entity, state.Entity())
			assert.Equal(t, []events.ScoreUpdated{
				{OldScore: 0, NewScore: 0, TeamState: state}, // the create packet fires the initial update
				{OldScore: 0, NewScore: 3, TeamState: state},
			}, dispatchedOf[events.ScoreUpdated](h.dispatched))
			assert.Equal(t, []events.TeamClanNameUpdated{
				{OldName: "", NewName: "", TeamState: state},
				{OldName: "", NewName: "Vitality", TeamState: state},
			}, dispatchedOf[events.TeamClanNameUpdated](h.dispatched))
		})
	}
}

func TestStateBinder_BindBombSites(t *testing.T) {
	for _, tc := range []struct {
		name           string
		triggerClasses []string
		wantTriggerIDs []int
	}{
		{"bomb targets", []string{"CBombTarget", "CBaseTrigger"}, []int{7}},
		// CBombTarget is missing in CS2 demos from the early days of the limited test
		{"base triggers without bomb targets", []string{"CBaseTrigger"}, []int{8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newBinderHarness(append([]string{"CCSPlayerResource"}, tc.triggerClasses...)...)
			h.binder.bindBombSites()

			stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CCSPlayerResource", ID: 1, Props: []stfake.Prop{
				stfake.P("m_bombsiteCenterA", [3]float32{1, 2, 3}),
				stfake.P("m_bombsiteCenterB", [3]float32{4, 5, 6}),
			}}))

			for _, class := range tc.triggerClasses {
				id := map[string]int{"CBombTarget": 7, "CBaseTrigger": 8}[class]
				stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: class, ID: id, Props: []stfake.Prop{
					stfake.P("m_vecMins", [3]float32{-1, -2, -3}),
					stfake.P("m_vecMaxs", [3]float32{1, 2, 3}),
				}}))
			}

			assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, h.binder.bombsiteA.center)
			assert.Equal(t, r3.Vector{X: 4, Y: 5, Z: 6}, h.binder.bombsiteB.center)
			assert.ElementsMatch(t, tc.wantTriggerIDs, slices.Collect(maps.Keys(h.binder.triggers)))

			for _, trigger := range h.binder.triggers {
				assert.Equal(t, boundingBoxInformation{min: r3.Vector{X: -1, Y: -2, Z: -3}, max: r3.Vector{X: 1, Y: 2, Z: 3}}, *trigger)
			}
		})
	}
}

func TestStateBinder_BombsiteByIndex(t *testing.T) {
	newBinder := func() *stateBinder {
		return &stateBinder{
			bombsiteA: bombsite{index: -1, center: r3.Vector{X: 1, Y: 1, Z: 1}},
			bombsiteB: bombsite{index: -1, center: r3.Vector{X: 9, Y: 9, Z: 9}},
			triggers: map[int]*boundingBoxInformation{
				3: {min: r3.Vector{}, max: r3.Vector{X: 2, Y: 2, Z: 2}},                    // contains A
				4: {min: r3.Vector{X: 8, Y: 8, Z: 8}, max: r3.Vector{X: 10, Y: 10, Z: 10}}, // contains B
				5: {min: r3.Vector{X: 4, Y: 4, Z: 4}, max: r3.Vector{X: 5, Y: 5, Z: 5}},    // contains neither (de_grind, #280)
			},
		}
	}

	for _, tc := range []struct {
		name      string
		index     int
		wantSite  events.Bombsite
		wantFound bool
	}{
		{"trigger containing A", 3, events.BombsiteA, true},
		{"trigger containing B", 4, events.BombsiteB, true},
		{"trigger containing neither", 5, events.BombsiteUnknown, true},
		{"no trigger (e.g. retakes)", 0, events.BombsiteUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site, found := newBinder().bombsiteByIndex(tc.index)

			assert.Equal(t, tc.wantSite, site)
			assert.Equal(t, tc.wantFound, found)
		})
	}

	t.Run("learned index is cached", func(t *testing.T) {
		b := newBinder()
		b.bombsiteByIndex(3)
		delete(b.triggers, 3)

		site, found := b.bombsiteByIndex(3)

		assert.Equal(t, events.BombsiteA, site)
		assert.True(t, found)
		assert.Equal(t, 3, b.bombsiteA.index)
	})
}

func TestStateBinder_GetClosestBombsiteFromPosition(t *testing.T) {
	b := stateBinder{
		bombsiteA: bombsite{center: r3.Vector{X: 2, Y: 3, Z: 1}},
		bombsiteB: bombsite{center: r3.Vector{X: 4, Y: 5, Z: 7}},
	}

	assert.Equal(t, events.BombsiteA, b.getClosestBombsiteFromPosition(r3.Vector{X: -2, Y: 2, Z: 2}))
	assert.Equal(t, events.BombsiteB, b.getClosestBombsiteFromPosition(r3.Vector{X: 3, Y: 6, Z: 5}))
}

func newBombHarness() *binderHarness {
	h := newBinderHarness("CC4", "CPlantedC4")
	h.binder.bindBomb()

	return h
}

func TestStateBinder_BindBomb(t *testing.T) {
	invalid := uint64(constants.InvalidEntityHandleSource2)
	plantedProps := []string{"m_bBombTicking", "m_bHasExploded", "m_hBombDefuser", "m_bBombDefused"}

	t.Run("pickup and drop", func(t *testing.T) {
		h := newBombHarness()
		pl := addFakeBombCarrier(h.gameState)

		setOwner, _ := createFakeC4(h.stParser, invalid)
		setOwner(testBombPawnHandle)
		assert.Same(t, pl, h.gameState.Bomb().Carrier())

		setOwner(invalid)
		assert.Nil(t, h.gameState.Bomb().Carrier())

		assert.Equal(t, []events.BombPickup{{Player: pl}}, dispatchedOf[events.BombPickup](h.dispatched))
		assert.Equal(t, []events.BombDropped{{Player: pl, EntityID: testBombC4ID}}, dispatchedOf[events.BombDropped](h.dispatched))
	})

	t.Run("planted and exploded", func(t *testing.T) {
		h := newBombHarness()
		h.frame = 42
		pl := addFakeBombCarrier(h.gameState)

		update := createFakePlantedC4WithOwner(h.stParser, testBombPawnHandle, plantedProps...)
		update("m_bHasExploded", true)

		base := events.BombEventBase{Player: pl}
		assert.Equal(t, []events.BombPlanted{{BombEventBase: base}}, dispatchedOf[events.BombPlanted](h.dispatched))
		assert.Equal(t, []events.BombExplode{{BombEventBase: base}}, dispatchedOf[events.BombExplode](h.dispatched))
		assert.Equal(t, []int{42}, h.bombExplodedFrames)
	})

	// e.g. the recording starts after the plant and the planted C4 comes before the planter's pawn in the first packet
	t.Run("planter resolves at the end of the frame", func(t *testing.T) {
		h := newBombHarness()

		createFakePlantedC4WithOwner(h.stParser, testBombPawnHandle, plantedProps...)
		assert.Empty(t, dispatchedOf[events.BombPlanted](h.dispatched))

		pl := addFakeBombCarrier(h.gameState)
		h.endFrame()

		assert.Equal(t, []events.BombPlanted{{BombEventBase: events.BombEventBase{Player: pl}}}, dispatchedOf[events.BombPlanted](h.dispatched))
	})
}

func TestStateBinder_BindHostages(t *testing.T) {
	h := newBinderHarness("CHostage")
	h.binder.bindHostages()

	entity := stfake.New(stfake.Spec{Parser: h.stParser, Class: "CHostage", ID: 30, Props: []stfake.Prop{
		stfake.P("m_nHostageState", int32(cs.HostageStateIdle)),
	}})
	stfake.Create(entity)

	require.Len(t, h.gameState.Hostages(), 1)
	hostage := h.gameState.Hostages()[0]
	assert.Same(t, entity, hostage.Entity())
	assert.Empty(t, h.dispatched, "the initial state is no change")

	stfake.Update(entity, stfake.P("m_nHostageState", int32(cs.HostageStateBeingCarried)))
	stfake.Update(entity, stfake.P("m_nHostageState", int32(cs.HostageStateBeingCarried)))

	assert.Equal(t, []events.HostageStateChanged{
		{OldState: cs.HostageStateIdle, NewState: cs.HostageStateBeingCarried, Hostage: hostage},
	}, dispatchedOf[events.HostageStateChanged](h.dispatched))

	stfake.Destroy(entity)
	assert.Empty(t, h.gameState.Hostages())
}

// newHarnessController returns a connected CCSPlayerController (not created yet) whose pawn is pawnID.
func (h *binderHarness) newHarnessController(id int, steamID uint64, name string, pawnID int) *st.Entity {
	return stfake.New(stfake.Spec{
		Parser: h.stParser,
		Class:  "CCSPlayerController",
		ID:     id,
		Props: []stfake.Prop{
			stfake.P("m_iConnected", uint32(0)),
			stfake.P("m_iszPlayerName", name),
			stfake.P("m_steamID", steamID),
			stfake.P("m_hPawn", uint64(pawnID)),
			stfake.P("m_hPlayerPawn", uint64(pawnID)),
			stfake.P("m_hOriginalControllerOfCurrentPawn", uint64(constants.InvalidEntityHandleSource2)),
		},
	})
}

// newHarnessPawn returns a CCSPlayerPawn (not created yet) with 64 empty weapon slots, controlled by controllerID.
func (h *binderHarness) newHarnessPawn(id, controllerID int) *st.Entity {
	return stfake.New(stfake.Spec{
		Parser: h.stParser,
		Class:  "CCSPlayerPawn",
		ID:     id,
		Props: append(testPawnProps(),
			stfake.P("m_hController", uint64(controllerID)),
			stfake.P("m_flFlashDuration", float32(0)),
			stfake.P("m_pMovementServices.m_nButtonDownMaskPrev", uint64(0)),
		),
	})
}

func TestStateBinder_BindPlayers(t *testing.T) {
	h := newBinderHarness("CCSPlayerController", "CCSPlayerPawn")
	h.binder.bindPlayers()

	// userinfo carries the Steam name, the controller the server-enforced one
	h.binder.rawPlayers[0] = &cs.PlayerInfo{XUID: testSteamIDA, Name: "steam name", UserID: 0}

	ctrl := h.newHarnessController(1, testSteamIDA, "A", 2)
	stfake.Create(ctrl)

	pl := h.gameState.playersByEntityID[1]
	require.NotNil(t, pl)
	assert.Equal(t, "A", pl.Name())
	assert.Equal(t, testSteamIDA, pl.SteamID64())
	assert.Same(t, pl, h.gameState.playersByUserID[0])
	assert.Equal(t, []events.PlayerConnect{{Player: pl}}, dispatchedOf[events.PlayerConnect](h.dispatched))

	stfake.Update(ctrl, stfake.P("m_iszPlayerName", "A2"))
	assert.Equal(t, []events.PlayerNameChange{{Player: pl, OldName: "A", NewName: "A2"}}, dispatchedOf[events.PlayerNameChange](h.dispatched))

	// the pawn binds its weapon slots to the controller's player
	pawn := h.newHarnessPawn(2, 1)
	stfake.Create(pawn)
	stfake.Update(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], uint64(100)))

	require.NotNil(t, h.gameState.weapons[100])
	assert.Same(t, pl, h.gameState.weapons[100].Owner())

	// without CSVCMsg_UserCommands, buttons come from the pawn
	h.resetCaptured()
	stfake.Update(pawn, stfake.P("m_pMovementServices.m_nButtonDownMaskPrev", uint64(1)))
	assert.Equal(t, []events.PlayerButtonsStateUpdate{{Player: pl, ButtonsState: 1}}, dispatchedOf[events.PlayerButtonsStateUpdate](h.dispatched))

	stfake.Destroy(ctrl)

	assert.Nil(t, h.gameState.playersByEntityID[1])
	assert.Nil(t, h.gameState.playersByUserID[0])
	assert.Empty(t, h.binder.dirtyControllers)
}

// newWeaponsHarness binds the Players and Weapons families and returns a player (controller 1, user-ID 0)
// with its pawn 2, registered with the game state's entities like the Parser does.
func newWeaponsHarness(t *testing.T) (*binderHarness, *cs.Player, *st.Entity) {
	t.Helper()

	h := newBinderHarness("CCSPlayerController", "CCSPlayerPawn", "CInferno")
	h.binder.bindPlayers()
	h.binder.bindWeapons()

	h.binder.rawPlayers[0] = &cs.PlayerInfo{XUID: testSteamIDA, Name: "A", UserID: 0}
	stfake.Create(h.newHarnessController(1, testSteamIDA, "A", 2))

	pawn := h.newHarnessPawn(2, 1)
	h.gameState.entities[2] = pawn
	stfake.Create(pawn)

	pl := h.gameState.playersByEntityID[1]
	require.Same(t, pl, h.gameState.Participants().FindByPawnHandle(2))

	h.resetCaptured()

	return h, pl, pawn
}

func TestStateBinder_BindWeaponAndGrenadeProjectile(t *testing.T) {
	h, pl, pawn := newWeaponsHarness(t)

	wepEntity := stfake.NewEntity(testFlashA,
		stfake.P("m_iItemDefinitionIndex", testItemFlash),
		stfake.P("CBodyComponent.m_hModel", testItemFlash),
		stfake.P("m_hOwnerEntity", uint64(2)),
		stfake.P("m_fLastShotTime", nil),
		stfake.P("m_iClip1", nil),
		stfake.P("m_bPinPulled", false),
		stfake.P("m_fThrowTime", float32(0)),
	)
	h.binder.bindWeapon(wepEntity)
	stfake.Update(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], uint64(testFlashA)))

	wep := h.gameState.weapons[testFlashA]
	require.NotNil(t, wep)
	assert.Equal(t, cs.EqFlash, wep.Type())
	assert.Same(t, pl, wep.Owner())
	assert.Equal(t, cs.EqFlash, h.binder.equipmentTypePerModel[testItemFlash])

	// the pin is pulled, the projectile is created a few ticks later
	stfake.Update(wepEntity, stfake.P("m_bPinPulled", true))

	h.frame = 5
	projEntity := stfake.NewEntity(testProjectileID,
		stfake.P("m_hOwnerEntity", uint64(2)),
		stfake.P("CBodyComponent.m_hModel", testItemFlash),
		stfake.P("m_hThrower", uint64(2)),
	)
	h.binder.bindGrenadeProjectiles(projEntity)
	stfake.Create(projEntity)

	proj := h.gameState.grenadeProjectiles[testProjectileID]
	require.NotNil(t, proj)
	assert.Same(t, pl, proj.Thrower())
	assert.Same(t, wepEntity, proj.WeaponInstance().Entity())
	assert.Equal(t, []*cs.Equipment{proj.WeaponInstance()}, h.gameState.thrownGrenades[pl][cs.EqFlash])
	assert.Len(t, dispatchedOf[events.WeaponFire](h.dispatched), 1)
	assert.Equal(t, []events.GrenadeProjectileThrow{{Projectile: proj}}, dispatchedOf[events.GrenadeProjectileThrow](h.dispatched))
	require.Len(t, proj.Trajectory(), 1)
	assert.Equal(t, 5, proj.Trajectory()[0].FrameID)
	assert.Equal(t, 5*time.Second, proj.Trajectory()[0].Time)

	// the flashbang detonates
	h.frame = 6
	stfake.Destroy(projEntity)

	assert.Len(t, dispatchedOf[events.FlashExplode](h.dispatched), 1)
	assert.Equal(t, []events.GrenadeProjectileDestroy{{Projectile: proj}}, dispatchedOf[events.GrenadeProjectileDestroy](h.dispatched))
	assert.Empty(t, h.gameState.grenadeProjectiles)
	assert.Empty(t, h.gameState.thrownGrenades[pl][cs.EqFlash])
}

func TestStateBinder_BindNewInferno(t *testing.T) {
	h, pl, _ := newWeaponsHarness(t)

	infEntity := stfake.New(stfake.Spec{
		Parser: h.stParser,
		Class:  "CInferno",
		ID:     400,
		Props:  []stfake.Prop{stfake.P("m_hOwnerEntity", uint64(2))},
	})
	stfake.Create(infEntity)

	inf := h.gameState.infernos[400]
	require.NotNil(t, inf)
	assert.Same(t, pl, inf.Thrower())
	assert.Empty(t, dispatchedOf[events.InfernoStart](h.dispatched), "delayed to the end of the frame")

	h.endFrame()
	assert.Equal(t, []events.InfernoStart{{Inferno: inf}}, dispatchedOf[events.InfernoStart](h.dispatched))

	stfake.Destroy(infEntity)

	assert.Equal(t, []events.InfernoExpired{{Inferno: inf}}, dispatchedOf[events.InfernoExpired](h.dispatched))
	assert.Empty(t, h.gameState.infernos)
}

// TestStateBinder_BindEntities checks the fan-out: one entity per family's server-class gets bound.
// The families' own tests cover what each binding does.
func TestStateBinder_BindEntities(t *testing.T) {
	h := newBinderHarness("CCSTeam", "CCSPlayerResource", "CBombTarget", "CBaseTrigger", "CCSPlayerController",
		"CCSPlayerPawn", "CInferno", "CC4", "CPlantedC4", "CCSGameRulesProxy", "CHostage")
	h.binder.bindEntities()

	stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CCSTeam", ID: 5, Props: []stfake.Prop{
		stfake.P("m_szTeamname", "CT"),
		stfake.P("m_iScore", int32(0)),
		stfake.P("m_szClanTeamname", ""),
	}}))
	assert.NotNil(t, h.gameState.TeamCounterTerrorists().Entity, "team states")

	stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CBombTarget", ID: 7, Props: []stfake.Prop{
		stfake.P("m_vecMins", [3]float32{}),
		stfake.P("m_vecMaxs", [3]float32{}),
	}}))
	assert.Contains(t, h.binder.triggers, 7, "bomb sites")

	stfake.Create(h.newHarnessController(1, testSteamIDA, "A", 2))
	assert.NotNil(t, h.gameState.playersByEntityID[1], "players")

	stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CInferno", ID: 400, Props: []stfake.Prop{
		stfake.P("m_hOwnerEntity", uint64(constants.InvalidEntityHandleSource2)),
	}}))
	assert.Contains(t, h.gameState.infernos, 400, "weapons and grenades")

	_, c4 := createFakeC4(h.stParser, uint64(constants.InvalidEntityHandleSource2))
	assert.Same(t, c4, csBomb(&h.gameState.bomb).C4, "bomb")

	rules := newRulesEntity(h.stParser, rulesOptions{})
	stfake.Create(rules)
	assert.Same(t, rules, h.gameState.Rules().Entity(), "game rules")

	stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CHostage", ID: 30, Props: []stfake.Prop{
		stfake.P("m_nHostageState", int32(cs.HostageStateIdle)),
	}}))
	assert.Len(t, h.gameState.Hostages(), 1, "hostages")
}
