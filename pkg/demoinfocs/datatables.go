package demoinfocs

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/go-unassert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// bindEntities binds every family to its server-classes' entities.
func (b *stateBinder) bindEntities() {
	b.bindTeamStates()
	b.bindBombSites()
	b.bindPlayers()
	b.bindWeapons()
	b.bindBomb()
	b.bindGameRules()
	b.bindHostages()
}

//nolint:gocognit,gocyclo,funlen
func (b *stateBinder) bindBomb() {
	bomb := &b.gameState.bomb

	// Track bomb when it is dropped on the ground or being held by a player
	scC4 := b.serverClasses().FindByName("CC4")
	stOnEntityCreated(scC4, func(bombEntity *st.Entity) {
		csBomb(bomb).C4 = bombEntity

		// the last carrier of this C4, so repeated owner updates with the same value don't dispatch BombPickup again.
		// Per C4 rather than bomb.Carrier(): the next round's C4 is a new entity, and its first holder gets a BombPickup
		// even if the same player carried the previous one.
		var pickedUpBy *cs.Player

		setCarrier := func(carrier *cs.Player) {
			if carrier != nil && carrier != pickedUpBy && !b.disableMimicSource1GameEvents {
				b.eventDispatcher.Dispatch(events.BombPickup{
					Player: carrier,
				})
			}

			pickedUpBy = carrier
		}

		stOnUpdate(bombEntity.Property("m_hOwnerEntity"), func(val st.PropertyValue) {
			handle := val.Handle()
			carrier := b.gameState.Participants().FindByPawnHandle(handle)
			dropped := handle == constants.InvalidEntityHandleSource2

			if carrier == nil && !dropped {
				// the owner's pawn may not be known yet (e.g. the C4 comes before it in the first packet), try again at the end of the frame
				b.delay(func() {
					// the C4 may have been destroyed or re-created (same index, new entity) in the meantime
					if b.gameState.entities[bombEntity.ID()] != bombEntity ||
						bombEntity.MustPropertyValue("m_hOwnerEntity").Handle() != handle {
						return
					}

					if carrier := b.gameState.Participants().FindByPawnHandle(handle); carrier != nil {
						setCarrier(carrier)
					}
				})
			}

			// passing the bomb to a player that isn't known yet isn't a drop
			if dropped && pickedUpBy != nil && !b.disableMimicSource1GameEvents {
				b.eventDispatcher.Dispatch(events.BombDropped{
					Player:   pickedUpBy,
					EntityID: bombEntity.ID(),
				})
			}

			setCarrier(carrier)
		})

		// Updated when a player starts/stops planting the bomb
		stOnUpdate(bombEntity.Property("m_bStartedArming"), func(val st.PropertyValue) {
			if val.Bool() { //nolint:nestif
				planterHandle := bombEntity.MustPropertyValue("m_hOwnerEntity").Handle()

				pawnEntity := b.gameState.entities[entityIDFromHandle(planterHandle)]
				if pawnEntity == nil {
					return
				}

				ctlHandle := pawnEntity.MustPropertyValue("m_hController").Handle()

				ctlEntity := b.gameState.entities[entityIDFromHandle(ctlHandle)]
				if ctlEntity == nil {
					return
				}

				ctlID := ctlEntity.ID()

				planter := b.gameState.playersByEntityID[ctlID]
				if planter == nil {
					return
				}

				b.gameState.currentPlanter = planter

				siteNumber := b.gameState.currentPlanter.PlayerPawnEntity().MustPropertyValue("m_nWhichBombZone").Int()
				site := events.BombsiteUnknown

				switch siteNumber {
				case 1:
					site = events.BombsiteA
				case 2:
					site = events.BombsiteB
				case 0:
					site = b.getClosestBombsiteFromPosition(planter.Position())
				}

				if !b.disableMimicSource1GameEvents {
					b.eventDispatcher.Dispatch(events.BombPlantBegin{
						BombEventBase: events.BombEventBase{
							Player: b.gameState.currentPlanter,
							Site:   site,
						},
					})
				}
			} else if b.gameState.currentPlanter != nil {
				b.eventDispatcher.Dispatch(events.BombPlantAborted{Player: b.gameState.currentPlanter})
			}
		})

		stOnDestroy(bombEntity, func() {
			// the bomb was re-created (e.g. round restart) while it was being planted
			if isEntityReplaced(bombEntity) && b.gameState.currentPlanter != nil &&
				bombEntity.MustPropertyValue("m_bStartedArming").Bool() {
				b.eventDispatcher.Dispatch(events.BombPlantAborted{Player: b.gameState.currentPlanter})
			}

			b.gameState.currentPlanter = nil

			b.removeBombEntity(bombEntity)
		})
	})

	// Track bomb when it has been planted
	scPlantedC4 := b.serverClasses().FindByName("CPlantedC4")
	stOnEntityCreated(scPlantedC4, func(bombEntity *st.Entity) {
		csBomb(bomb).PlantedC4 = bombEntity
		// the planter's CC4 is only destroyed later in the same packet, nobody carries the planted bomb
		csBomb(bomb).C4 = nil

		b.gameState.currentPlanter = nil

		ownerProp := bombEntity.MustPropertyValue("m_hOwnerEntity")

		var planter *cs.Player

		findPlanter := func(handle uint64) {
			planter = b.gameState.Participants().FindByPawnHandle(handle)
		}

		// the planter's pawn may not be known yet, e.g. when the recording started after the plant
		// and the planted C4 comes before the pawn in the first packet
		isPlanterPending := false

		if ownerProp.Any != nil {
			handle := ownerProp.Handle()
			findPlanter(handle)

			if planter == nil && handle != constants.InvalidEntityHandleSource2 {
				isPlanterPending = true

				// try again at the end of the frame, once all entities of the packet have been created
				b.delay(func() {
					findPlanter(handle)
				})
			}
		}

		siteNumberVal := bombEntity.MustPropertyValue("m_nBombSite")

		site := events.BombsiteUnknown

		if siteNumberVal.Any != nil {
			siteNumber := siteNumberVal.Int()
			switch siteNumber {
			case 0:
				site = events.BombsiteA
			case 1:
				site = events.BombsiteB
			}
		}

		dispatchBombPlanted := func() {
			if b.disableMimicSource1GameEvents {
				return
			}

			b.eventDispatcher.Dispatch(events.BombPlanted{
				BombEventBase: events.BombEventBase{
					Player: planter,
					Site:   site,
				},
			})
		}

		if isPlanterPending {
			// dispatched after the planter has been looked up again (delayed handlers run in order)
			b.delay(dispatchBombPlanted)
		} else {
			dispatchBombPlanted()
		}

		dispatchBombExplode := func() {
			if b.disableMimicSource1GameEvents {
				return
			}

			b.frameToBombExploded[b.currentFrame()] = true
			b.eventDispatcher.Dispatch(events.BombExplode{
				BombEventBase: events.BombEventBase{
					Player: planter,
					Site:   site,
				},
			})
		}

		if hasExplodedProp := bombEntity.Property("m_bHasExploded"); hasExplodedProp != nil {
			// Set to true when the bomb explodes.
			// m_bBombTicking is not suitable for this: after the round has already been decided,
			// the server may stop the bomb without detonating it (e.g. at half-time or map end).
			hasExploded := false

			stOnUpdate(hasExplodedProp, func(val st.PropertyValue) {
				if val.Any == nil || !val.Bool() || hasExploded {
					return
				}

				hasExploded = true

				dispatchBombExplode()
			})
		} else {
			// Fallback for demos without m_bHasExploded.
			// Set to true when the bomb has been planted and to false when it has been defused or has exploded.
			stOnUpdate(bombEntity.Property("m_bBombTicking"), func(val st.PropertyValue) {
				if val.Any == nil || val.Bool() {
					return
				}

				// At this point the bomb stopped ticking either because it has been defused or has exploded.
				// We detect only explosions here, defuse events are detected with m_bBombDefused updates which seems more suitable.
				// When the bomb is defused, m_bBombTicking is set to false and then m_hBombDefuser is set to nil.
				// It means that if a player is currently defusing the bomb, it's a defuse event.
				if b.gameState.currentDefuser != nil {
					return
				}

				dispatchBombExplode()
			})
		}

		// Updated when a player starts/stops defusing the bomb
		stOnUpdate(bombEntity.Property("m_hBombDefuser"), func(val st.PropertyValue) {
			if val.Any == nil {
				return
			}

			isValidPlayer := val.Handle() != constants.InvalidEntityHandleSource2
			if isValidPlayer {
				defuser := b.gameState.Participants().FindByPawnHandle(val.Handle())
				b.gameState.currentDefuser = defuser
				hasKit := false

				// defuser may be nil for POV demos
				if defuser != nil {
					hasKit = defuser.HasDefuseKit()
				}

				if !b.disableMimicSource1GameEvents {
					b.eventDispatcher.Dispatch(events.BombDefuseStart{
						Player: defuser,
						HasKit: hasKit,
						Site:   site,
					})
				}

				return
			}

			isDefusedVal := bombEntity.MustPropertyValue("m_bBombDefused")

			if isDefusedVal.Any != nil {
				isDefused := isDefusedVal.Bool()
				if !isDefused && b.gameState.currentDefuser != nil {
					b.eventDispatcher.Dispatch(events.BombDefuseAborted{
						Player: b.gameState.currentDefuser,
					})
				}
			}

			b.gameState.currentDefuser = nil
		})

		// Updated when the bomb has been planted and defused.
		stOnUpdate(bombEntity.Property("m_bBombDefused"), func(val st.PropertyValue) {
			if val.Any == nil {
				return
			}

			isDefused := val.Bool()
			if isDefused && !b.disableMimicSource1GameEvents {
				defuser := b.gameState.Participants().FindByPawnHandle(bombEntity.MustPropertyValue("m_hBombDefuser").Handle())
				b.eventDispatcher.Dispatch(events.BombDefused{
					BombEventBase: events.BombEventBase{
						Player: defuser,
						Site:   site,
					},
				})
			}
		})

		stOnDestroy(bombEntity, func() {
			b.gameState.currentDefuser = nil

			b.removeBombEntity(bombEntity)
		})
	})
}

// removeBombEntity unsets the destroyed CC4 or CPlantedC4 from the bomb, keeping its position for Bomb.Position().
func (b *stateBinder) removeBombEntity(entity *st.Entity) {
	bomb := &b.gameState.bomb
	state := csBomb(bomb)

	if entity != state.C4 && entity != state.PlantedC4 {
		return
	}

	state.LastPosition = bomb.Position()

	if entity == state.C4 {
		state.C4 = nil
	} else {
		state.PlantedC4 = nil
	}
}

func (b *stateBinder) bindTeamStates() {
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

func (b *stateBinder) bindBombSites() {
	stOnEntityCreated(b.serverClasses().FindByName("CCSPlayerResource"), func(playerResource *st.Entity) {
		stBindProperty(playerResource, "m_bombsiteCenterA", &b.bombsiteA.center, stbridge.ValTypeVector)
		stBindProperty(playerResource, "m_bombsiteCenterB", &b.bombsiteB.center, stbridge.ValTypeVector)
	})

	onBombTargetEntityCreated := func(target *st.Entity) {
		t := new(boundingBoxInformation)
		b.triggers[target.ID()] = t

		stBindProperty(target, "m_vecMins", &t.min, stbridge.ValTypeVector)
		stBindProperty(target, "m_vecMaxs", &t.max, stbridge.ValTypeVector)
	}

	// CBombTarget is not available with CS2 demos created in the early days of the limited test.
	bombTargetClass := b.serverClasses().FindByName("CBombTarget")
	if bombTargetClass != nil {
		stOnEntityCreated(bombTargetClass, onBombTargetEntityCreated)
		return
	}

	stOnEntityCreated(b.serverClasses().FindByName("CBaseTrigger"), onBombTargetEntityCreated)
}

func (b *stateBinder) bindPlayers() {
	stOnEntityCreated(b.serverClasses().FindByName("CCSPlayerController"), func(player *st.Entity) {
		b.bindNewPlayerController(player)
	})
	stOnEntityCreated(b.serverClasses().FindByName("CCSPlayerPawn"), func(player *st.Entity) {
		b.bindNewPlayerPawn(player)
	})
}

// playerUserID returns the user-ID under which a player with the given raw info is registered
// (-1 if there is no raw info). Game-event user-IDs only carry the slot in the low byte.
func playerUserID(rp *cs.PlayerInfo) int {
	userID := -1

	if rp != nil {
		userID = rp.UserID
	}

	if userID <= math.MaxUint16 {
		userID &= 0xff
	}

	return userID
}

// getOrCreatePlayerFromControllerEntity returns the player bound to the given CCSPlayerController,
// creating it if necessary.
//
// The controller is the source of truth for a player's identity: Name and SteamID64 come from its
// m_iszPlayerName and m_steamID props (the name the server enforces & the scoreboard shows, which
// may differ from the Steam name in the userinfo string table & player_connect event, e.g. on
// FACEIT - see #692). The userinfo string table is only used to map the controller to a user-ID.
//
// If the controller's slot is taken over by a different person (different m_steamID), a new
// *Player is created - an existing player's SteamID64 is never changed. The *Player is kept per
// controller slot (or live user-ID): a person reconnecting into a different slot gets a new *Player.
//
// Controller prop updates call this once all of the controller's updates in an entity packet are applied
// (see bindNewPlayerController), so it always sees the controller's complete state - never a half-applied
// take-over.
func (b *stateBinder) getOrCreatePlayerFromControllerEntity(controllerEntity *st.Entity) *cs.Player {
	controllerEntityID := controllerEntity.ID()
	b.gameState.playerControllerEntities[controllerEntityID] = controllerEntity

	steamID := controllerEntity.MustPropertyValue("m_steamID").Uint64()
	name := controllerEntity.MustPropertyValue("m_iszPlayerName").String()
	isBot := steamID == 0
	rp := b.rawPlayerForController(controllerEntity, isBot)
	userID := playerUserID(rp)

	player := b.gameState.playersByEntityID[controllerEntityID]
	if player == nil && rp != nil {
		player = b.gameState.playersByUserID[userID]
	}

	// A different person (or a bot replacing a human & vice versa) took over the slot.
	// The controller entity is usually re-created when that happens, but may also be updated in place.
	var replacedInPlace *cs.Player

	if player != nil && player.SteamID64() != steamID {
		delete(b.provisionalNames, player)

		if player.Entity() == controllerEntity {
			replacedInPlace = player
			b.unbindReplacedPlayer(player)
		}

		player = nil
	}

	name, provisional := playerNameFromController(name, steamID, isBot, rp)

	if player == nil {
		player = b.newPlayerFromController(steamID, name, provisional)
	} else {
		b.setPlayerName(player, name, isBot, provisional)
	}

	state := csPlayer(player)

	if name != "" {
		state.IsUnknown = false
	} else if state.Name == "" {
		// see #162: some demos since November 2019 have connected players without a name,
		// GOTV calls them "unknown" too.
		state.Name = "unknown"
		state.IsUnknown = true
	}

	state.UserID = userID
	state.Entity = controllerEntity
	state.EntityID = controllerEntityID

	b.gameState.playersByEntityID[controllerEntityID] = player

	if rp != nil {
		b.gameState.playersByUserID[userID] = player
	}

	if replacedInPlace != nil {
		b.takeOverInPlace(player, controllerEntity)
	}

	return player
}

// rawPlayerForController returns the raw player info (userinfo string table) of a controller, if any.
func (b *stateBinder) rawPlayerForController(controllerEntity *st.Entity, isBot bool) *cs.PlayerInfo {
	controllerEntityID := controllerEntity.ID()

	// In regular demos player slots map to controller entities 1:1 (slot N is entity N+1),
	// so the raw info for this controller lives at slot controllerEntityID-1. Match against
	// the controller's props to make sure the slot really belongs to this entity - after a
	// bot slot's name is re-used the slot-first lookup would otherwise bind a stale entry.
	rp := b.matchRawPlayerToController(controllerEntityID-1, isBot, controllerEntity)

	if rp == nil {
		// Fallback (e.g. broadcast drift, see #655): scan raw info by XUID (humans) or name
		// (bots). Iterates slots in ascending order so the result is deterministic; a naive
		// map range randomly bound a re-used bot name to a stale entry, registering the same
		// *Player under two user-IDs (see #692).
		for _, slot := range slices.Sorted(maps.Keys(b.rawPlayers)) {
			if r := b.matchRawPlayerToController(slot, isBot, controllerEntity); r != nil {
				rp = r

				break
			}
		}
	}

	if rp == nil {
		rp = b.rawPlayers[controllerEntityID-1]
	}

	return rp
}

func (b *stateBinder) newPlayerFromController(steamID uint64, name string, provisional bool) *cs.Player {
	player := csNewPlayer(b.gameState.demoInfo)
	state := csPlayer(player)
	state.SteamID64 = steamID
	state.Name = name

	if provisional && name != "" {
		b.provisionalNames[player] = struct{}{}
	}

	b.gameState.indexPlayerBySteamID(player)

	return player
}

// takeOverInPlace hands a controller that was taken over in place to its new occupant, player.
func (b *stateBinder) takeOverInPlace(player *cs.Player, controllerEntity *st.Entity) {
	// the pawn's weapons now belong to the new occupant (see bindPlayerWeapons)
	for _, wep := range b.gameState.playerWeapons(player) {
		csEquipment(wep).Owner = player
	}

	b.gameState.updateLastKnownGrenadeWeapons(player)

	// update handlers don't fire the controller's current state for in-place take-overs
	b.connectPlayerIfConnected(player, controllerEntity)
}

// playerNameFromController returns the name to use for a controller's player. Some servers create the
// controller before naming it - with an empty name or the SteamID as a placeholder. The userinfo name is
// used until the controller has a real one; provisional reports that the name isn't the controller's yet.
func playerNameFromController(name string, steamID uint64, isBot bool, rp *cs.PlayerInfo) (string, bool) {
	provisional := name == "" || isSteamIDPlaceholderName(name, steamID)
	if provisional && rp != nil && !isBot && rp.XUID == steamID && rp.Name != "" {
		return rp.Name, true
	}

	return name, provisional
}

// isSteamIDPlaceholderName reports whether a controller name is just the player's SteamID64,
// which some servers use until the player's real name is set.
func isSteamIDPlaceholderName(name string, steamID uint64) bool {
	return steamID != 0 && name == strconv.FormatUint(steamID, 10)
}

// unbindReplacedPlayer detaches a player from a controller that was taken over in place by a different
// person, so the stale *Player neither stays connected nor reads the new occupant's entity data.
func (b *stateBinder) unbindReplacedPlayer(player *cs.Player) {
	state := csPlayer(player)
	state.Entity = nil // EntityID is kept for reference

	if !state.ConnectDispatched {
		return
	}

	state.ConnectDispatched = false

	b.eventDispatcher.Dispatch(events.PlayerDisconnected{
		Player: player,
	})
}

// dirtyPlayerController is a player controller whose identity or connection state changed
// in the entity packet currently being applied.
type dirtyPlayerController struct {
	entity            *st.Entity
	connectionChanged bool
}

func (b *stateBinder) markPlayerControllerDirty(controllerEntity *st.Entity) *dirtyPlayerController {
	d := b.dirtyControllers[controllerEntity.ID()]
	if d == nil || d.entity != controllerEntity {
		d = &dirtyPlayerController{entity: controllerEntity}
		b.dirtyControllers[controllerEntity.ID()] = d
	}

	return d
}

// flushPlayerControllerUpdates applies all pending controller identity & connection changes.
// Controllers are normally flushed one by one once their own updates are applied (see
// bindNewPlayerController); this is the backstop at the end of each entity packet.
func (b *stateBinder) flushPlayerControllerUpdates() {
	if len(b.dirtyControllers) == 0 {
		return
	}

	for _, id := range slices.Sorted(maps.Keys(b.dirtyControllers)) {
		b.flushPlayerController(id)
	}
}

// flushPlayerController applies the pending identity & connection changes of one controller.
func (b *stateBinder) flushPlayerController(controllerEntityID int) {
	d := b.dirtyControllers[controllerEntityID]
	if d == nil {
		return
	}

	delete(b.dirtyControllers, controllerEntityID)

	pl := b.getOrCreatePlayerFromControllerEntity(d.entity)

	if d.connectionChanged {
		b.applyControllerConnectionState(pl, d.entity)
	}
}

func (b *stateBinder) applyControllerConnectionState(pl *cs.Player, controllerEntity *st.Entity) {
	state := controllerEntity.MustPropertyValue("m_iConnected").Uint32()

	isDisconnection := state == 8
	if isDisconnection {
		csPlayer(pl).ConnectDispatched = false

		b.eventDispatcher.Dispatch(events.PlayerDisconnected{
			Player: pl,
		})

		return
	}

	if state != 0 {
		csPlayer(pl).ConnectDispatched = false

		return
	}

	b.connectPlayerIfConnected(pl, controllerEntity)
}

// connectPlayerIfConnected marks a player as connected and dispatches PlayerConnect / BotConnect
// if the controller's m_iConnected state says it's connected and the player wasn't before.
func (b *stateBinder) connectPlayerIfConnected(player *cs.Player, controllerEntity *st.Entity) {
	state, ok := controllerEntity.PropertyValue("m_iConnected")
	if !ok || csPlayer(player).ConnectDispatched || state.Uint32() != 0 {
		return
	}

	csPlayer(player).ConnectDispatched = true

	if player.SteamID64() != 0 {
		b.eventDispatcher.Dispatch(events.PlayerConnect{Player: player})
	} else {
		b.eventDispatcher.Dispatch(events.BotConnect{Player: player})
	}
}

// setPlayerName applies a (controller) name to an existing player and dispatches PlayerNameChange
// for humans if it changed. The old name is always taken from the player, never from a game-event.
//
// provisional means the name isn't the controller's real name yet (userinfo fallback or SteamID
// placeholder): it never replaces a real name, and replacing it isn't a name change.
func (b *stateBinder) setPlayerName(player *cs.Player, name string, isBot, provisional bool) {
	_, wasProvisional := b.provisionalNames[player]
	if !provisional {
		delete(b.provisionalNames, player)
	}

	state := csPlayer(player)

	if name == "" || state.Name == name {
		return
	}

	if provisional && !wasProvisional && !state.IsUnknown {
		return
	}

	oldName := state.Name
	wasUnknown := state.IsUnknown
	state.Name = name

	if provisional {
		b.provisionalNames[player] = struct{}{}
	}

	// A renamed bot controller is treated as the same bot without dispatching an event, and a player
	// getting its first real name (from unknown or a provisional name) isn't a name change either.
	if isBot || player.IsBot() || wasUnknown || wasProvisional {
		return
	}

	b.eventDispatcher.Dispatch(events.PlayerNameChange{
		Player:  player,
		OldName: oldName,
		NewName: name,
	})
}

// matchRawPlayerToController returns the raw player info at the given slot if it belongs to
// the given controller entity: humans by XUID, bots by name (both from controller props).
func (b *stateBinder) matchRawPlayerToController(slot int, isBot bool, controllerEntity *st.Entity) *cs.PlayerInfo {
	r := b.rawPlayers[slot]
	if r == nil {
		return nil
	}

	if !isBot && !r.IsFakePlayer && r.XUID != 0 && r.XUID == controllerEntity.Property("m_steamID").Value().Uint64() {
		return r
	}

	if isBot && r.IsFakePlayer && r.XUID == 0 && r.Name == controllerEntity.MustPropertyValue("m_iszPlayerName").String() {
		return r
	}

	return nil
}

func (b *stateBinder) bindNewPlayerController(controllerEntity *st.Entity) {
	pl := b.getOrCreatePlayerFromControllerEntity(controllerEntity)

	// the player bound to this controller may be replaced if a different person takes over the slot
	currentPlayer := func() *cs.Player {
		if current := b.gameState.playersByEntityID[controllerEntity.ID()]; current != nil {
			return current
		}

		return pl
	}

	// The controller's name & SteamID are the source of truth for the player's identity.
	// Prop update handlers fire per field in field-path order (m_iConnected, m_iszPlayerName, m_steamID),
	// so reacting to each of them directly would see a half-applied update when a different person takes
	// over a slot - e.g. renaming the previous occupant to the new name.
	// The handlers only mark the controller dirty; the changes are applied once all of the controller's
	// updates in the packet are.
	stOnUpdateFinished(controllerEntity, func() {
		b.flushPlayerController(controllerEntity.ID())
	})

	syncIdentity := func(st.PropertyValue) {
		b.markPlayerControllerDirty(controllerEntity)
	}

	stOnUpdate(controllerEntity.Property("m_iszPlayerName"), syncIdentity)
	stOnUpdate(controllerEntity.Property("m_steamID"), syncIdentity)

	stOnUpdate(controllerEntity.Property("m_iConnected"), func(st.PropertyValue) {
		b.markPlayerControllerDirty(controllerEntity).connectionChanged = true
	})

	stOnDestroy(controllerEntity, func() {
		pl := currentPlayer()
		csPlayer(pl).ConnectDispatched = false

		if d := b.dirtyControllers[controllerEntity.ID()]; d != nil && d.entity == controllerEntity {
			delete(b.dirtyControllers, controllerEntity.ID())
		}

		delete(b.provisionalNames, pl)
		delete(b.gameState.playersByEntityID, controllerEntity.ID())
		delete(b.gameState.playerControllerEntities, controllerEntity.ID())

		// A controller without userinfo creates an "unknown" player that's never entered in
		// playersByUserID - its user-ID can belong to another, connected player.
		if b.gameState.playersByUserID[pl.UserID()] == pl {
			delete(b.gameState.playersByUserID, pl.UserID())
		}
	})
}

//nolint:funlen
func (b *stateBinder) bindNewPlayerPawn(pawnEntity *st.Entity) {
	var prevControllerHandle uint64

	getPlayerFromPawnEntity := func(pawnEntity *st.Entity) *cs.Player {
		controllerProp, hasProp := pawnEntity.PropertyValue("m_hController")
		if !hasProp {
			return nil
		}

		return b.gameState.Participants().FindByControllerHandle(controllerProp.Handle())
	}

	stOnUpdate(pawnEntity.Property("m_hController"), func(controllerHandleVal st.PropertyValue) {
		controllerHandle := controllerHandleVal.Handle()
		if controllerHandle == constants.InvalidEntityHandleSource2 || controllerHandle == prevControllerHandle {
			return
		}

		prevControllerHandle = controllerHandle

		controllerEntityID := int(controllerHandle & constants.EntityHandleIndexMaskSource2)
		controllerEntity := b.gameState.playerControllerEntities[controllerEntityID]

		pl := b.getOrCreatePlayerFromControllerEntity(controllerEntity)

		// the controller's player may be replaced by an in-place take-over while the pawn lives on
		b.bindPlayerWeapons(pawnEntity, func() *cs.Player {
			if current := b.gameState.playersByEntityID[controllerEntityID]; current != nil {
				return current
			}

			return pl
		})
	})

	stOnUpdate(pawnEntity.Property("m_flFlashDuration"), func(val st.PropertyValue) {
		pl := getPlayerFromPawnEntity(pawnEntity)
		if pl == nil {
			return
		}

		if val.Float() == 0 {
			csPlayer(pl).FlashTick = 0
		} else {
			csPlayer(pl).FlashTick = b.gameState.ingameTick
		}

		if val.Float() > 0 && len(b.gameState.flyingFlashbangs) > 0 {
			// The detonation (projectile OnDestroy) and these m_flFlashDuration updates arrive in the
			// same frame but in an unspecified order, so we can't yet know which projectile caused
			// this. Buffer the flashed pawn and pair it with the flashbang that detonated this frame
			// at the end of the frame (see processFlyingFlashbangs).
			b.gameState.flashedEntitiesThisFrame = append(b.gameState.flashedEntitiesThisFrame, pl.EntityID())
		}
	})

	spottedByMaskProp := pawnEntity.Property("m_bSpottedByMask.0000")
	if spottedByMaskProp != nil {
		spottersChanged := func(val st.PropertyValue) {
			pl := getPlayerFromPawnEntity(pawnEntity)
			if pl == nil {
				return
			}

			b.eventDispatcher.Dispatch(events.PlayerSpottersChanged{Spotted: pl})
		}

		stOnUpdate(spottedByMaskProp, spottersChanged)
		stOnUpdate(pawnEntity.Property("m_bSpottedByMask.0001"), spottersChanged)
	}

	// Legacy fallback for demos that don't contain CSVCMsg_UserCommands messages.
	// The m_nButtonDownMaskPrev prop was removed in the 2026-07-09 CS2 update; on
	// newer demos this prop is absent and button state comes from CSVCMsg_UserCommands messages
	// instead. When both are present, the user command messages take precedence.
	buttonDownMaskProp := pawnEntity.Property("m_pMovementServices.m_nButtonDownMaskPrev")
	if !b.hasUserCmdMessages() && buttonDownMaskProp != nil {
		stOnUpdate(buttonDownMaskProp, func(val st.PropertyValue) {
			pl := getPlayerFromPawnEntity(pawnEntity)
			if pl == nil {
				return
			}

			state := val.Uint64()
			csPlayer(pl).ButtonsPressedState = state

			b.eventDispatcher.Dispatch(events.PlayerButtonsStateUpdate{
				Player:       pl,
				ButtonsState: state,
			})
		})
	}
}

// bindPlayerWeapons keeps gs.weapons current for the pawn's weapon slots (m_hMyWeapons), which Player.Weapons() and
// the parser's weapon lookups (GameState.playerWeapons()) read, and sets the weapons' owner to currentPlayer().
func (b *stateBinder) bindPlayerWeapons(pawnEntity *st.Entity, currentPlayer func() *cs.Player) {
	getWep := func(wepSlotPropertyValue st.PropertyValue) *cs.Equipment {
		handle := wepSlotPropertyValue.Uint64()
		entityID := int(handle & constants.EntityHandleIndexMaskSource2)
		wep := b.gameState.weapons[entityID]

		// If the index is re-used for a new weapon (see sendtables.Entity.Replaced()), the map may still hold the
		// previous weapon when the pawn gets the new one before the new weapon entity is created in the same packet.
		// The other way around (new weapon created first) the pawn may still reference the previous serial in
		// slots that haven't been updated yet, so only a newer serial makes the entry stale.
		isStale := wep != nil && wep.Entity() != nil && isNewerSerial(handleSerial(handle), wep.Entity().SerialNum())

		if wep == nil || isStale {
			// sometimes a weapon is assigned to a player before the weapon entity is created
			wep = csNewEquipment(b.gameState.demoInfo, nil, cs.EqUnknown, b.nextUniqueID())
			b.gameState.weapons[entityID] = wep
		}

		return wep
	}

	for _, slot := range constants.PlayerWeaponSlotProps {
		updateWeapon := func(val st.PropertyValue) {
			if val.Any == nil {
				return
			}

			csEquipment(getWep(val)).Owner = currentPlayer()

			// Track grenades for the fallback in bindGrenadeProjectiles (#580), also mid-frame.
			// Not deleted when a grenade disappears from the inventory - see updateLastKnownGrenadeWeapons.
			b.gameState.updateLastKnownGrenadeWeapons(currentPlayer())
		}

		property := pawnEntity.Property(slot)
		updateWeapon(property.Value())
		stOnUpdate(property, updateWeapon)
	}
}

func (b *stateBinder) bindWeapons() {
	for _, sc := range b.serverClasses().All() {
		hasIndexProp := false
		hasClipProp := false
		hasThrower := false

		for _, prop := range sc.PropertyEntries() {
			if prop == "m_iItemDefinitionIndex" {
				hasIndexProp = true
			}

			if prop == "m_iClip1" {
				hasClipProp = true
			}

			if prop == "m_hThrower" {
				hasThrower = true
			}
		}

		isEquipmentClass := hasClipProp && hasIndexProp

		if isEquipmentClass {
			stOnEntityCreated(sc, b.bindWeapon)
		}

		if hasThrower {
			stOnEntityCreated(sc, b.bindGrenadeProjectiles)
		}
	}

	stOnEntityCreated(b.serverClasses().FindByName("CInferno"), b.bindNewInferno)
}

// bindGrenadeProjectiles keeps track of the location of live grenades (gameState.grenadeProjectiles), actively thrown by players.
// It does NOT track the location of grenades lying on the ground, i.e. that were dropped by dead players.
// equipmentTypeFromProjectileClass resolves a grenade type from the projectile entity's server
// class. Used as a fallback when the model hash isn't yet in equipmentTypePerModel.
func equipmentTypeFromProjectileClass(className string) cs.EquipmentType {
	switch className {
	case "CFlashbangProjectile":
		return cs.EqFlash
	case "CHEGrenadeProjectile":
		return cs.EqHE
	case "CSmokeGrenadeProjectile":
		return cs.EqSmoke
	case "CDecoyProjectile":
		return cs.EqDecoy
	case "CMolotovProjectile":
		// Molotov and incendiary share this projectile class and are only distinguishable by model,
		// so this fallback can't tell them apart - default to molotov.
		return cs.EqMolotov
	}

	return cs.EqUnknown
}

//nolint:funlen,gocognit
func (b *stateBinder) bindGrenadeProjectiles(entity *st.Entity) {
	entityID := entity.ID()

	id := b.nextUniqueID()

	var thrower *cs.Player

	if ownerEntVal := entity.MustPropertyValue("m_hOwnerEntity"); ownerEntVal.Any != nil {
		thrower = b.gameState.demoInfo.FindPlayerByPawnHandle(ownerEntVal.Handle())
	}

	proj := csNewGrenadeProjectile(b.gameState.demoInfo, entity, thrower, id)
	b.gameState.grenadeProjectiles[entityID] = proj

	addTrajectoryEntry := func() {
		state := csGrenadeProjectile(proj)
		trajectory, _ := state.Trajectory.([]cs.TrajectoryEntry)
		trajectory = append(trajectory, cs.TrajectoryEntry{
			Tick:     b.gameState.ingameTick,
			Position: proj.Position(),
			FrameID:  b.currentFrame(),
			Time:     b.currentTime(),
		})
		state.Trajectory = trajectory
	}

	var wep cs.EquipmentType

	stOnCreateFinished(entity, func() { //nolint:wsl
		modelVal := entity.MustPropertyValue("CBodyComponent.m_hModel")

		if modelVal.Any != nil {
			model := modelVal.Uint64()

			if weaponType, exists := b.equipmentTypePerModel[model]; exists {
				wep = weaponType
			} else {
				// The model hash isn't in equipmentTypePerModel yet (it's built lazily from weapon
				// entities), e.g. on a mid-round GOTV start or a post-patch model variant. Fall back
				// to the projectile's server class.
				wep = equipmentTypeFromProjectileClass(entity.ServerClass().Name())

				switch wep { //nolint:exhaustive // only the two warning cases are of interest
				case cs.EqUnknown:
					b.eventDispatcher.Dispatch(events.ParserWarn{
						Message: fmt.Sprintf("unknown grenade model %d", model),
						Type:    events.WarnTypeUnknownGrenadeModel,
					})
				case cs.EqMolotov:
					// CMolotovProjectile is shared by molotov and incendiary; the class alone can't
					// tell them apart, so EqMolotov here is a best-effort guess - warn so consumers
					// know WeaponInstance.Type may be wrong for this projectile.
					b.eventDispatcher.Dispatch(events.ParserWarn{
						Message: fmt.Sprintf("grenade model %d unknown; guessed molotov from class (may be incendiary)", model),
						Type:    events.WarnTypeUnknownGrenadeModel,
					})
				}
			}
		}

		// copy the weapon so it doesn't get overwritten by a new entity in gameState.weapons
		wepCopy := *b.thrownGrenadeWeapon(proj.Thrower(), throwerPawnID(entity), wep)
		wepState := csEquipment(&wepCopy)
		wepState.OriginalString = ""
		wepState.Projectile = proj // its Owner() is the thrower
		csGrenadeProjectile(proj).WeaponInstance = &wepCopy

		unassert.NotNilf(proj.WeaponInstance().Owner(), "thrownGrenadeWeapon() returned weapon instance with Owner()=nil")

		b.gameState.addThrownGrenade(proj.Thrower(), proj.WeaponInstance())

		if proj.WeaponInstance().Type() == cs.EqFlash {
			b.gameState.flyingFlashbangs = append(b.gameState.flyingFlashbangs, &flyingFlashbang{
				projectile: proj,
			})
		}

		addTrajectoryEntry()

		if !b.disableMimicSource1GameEvents {
			b.eventDispatcher.Dispatch(events.WeaponFire{
				Shooter: proj.Thrower(),
				Weapon:  proj.WeaponInstance(),
			})
		}

		b.eventDispatcher.Dispatch(events.GrenadeProjectileThrow{
			Projectile: proj,
		})
	})

	stOnDestroy(entity, func() {
		addTrajectoryEntry()

		// a replaced projectile (e.g. round restart) didn't detonate
		if wep == cs.EqFlash && !b.disableMimicSource1GameEvents && !isEntityReplaced(entity) {
			b.eventDispatcher.Dispatch(events.FlashExplode{
				GrenadeEventBase: events.GrenadeEventBase{
					GrenadeType:     cs.EqFlash,
					Grenade:         proj.WeaponInstance(),
					Projectile:      proj,
					Position:        proj.Position(),
					Thrower:         proj.Thrower(),
					GrenadeEntityID: entity.ID(),
				},
			})

			// Mark the entry for the projectile that actually detonated (entity-keyed), not the
			// head of the queue - otherwise a zero-victim detonation while another flashbang is
			// airborne shifts victim attribution by one for the rest of the round.
			for _, flashbang := range b.gameState.flyingFlashbangs {
				if flashbang.projectile == proj {
					flashbang.explodedFrame = b.currentFrame()
					flashbang.position = proj.Position()

					break
				}
			}
		}

		b.nadeProjectileDestroyed(proj)
	})

	// the last player m_hThrower resolved to, for Thrower() once it doesn't resolve anymore
	stOnUpdate(entity.Property("m_hThrower"), func(val st.PropertyValue) {
		if val.Any == nil {
			return
		}

		if thrower := b.gameState.demoInfo.FindPlayerByPawnHandle(val.Handle()); thrower != nil {
			csGrenadeProjectile(proj).Thrower = thrower
		}
	})

	// Some demos don't have this property as it seems
	// So we need to check for nil and can't send out bounce events if it's missing
	if bounceProp := entity.Property("m_nBounces"); bounceProp != nil {
		stOnUpdate(bounceProp, func(val st.PropertyValue) {
			if val.Any == nil {
				return
			}

			bounceNumber := val.Int()
			if bounceNumber != 0 {
				b.eventDispatcher.Dispatch(events.GrenadeProjectileBounce{
					Projectile: proj,
					BounceNr:   bounceNumber,
				})
			}

			addTrajectoryEntry()
		})
	}
}

// thrownGrenadeWeapon returns the weapon instance of the grenade of the given type that the pawn (-1 if unknown)
// of the thrower (may be nil) just threw.
func (b *stateBinder) thrownGrenadeWeapon(thrower *cs.Player, pawnID int, wepType cs.EquipmentType) *cs.Equipment {
	// always taken, even if unused, so UniqueIDs don't depend on which weapon is found
	id := b.nextUniqueID()

	// The weapon primed for the throw (see bindWeapon). It's the thrown one even if the last grenade of the
	// type left the inventory and another one was picked up on the same tick, and even if the weapon was
	// removed or destroyed before the projectile entity was created (#580).
	if wep := b.gameState.grenadeThrowWeapon(pawnID, wepType); wep != nil {
		return wep
	}

	// No usable priming: the weapon's updates weren't networked (e.g. out of the recording's PVS), or the record
	// ended too long ago (e.g. the projectile entity entered a POV recording's PVS late). The inventory's weapon of the type.
	wepInstance := b.gameState.getPlayerWeapon(thrower, wepType, "", id)

	// The weapon may also have left the inventory before the projectile entity was created (#580), or with the
	// throw on POV demos where the projectile entity entered the PVS later. Then getPlayerWeapon() returns a new
	// one without an entity, so fall back to the last-known weapon of that type.
	if wepInstance.Entity() == nil {
		if lastKnownWep := b.gameState.lastKnownGrenadeWeapon(thrower, wepInstance.Type()); lastKnownWep != nil {
			wepInstance = lastKnownWep
		}
	}

	return wepInstance
}

// throwerPawnID returns the entity ID of the projectile's thrower pawn, -1 if unknown.
func throwerPawnID(entity *st.Entity) int {
	for _, prop := range [2]string{"m_hOwnerEntity", "m_hThrower"} {
		if val, ok := entity.PropertyValue(prop); ok && val.Any != nil {
			if id := entityIDFromHandle(val.Handle()); id >= 0 {
				return id
			}
		}
	}

	return -1
}

// Separate function because we also use it in round_officially_ended (issue #42)
func (b *stateBinder) nadeProjectileDestroyed(proj *cs.GrenadeProjectile) {
	// If the grenade projectile entity is destroyed AFTER round_officially_ended
	// we already executed this code when we received that event.
	if _, exists := b.gameState.grenadeProjectiles[proj.Entity().ID()]; !exists {
		return
	}

	b.eventDispatcher.Dispatch(events.GrenadeProjectileDestroy{
		Projectile: proj,
	})

	delete(b.gameState.grenadeProjectiles, proj.Entity().ID())

	// A replaced projectile (its index was re-used, e.g. on a round restart) didn't detonate - it won't flash
	// anybody, spawn an inferno or expire.
	replaced := isEntityReplaced(proj.Entity())
	wepType := proj.WeaponInstance().Type()

	if wepType == cs.EqFlash && !replaced {
		b.gameState.lastFlash.projectileByPlayer[proj.Thrower()] = proj
	}

	// We delete from the Owner.ThrownGrenades (only if not inferno or smoke, because they will be deleted when they expire)
	isInferno := wepType == cs.EqMolotov || wepType == cs.EqIncendiary
	isSmoke := wepType == cs.EqSmoke
	isDecoy := wepType == cs.EqDecoy

	if replaced || (!isInferno && !isSmoke && !isDecoy) {
		b.gameState.removeThrownGrenade(proj.WeaponInstance())
	}

	if isInferno && !replaced {
		if ownerVal := proj.Entity().MustPropertyValue("m_hOwnerEntity"); ownerVal.Any != nil {
			b.linkInfernoProjectile(pendingInfernoLink{
				frame:       b.currentFrame(),
				ownerHandle: ownerVal.Handle(),
				projectile:  proj,
			})
		}
	}
}

// linkInfernoProjectile links an inferno (CInferno entity) to the molotov / incendiary projectile it
// was spawned from, so FireGrenadeStart / FireGrenadeExpired can carry the projectile.
//
// The CInferno entity has no property referencing the projectile. However the server destroys the
// projectile and creates the inferno in the same tick, so both show up in the same frame (in either
// order) with the same m_hOwnerEntity (the thrower's pawn). It is called once for each side; the
// side that comes first is kept as pending until the other one arrives in the same frame.
//
// A link is only made if exactly one counterpart from the same owner is pending in the current frame,
// otherwise (e.g. the projectile was extinguished by a smoke and never spawned an inferno) the inferno stays unlinked.
func (b *stateBinder) linkInfernoProjectile(link pendingInfernoLink) {
	gs := b.gameState
	kept := gs.pendingInfernoLinks[:0]
	match := -1
	nMatches := 0

	for _, pending := range gs.pendingInfernoLinks {
		if pending.frame != link.frame {
			// stale - its counterpart never showed up
			continue
		}

		isCounterpart := (pending.projectile == nil) != (link.projectile == nil)
		if isCounterpart && pending.ownerHandle == link.ownerHandle {
			match = len(kept)
			nMatches++
		}

		kept = append(kept, pending)
	}

	gs.pendingInfernoLinks = kept

	switch nMatches {
	case 0:
		gs.pendingInfernoLinks = append(gs.pendingInfernoLinks, link)
	case 1:
		counterpart := gs.pendingInfernoLinks[match]
		gs.pendingInfernoLinks = append(gs.pendingInfernoLinks[:match], gs.pendingInfernoLinks[match+1:]...)

		if link.projectile != nil {
			gs.infernoProjectiles[counterpart.infernoEntityID] = link.projectile
		} else {
			gs.infernoProjectiles[link.infernoEntityID] = counterpart.projectile
		}
	default:
		// ambiguous - don't guess
	}
}

//nolint:funlen
func (b *stateBinder) bindWeapon(entity *st.Entity) {
	entityID := entity.ID()
	itemIndexVal := entity.MustPropertyValue("m_iItemDefinitionIndex")

	if itemIndexVal.Any == nil {
		b.eventDispatcher.Dispatch(events.ParserWarn{
			Type:    events.WarnTypeMissingItemDefinitionIndex,
			Message: "missing m_iItemDefinitionIndex property in weapon entity",
		})

		return
	}

	itemIndex := itemIndexVal.Uint64()
	wepType, _ := cs.EquipmentTypeByItemIndex(itemIndex)

	if wepType == cs.EqUnknown {
		// Dispatch on the event dispatcher (the one On binds to) so consumers can
		// actually receive and filter this warning, rather than the msg dispatcher.
		b.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("unknown equipment with index %d", itemIndex),
			Type:    events.WarnTypeUnknownEquipmentIndex,
		})
	} else {
		model := entity.MustPropertyValue("CBodyComponent.m_hModel").Uint64()
		b.equipmentTypePerModel[model] = wepType
	}

	equipment, exists := b.gameState.weapons[entityID]
	if exists {
		state := csEquipment(equipment)
		state.Entity, state.Type = entity, int(wepType)
	} else {
		equipment = csNewEquipment(b.gameState.demoInfo, entity, wepType, b.nextUniqueID())
		b.gameState.weapons[entityID] = equipment
	}

	// Used to detect when a player has been refunded for a weapon
	// This happens when:
	// - The player is inside the buy zone
	// - The player's money has increased AND the weapon entity is destroyed at the same tick (unfortunately the money is updated first)
	var (
		oldOwnerMoney       int
		lastMoneyUpdateTick int
		lastMoneyIncreased  bool
	)

	stOnUpdate(entity.Property("m_hOwnerEntity"), func(val st.PropertyValue) {
		if val.Any == nil {
			return
		}

		owner := b.gameState.Participants().FindByPawnHandle(val.Handle())
		if owner == nil {
			return
		}

		oldOwnerMoney = owner.Money()

		stOnUpdate(owner.Entity().Property("m_pInGameMoneyServices.m_iAccount"), func(val st.PropertyValue) {
			lastMoneyUpdateTick = b.gameState.ingameTick
			currentMoney := owner.Money()
			lastMoneyIncreased = currentMoney > oldOwnerMoney
			oldOwnerMoney = currentMoney
		})
	})

	stOnDestroy(entity, func() {
		owner := b.gameState.Participants().FindByPawnHandle(entity.MustPropertyValue("m_hOwnerEntity").Handle())
		// replaced weapons (e.g. round restart / backup restore) weren't refunded, even though the money may have changed
		if owner != nil && !isEntityReplaced(entity) && owner.IsInBuyZone() &&
			b.gameState.IngameTick() == lastMoneyUpdateTick && lastMoneyIncreased {
			b.eventDispatcher.Dispatch(events.ItemRefund{
				Player: owner,
				Weapon: equipment,
			})
		}

		lastMoneyIncreased = false

		// the entry may already belong to the weapon entity replacing this one (see bindPlayerWeapons)
		if b.gameState.weapons[entityID] == equipment {
			delete(b.gameState.weapons, entityID)
		}
	})

	// Detect weapon firing, we don't use m_iClip1 because it would not work with weapons such as the knife (no ammo).
	// WeaponFire events for grenades are dispatched when the grenade's projectile is created.
	if equipment.Class() != cs.EqClassGrenade && !b.disableMimicSource1GameEvents {
		stOnUpdate(entity.Property("m_fLastShotTime"), func(val st.PropertyValue) {
			if val.Any == nil {
				return
			}

			ownerHandleVal := entity.MustPropertyValue("m_hOwnerEntity")

			var shooter *cs.Player

			if ownerHandleVal.Any != nil {
				shooter = b.gameState.Participants().FindByPawnHandle(ownerHandleVal.Handle())
			}

			if shooter == nil {
				shooter = equipment.Owner()
			}

			if shooter != nil && val.Float() > 0 {
				b.eventDispatcher.Dispatch(events.WeaponFire{
					Shooter: shooter,
					Weapon:  equipment,
				})
			}
		})
	}

	if equipment.Class() == cs.EqClassGrenade {
		b.bindGrenadeThrowPriming(entity, equipment)
	}
}

// bindGrenadeThrowPriming records the grenade weapon as about to be thrown by its owner pawn when the pin is pulled
// (m_bPinPulled) and when the throw is released (m_fThrowTime), see GameState.primeGrenadeThrow - and as no
// longer the pawn's when it's destroyed or changes owner (GameState.endGrenadeThrow).
//
// The projectile entity is created 6-15 ticks after the release, and the weapon may leave the inventory or be
// destroyed in the projectile's packet before the projectile is created - so the projectile can't be attributed
// by looking at the inventory (see bindGrenadeProjectiles). Resets (pin released without throwing, throw time
// reset when the projectile is created) are ignored. The handlers also fire with the initial value, which may be
// stale on an entity first seen mid-throw (mid-demo start, PVS re-entry) - that record is harmless, see
// primeGrenadeThrow.
func (b *stateBinder) bindGrenadeThrowPriming(entity *st.Entity, equipment *cs.Equipment) {
	ownerPawnID := func() int {
		ownerVal, ok := entity.PropertyValue("m_hOwnerEntity")
		if !ok || ownerVal.Any == nil {
			return -1
		}

		return entityIDFromHandle(ownerVal.Handle())
	}

	// the pawn the weapon was primed for, -1 if none
	primedPawnID := -1

	// If the same equipment is bound again (a new entity for the same weapon), keep ending the pawn's record for it.
	// PVS re-entries keep the entity (see st.Entity.OnEnterPVS) and don't bind again.
	if pawnID := ownerPawnID(); pawnID >= 0 && b.gameState.isPrimedGrenadeThrow(pawnID, equipment) {
		primedPawnID = pawnID
	}

	prime := func() {
		if pawnID := ownerPawnID(); pawnID >= 0 {
			primedPawnID = pawnID
			b.gameState.primeGrenadeThrow(pawnID, equipment)
		}
	}

	// optional: not all demo versions need to have these
	if prop := entity.Property("m_bPinPulled"); prop != nil {
		stOnUpdate(prop, func(val st.PropertyValue) {
			if pulled, ok := val.Any.(bool); ok && pulled {
				prime()
			}
		})
	}

	if prop := entity.Property("m_fThrowTime"); prop != nil {
		stOnUpdate(prop, func(val st.PropertyValue) {
			if throwTime, ok := val.Any.(float32); ok && throwTime != 0 {
				prime()
			}
		})
	}

	stOnUpdate(entity.Property("m_hOwnerEntity"), func(st.PropertyValue) {
		if primedPawnID >= 0 && ownerPawnID() != primedPawnID {
			b.gameState.endGrenadeThrow(primedPawnID, equipment)
		}
	})

	stOnDestroy(entity, func() {
		if primedPawnID >= 0 {
			b.gameState.endGrenadeThrow(primedPawnID, equipment)
		}
	})
}

func (b *stateBinder) bindNewInferno(entity *st.Entity) {
	ownerEntVal := entity.MustPropertyValue("m_hOwnerEntity")

	if ownerEntVal.Any == nil {
		return
	}

	throwerHandle := ownerEntVal.Handle()

	thrower := b.gameState.Participants().FindByPawnHandle(throwerHandle)

	inf := csNewInferno(b.gameState.demoInfo, entity, thrower, b.nextUniqueID())
	b.gameState.infernos[entity.ID()] = inf

	b.linkInfernoProjectile(pendingInfernoLink{
		frame:           b.currentFrame(),
		ownerHandle:     throwerHandle,
		infernoEntityID: entity.ID(),
	})

	stOnCreateFinished(entity, func() {
		// at the end of the frame - the projectile may be destroyed later in the same frame (see linkInfernoProjectile)
		b.delay(func() {
			b.eventDispatcher.Dispatch(events.InfernoStart{
				Inferno:    inf,
				Projectile: b.gameState.infernoProjectiles[entity.ID()],
			})
		})
	})

	stOnDestroy(entity, func() {
		b.infernoExpired(inf)
	})
}

// Separate function because we also use it in round_officially_ended (issue #42)
func (b *stateBinder) infernoExpired(inf *cs.Inferno) {
	// If the inferno entity is destroyed AFTER round_officially_ended
	// we already executed this code when we received that event.
	if _, exists := b.gameState.infernos[inf.Entity().ID()]; !exists {
		return
	}

	proj := b.gameState.infernoProjectiles[inf.Entity().ID()]

	b.eventDispatcher.Dispatch(events.InfernoExpired{
		Inferno:    inf,
		Projectile: proj,
	})

	delete(b.gameState.infernos, inf.Entity().ID())
	delete(b.gameState.infernoFireStates, inf.Entity().ID())
	delete(b.gameState.infernoProjectiles, inf.Entity().ID())

	if proj != nil && proj.WeaponInstance() != nil {
		b.gameState.removeThrownGrenade(proj.WeaponInstance())
	} else {
		b.gameState.deleteThrownGrenade(inf.Thrower(), cs.EqIncendiary)
	}
}

func (b *stateBinder) bindHostages() {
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

func getDistanceBetweenVectors(vectorA r3.Vector, vectorB r3.Vector) float64 {
	return math.Sqrt((vectorA.X-vectorB.X)*(vectorA.X-vectorB.X) + (vectorA.Y-vectorB.Y)*(vectorA.Y-vectorB.Y) + (vectorA.Z-vectorB.Z)*(vectorA.Z-vectorB.Z))
}

// bombsiteByIndex resolves the site index of a bomb game-event to A or B. The first time an index is
// seen, it's matched to the site whose center its trigger contains, and remembered for that site.
// found is false if no trigger has that index (e.g. retake games report 0).
func (b *stateBinder) bombsiteByIndex(index int) (site events.Bombsite, found bool) {
	switch index {
	case b.bombsiteA.index:
		return events.BombsiteA, true
	case b.bombsiteB.index:
		return events.BombsiteB, true
	}

	t := b.triggers[index]
	if t == nil {
		return events.BombsiteUnknown, false
	}

	if t.contains(b.bombsiteA.center) {
		b.bombsiteA.index = index

		return events.BombsiteA, true
	}

	if t.contains(b.bombsiteB.center) {
		b.bombsiteB.index = index

		return events.BombsiteB, true
	}

	return events.BombsiteUnknown, true
}

func (b *stateBinder) getClosestBombsiteFromPosition(position r3.Vector) events.Bombsite {
	distanceFromBombsiteA := getDistanceBetweenVectors(position, b.bombsiteA.center)
	distanceFromBombsiteB := getDistanceBetweenVectors(position, b.bombsiteB.center)

	if distanceFromBombsiteA < distanceFromBombsiteB {
		return events.BombsiteA
	}

	return events.BombsiteB
}
