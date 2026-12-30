package demoinfocs

import (
	"fmt"
	"time"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/dispatch"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// entityBinder binds the demo's entities to the game state (as the gameEventHandler does for game
// events), using only the collaborators below, so a family can be tested on a bare GameState and
// synthetic entities without running a Parser.
//
// shortcut: the GameState's demoInfoProvider still wraps a *Parser (the cs types look players and
// properties up through it), so tests back it with a bare one; make it an interface if a binder test
// needs to control those lookups.
//
// Its families (see GLOSSARY.md) are method groups on this one type: they share these fields and
// reach into each other while binding.
type entityBinder struct {
	gameState       *GameState
	eventDispatcher *dispatch.Dispatcher

	// serverClasses is read when a family binds rather than snapshotted up front: the send-tables
	// parser fills its class maps while frames parse, and tests replace the parser on the Parser.
	serverClasses func() st.ServerClasses

	// bombsiteA and bombsiteB get their centers from CCSPlayerResource, their indices from the bomb
	// game-events, see bombsiteByIndex().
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

	// bombExploded records that the bomb exploded in the current frame: a player_hurt without weapon in
	// that frame is bomb damage. The gameEventHandler owns the record.
	bombExploded func()

	nextUniqueID func() cs.UniqueID
	currentTime  func() time.Duration

	// hasUserCmdMessages reports whether a CSVCMsg_UserCommands message has been seen, see bindNewPlayerPawn.
	hasUserCmdMessages func() bool

	rawPlayers            map[int]*cs.PlayerInfo         // 'Raw' player info from the userinfo string table, by slot
	dirtyControllers      map[int]*dirtyPlayerController // Player controllers whose identity / connection state changed in the current entity packet
	provisionalNames      map[*cs.Player]struct{}        // Players whose name isn't from the controller yet (userinfo fallback or SteamID placeholder)
	equipmentTypePerModel map[uint64]cs.EquipmentType    // Used to retrieve the EquipmentType of grenade projectiles based on models value. Source 2 only.
}

// bindEntities binds every family to its server-classes' entities.
func (b *entityBinder) bindEntities() {
	b.bindTeamStates()
	b.bindBombSites()
	b.bindPlayers()
	b.bindWeapons()
	b.bindBomb()
	b.bindGameRules()
	b.bindHostages()
}

func (b *entityBinder) bindTeamStates() {
	stOnEntityCreated(b.serverClasses().FindByName("CCSTeam"), func(entity *st.Entity) {
		teamVal := entity.MustPropertyValue("m_szTeamname")
		team := teamVal.String()

		var s *cs.TeamState

		switch team {
		case "CT":
			s = &b.gameState.ctState

		case "TERRORIST":
			s = &b.gameState.tState

		case "Unassigned": // Ignore
		case "Spectator": // Ignore

		default:
			b.setError(fmt.Errorf("unexpected team %q", team))
		}

		if s != nil {
			csSetTeamStateEntity(s, entity)

			// Register updates
			var (
				scoreProp *st.Property
				score     int

				clanName string
			)

			scoreProp = entity.Property("m_iScore")

			stOnUpdate(scoreProp, func(val st.PropertyValue) {
				oldScore := score
				score = val.Int()

				b.eventDispatcher.Dispatch(events.ScoreUpdated{
					OldScore:  oldScore,
					NewScore:  val.Int(),
					TeamState: s,
				})
			})

			stOnUpdate(entity.Property("m_szClanTeamname"), func(val st.PropertyValue) {
				oldClanName := clanName
				clanName = val.Str()

				b.eventDispatcher.Dispatch(events.TeamClanNameUpdated{
					OldName:   oldClanName,
					NewName:   clanName,
					TeamState: s,
				})
			})
		}
	})
}

func (b *entityBinder) bindHostages() {
	stOnEntityCreated(b.serverClasses().FindByName("CHostage"), func(entity *st.Entity) {
		entityID := entity.ID()
		b.gameState.hostages[entityID] = csNewHostage(b.gameState.demoInfo, entity)

		stOnDestroy(entity, func() {
			delete(b.gameState.hostages, entityID)
		})

		var state cs.HostageState

		stOnUpdate(entity.Property("m_nHostageState"), func(val st.PropertyValue) {
			oldState := state

			state = cs.HostageState(val.Int())
			if oldState != state {
				b.eventDispatcher.Dispatch(events.HostageStateChanged{OldState: oldState, NewState: state, Hostage: b.gameState.hostages[entityID]})
			}
		})
	})
}
