package demoinfocs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestBindGameRules_RulesAreLive(t *testing.T) {
	p := newParser()
	stParser := stfake.NewParser("CCSGameRulesProxy")
	p.stParser = stParser
	p.entityBinder.bindGameRules()

	rules := p.GameState().Rules()
	assert.Nil(t, rules.Entity())

	gr := func(name string, val any) stfake.Prop {
		return stfake.P(gameRulesPrefixS2+"."+name, val)
	}

	entity := stfake.New(stfake.Spec{
		Parser: stParser,
		Class:  "CCSGameRulesProxy",
		ID:     10,
		Props: []stfake.Prop{
			gr("m_iRoundTime", int32(115)),
			gr("m_bMapHasRescueZone", false),
			gr("m_bMapHasBombTarget", true),
			gr("m_bFreezePeriod", false),
			gr("m_gamePhase", int32(0)),
			gr("m_totalRoundsPlayed", int32(0)),
			gr("m_bWarmupPeriod", false),
			gr("m_bHasMatchStarted", false),
			gr("m_nOvertimePlaying", int32(0)),
			gr("m_eRoundWinReason", int32(0)),
		},
	})

	stfake.Create(entity)

	assert.Same(t, entity, rules.Entity())
	assert.Same(t, rules, p.GameState().Rules())
}

// rulesOptions configures the synthetic CCSGameRulesProxy the harness binds.
type rulesOptions struct {
	hasBombTarget bool
	hasRescueZone bool
	disableMimic  bool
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

	// left over from the previous round, round starts clear it
	h.gameState.grenadeProjectiles[500] = newTestProjectile(500, nil, cstest.Equipment(cs.EqSmoke))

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

func TestEntityBinder_BindGameRules(t *testing.T) {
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

	assert.Empty(t, h.gameState.grenadeProjectiles)
	require.Len(t, dispatchedOf[events.RoundEndOfficial](h.dispatched), 1)
	require.NotNil(t, h.gameState.lastRoundStartEvent)
	assert.Equal(t, 130, h.gameState.lastRoundStartEvent.TimeLimit)
	assert.Equal(t, "BOMB TARGET", h.gameState.lastRoundStartEvent.Objective)
}

func TestEntityBinder_BindGameRules_Objective(t *testing.T) {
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

func TestEntityBinder_BindGameRules_RoundEndReasons(t *testing.T) {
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

func TestEntityBinder_BindGameRules_DisableMimic(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true, disableMimic: true})

	// round start clears the grenade projectiles but records no round-start event
	h.updateProp("m_eRoundWinReason", int32(events.RoundEndReasonStillInProgress))
	assert.Empty(t, h.gameState.grenadeProjectiles)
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

func TestEntityBinder_BindGameRules_GamePhase(t *testing.T) {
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

func TestEntityBinder_BindGameRules_FreezeWarmupOvertime(t *testing.T) {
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

func TestEntityBinder_BindGameRules_MatchStarted(t *testing.T) {
	h := newRulesHarness(t, rulesOptions{hasBombTarget: true})

	// m_eRoundWinReason is still "in progress" (as at create), so starting the match starts the first round
	h.updateProp("m_bHasMatchStarted", true)

	require.NotNil(t, h.gameState.lastMatchStartedChangedEvent)
	assert.False(t, h.gameState.lastMatchStartedChangedEvent.OldIsStarted)
	assert.True(t, h.gameState.lastMatchStartedChangedEvent.NewIsStarted)
	assert.Empty(t, dispatchedOf[events.MatchStartedChanged](h.dispatched), "without mimic the event is recorded, not dispatched")

	require.NotNil(t, h.gameState.lastRoundStartEvent)
	assert.Empty(t, h.gameState.grenadeProjectiles)
}
