package demoinfocs

import (
	"fmt"
	"time"

	dp "github.com/markus-wa/godispatch"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// stateBinder binds the game state to the demo's entities, using only the collaborators below, so a
// family can be tested on a bare GameState and synthetic entities without a Parser.
//
// Its families (see GLOSSARY.md) are method groups on this one type: they share these fields and
// reach into each other while binding.
type stateBinder struct {
	gameState        *GameState
	eventDispatcher  *dp.Dispatcher
	demoInfoProvider demoInfoProvider

	// serverClasses is read when a family binds rather than snapshotted up front: the send-tables
	// parser fills its class maps while frames parse, and tests replace the parser on the Parser.
	serverClasses func() st.ServerClasses

	// bombsiteA and bombsiteB get their centers from CCSPlayerResource, their indices from the bomb
	// game-events, see gameEventHandler.bombEvent().
	bombsiteA bombsite
	bombsiteB bombsite
	triggers  map[int]*boundingBoxInformation // Maps entity IDs to triggers (used for bombsites)

	// shortcut: copied from the Parser at construction, so changing p.disableMimicSource1GameEvents
	// afterwards (some tests do) doesn't reach the binder; read it through a func once a binder test needs that.
	disableMimicSource1GameEvents bool

	// clearGrenadeProjectiles drops the tracked grenade projectiles at a round boundary.
	clearGrenadeProjectiles func()

	// setError fails parsing with a fatal error.
	setError func(error)

	// delay runs handler at the end of the frame, once all entities of the packet are created.
	delay        func(handler func())
	currentFrame func() int

	// frameToBombExploded is the gameEventHandler's: a player_hurt without weapon in a frame where the
	// bomb exploded is bomb damage.
	frameToBombExploded map[int]bool

	nextUniqueID func() cs.UniqueID
	currentTime  func() time.Duration

	// hasUserCmdMessages reports whether a CSVCMsg_UserCommands message has been seen, see bindNewPlayerPawn.
	hasUserCmdMessages func() bool

	// the gameEventHandler's bookkeeping of thrown grenades, see GameState.thrownGrenades
	addThrownGrenade    func(thrower *cs.Player, wep *cs.Equipment)
	removeThrownGrenade func(wep *cs.Equipment)
	deleteThrownGrenade func(thrower *cs.Player, wepType cs.EquipmentType)

	rawPlayers            map[int]*cs.PlayerInfo         // The Parser's 'raw' player info (userinfo string table) by slot
	dirtyControllers      map[int]*dirtyPlayerController // Player controllers whose identity / connection state changed in the current entity packet
	provisionalNames      map[*cs.Player]struct{}        // Players whose name isn't from the controller yet (userinfo fallback or SteamID placeholder)
	equipmentTypePerModel map[uint64]cs.EquipmentType    // Used to retrieve the EquipmentType of grenade projectiles based on models value. Source 2 only.
}

// bindGameRules binds the CCSGameRulesProxy entity: round time, freeze time, game phase, warmup,
// overtime, match-start and the round-start / round-end detection.
//
//nolint:funlen,gocognit,gocyclo
func (b *stateBinder) bindGameRules() {
	gameRules := b.serverClasses().FindByName("CCSGameRulesProxy")
	stOnEntityCreated(gameRules, func(entity *st.Entity) {
		grPrefix := func(s string) string {
			return fmt.Sprintf("%s.%s", gameRulesPrefixS2, s)
		}

		b.gameState.rules.entity = entity

		roundTime := entity.MustPropertyValue(grPrefix("m_iRoundTime")).Int()
		hasRescueZone := entity.MustPropertyValue(grPrefix("m_bMapHasRescueZone")).Bool()
		hasBombTarget := entity.MustPropertyValue(grPrefix("m_bMapHasBombTarget")).Bool()

		dispatchRoundStart := func() {
			b.clearGrenadeProjectiles()

			if b.disableMimicSource1GameEvents {
				return
			}

			if b.gameState.TotalRoundsPlayed() > 0 {
				b.eventDispatcher.Dispatch(events.RoundEndOfficial{})
			}

			var objective string

			switch {
			case hasBombTarget:
				objective = "BOMB TARGET"
			case hasRescueZone:
				objective = "HOSTAGE RESCUE"
			default:
				objective = "DEATHMATCH"
			}

			b.gameState.lastRoundStartEvent = &events.RoundStart{
				TimeLimit: roundTime,
				FragLimit: 0, // Always 0, seems hardcoded in the game
				Objective: objective,
			}
		}

		stOnUpdate(entity.Property(grPrefix("m_iRoundTime")), func(val st.PropertyValue) {
			roundTime = val.Int()
		})

		stOnUpdate(entity.Property(grPrefix("m_bFreezePeriod")), func(val st.PropertyValue) {
			newIsFreezetime := val.Bool()
			freezetimeEvent := events.RoundFreezetimeChanged{
				OldIsFreezetime: b.gameState.isFreezetime,
				NewIsFreezetime: newIsFreezetime,
			}

			if b.disableMimicSource1GameEvents {
				b.eventDispatcher.Dispatch(freezetimeEvent)
			} else {
				b.gameState.lastFreezeTimeChangedEvent = &freezetimeEvent
			}

			b.gameState.isFreezetime = newIsFreezetime
		})

		stOnUpdate(entity.Property(grPrefix("m_gamePhase")), func(val st.PropertyValue) {
			oldGamePhase := b.gameState.gamePhase
			b.gameState.gamePhase = cs.GamePhase(val.Int())

			b.eventDispatcher.Dispatch(events.GamePhaseChanged{
				OldGamePhase: oldGamePhase,
				NewGamePhase: b.gameState.gamePhase,
			})

			switch b.gameState.gamePhase { //nolint:exhaustive
			case cs.GamePhaseTeamSideSwitch:
				b.eventDispatcher.Dispatch(events.TeamSideSwitch{})
			case cs.GamePhaseGameHalfEnded:
				b.eventDispatcher.Dispatch(events.GameHalfEnded{})
			}
		})

		stBindProperty(entity, grPrefix("m_totalRoundsPlayed"), &b.gameState.totalRoundsPlayed, stbridge.ValTypeInt)
		stOnUpdate(entity.Property(grPrefix("m_bWarmupPeriod")), func(val st.PropertyValue) {
			oldIsWarmupPeriod := b.gameState.isWarmupPeriod
			b.gameState.isWarmupPeriod = val.Bool()

			b.eventDispatcher.Dispatch(events.IsWarmupPeriodChanged{
				OldIsWarmupPeriod: oldIsWarmupPeriod,
				NewIsWarmupPeriod: b.gameState.isWarmupPeriod,
			})
		})

		stOnUpdate(entity.Property(grPrefix("m_bHasMatchStarted")), func(val st.PropertyValue) {
			oldMatchStarted := b.gameState.isMatchStarted
			newMatchStarted := val.Bool()

			event := events.MatchStartedChanged{
				OldIsStarted: oldMatchStarted,
				NewIsStarted: newMatchStarted,
			}
			if !b.disableMimicSource1GameEvents {
				b.gameState.lastMatchStartedChangedEvent = &event
				// First round start event detection, we can't detect it by listening for a m_eRoundWinReason prop update
				// because there is no update triggered when the first round starts as the prop value is already 0.
				if newMatchStarted {
					winRoundReason := events.RoundEndReason(entity.MustPropertyValue(grPrefix("m_eRoundWinReason")).Int())
					if winRoundReason == events.RoundEndReasonStillInProgress {
						dispatchRoundStart()
					}
				}
			} else {
				b.gameState.isMatchStarted = newMatchStarted
				b.eventDispatcher.Dispatch(event)
			}
		})

		// Incremented at the beginning of a new overtime.
		stOnUpdate(entity.Property(grPrefix("m_nOvertimePlaying")), func(val st.PropertyValue) {
			overtimeCount := val.Int()
			b.eventDispatcher.Dispatch(events.OvertimeNumberChanged{
				OldCount: b.gameState.overtimeCount,
				NewCount: overtimeCount,
			})
			b.gameState.overtimeCount = overtimeCount
		})

		firstUpdateOccurred := false
		// Updated when a round ends or starts.
		// The value 0 means there is no result yet and the round is in progress.
		stOnUpdate(entity.Property(grPrefix("m_eRoundWinReason")), func(val st.PropertyValue) {
			// Ignore the first update that contains initial CCSGameRulesProxy class values.
			if !firstUpdateOccurred {
				firstUpdateOccurred = true
				return
			}

			reason := events.RoundEndReason(val.Int())
			if reason == events.RoundEndReasonStillInProgress {
				dispatchRoundStart()
				return
			}

			message := "UNKNOWN"

			var winner = cs.TeamUnassigned

			switch reason { //nolint:exhaustive
			case events.RoundEndReasonTargetBombed:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_Target_Bombed"
			case events.RoundEndReasonTerroristsEscaped:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_Terrorists_Escaped"
			case events.RoundEndReasonTerroristsWin:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_Terrorists_Win"
			case events.RoundEndReasonHostagesNotRescued:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_Hostages_Not_Rescued"
			case events.RoundEndReasonTerroristsPlanted:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_Terrorists_Planted"
			case events.RoundEndReasonCTSurrender:
				winner = cs.TeamTerrorists
				message = "#SFUI_Notice_CTs_Surrender"
			case events.RoundEndReasonCTsReachedHostage:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_CTs_ReachedHostage"
			case events.RoundEndReasonCTStoppedEscape:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_CTs_PreventEscape"
			case events.RoundEndReasonTerroristsStopped:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_Escaping_Terrorists_Neutralized"
			case events.RoundEndReasonBombDefused:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_Bomb_Defused"
			case events.RoundEndReasonCTWin:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_CTs_Win"
			case events.RoundEndReasonHostagesRescued:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_All_Hostages_Rescued"
			case events.RoundEndReasonTargetSaved:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_Target_Saved"
			case events.RoundEndReasonTerroristsNotEscaped:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_Terrorists_Not_Escaped"
			case events.RoundEndReasonTerroristsSurrender:
				winner = cs.TeamCounterTerrorists
				message = "#SFUI_Notice_Terrorists_Surrender"
			case events.RoundEndReasonGameStart:
				winner = cs.TeamSpectators
				message = "#SFUI_Notice_Game_Commencing"
			case events.RoundEndReasonDraw:
				winner = cs.TeamSpectators
				message = "#SFUI_Notice_Round_Draw"
			}

			var (
				winnerState *cs.TeamState
				loserState  *cs.TeamState
			)

			if winner != cs.TeamUnassigned && winner != cs.TeamSpectators {
				winnerState = b.gameState.Team(winner)
				loserState = winnerState.Opponent()
			}

			if !b.disableMimicSource1GameEvents {
				b.gameState.lastRoundEndEvent = &events.RoundEnd{
					Reason:      reason,
					Message:     message,
					Winner:      winner,
					WinnerState: winnerState,
					LoserState:  loserState,
				}
			}

			b.gameState.currentPlanter = nil
		})

		// TODO: future fields to use
		// "m_bGameRestart"
		// "m_MatchDevice"
		// "m_numBestOfMaps"
		// "m_fWarmupPeriodEnd"
		// "m_timeUntilNextPhaseStarts"

		// TODO: timeout data
		// "m_bTerroristTimeOutActive"
		// "m_bCTTimeOutActive"
		// "m_flTerroristTimeOutRemaining"
		// "m_flCTTimeOutRemaining"
		// "m_nTerroristTimeOuts"
		// "m_nCTTimeOuts"
	})
}
