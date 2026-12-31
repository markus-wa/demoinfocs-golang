package demoinfocs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/dispatch"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// binderHarness exercises entityBinder families without running a Parser: a bare GameState, a real
// dispatcher and a fake send-tables parser that knows only the given server-classes. It captures
// everything the families dispatch or hand back to the Parser.
type binderHarness struct {
	gameState *GameState
	stParser  stfake.Parser
	binder    entityBinder
	frame     int // the binder's current frame

	clearedGrenadeProjectiles int
	bombExplodedFrames        []int
	dispatched                []any
	errs                      []error
	delayed                   []func()
}

func newBinderHarness(classes ...string) *binderHarness {
	// A bare Parser that never parses: it backs the GameState's demoInfoProvider (see the shortcut on
	// entityBinder), through which players look up their pawns, and tracks created entities like a parse does.
	p := new(Parser)
	p.gameState = newGameState(demoInfoProvider{parser: p})

	h := &binderHarness{
		gameState: p.gameState,
		stParser:  stfake.NewParser(classes...),
	}
	h.stParser.OnEntity(p.onEntity)

	dispatcher := new(dispatch.Dispatcher)
	dispatcher.RegisterHandler(func(e any) { h.dispatched = append(h.dispatched, e) })

	var lastID cs.UniqueID

	h.binder = entityBinder{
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

func TestEntityBinder_BindTeamStates(t *testing.T) {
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

func TestEntityBinder_BindHostages(t *testing.T) {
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
			stfake.P("m_pInGameMoneyServices.m_iAccount", int32(0)),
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

// TestEntityBinder_BindEntities checks the fan-out: one entity per family's server-class gets bound.
// The families' own tests cover what each binding does.
func TestEntityBinder_BindEntities(t *testing.T) {
	h := newBinderHarness("CCSTeam", "CCSPlayerResource", "CBombTarget", "CBaseTrigger", "CCSPlayerController",
		"CCSPlayerPawn", "CInferno", "CC4", "CPlantedC4", "CCSGameRulesProxy", "CHostage")
	h.binder.bindEntities()

	stfake.Create(stfake.New(stfake.Spec{Parser: h.stParser, Class: "CCSTeam", ID: 5, Props: []stfake.Prop{
		stfake.P("m_szTeamname", "CT"),
		stfake.P("m_iScore", int32(0)),
		stfake.P("m_szClanTeamname", ""),
	}}))
	assert.NotNil(t, h.gameState.TeamCounterTerrorists().Entity(), "team states")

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
