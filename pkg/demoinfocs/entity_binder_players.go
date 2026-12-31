package demoinfocs

import (
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func (b *entityBinder) bindPlayers() {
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
func (b *entityBinder) getOrCreatePlayerFromControllerEntity(controllerEntity *st.Entity) *cs.Player {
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

	b.gameState.markInventoriesChanged()

	if replacedInPlace != nil {
		b.takeOverInPlace(player, controllerEntity)
	}

	return player
}

// rawPlayerForController returns the raw player info (userinfo string table) of a controller, if any.
func (b *entityBinder) rawPlayerForController(controllerEntity *st.Entity, isBot bool) *cs.PlayerInfo {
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

func (b *entityBinder) newPlayerFromController(steamID uint64, name string, provisional bool) *cs.Player {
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
func (b *entityBinder) takeOverInPlace(player *cs.Player, controllerEntity *st.Entity) {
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
func (b *entityBinder) unbindReplacedPlayer(player *cs.Player) {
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

func (b *entityBinder) markPlayerControllerDirty(controllerEntity *st.Entity) *dirtyPlayerController {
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
func (b *entityBinder) flushPlayerControllerUpdates() {
	if len(b.dirtyControllers) == 0 {
		return
	}

	for _, id := range slices.Sorted(maps.Keys(b.dirtyControllers)) {
		b.flushPlayerController(id)
	}
}

// flushPlayerController applies the pending identity & connection changes of one controller.
func (b *entityBinder) flushPlayerController(controllerEntityID int) {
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

func (b *entityBinder) applyControllerConnectionState(pl *cs.Player, controllerEntity *st.Entity) {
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
func (b *entityBinder) connectPlayerIfConnected(player *cs.Player, controllerEntity *st.Entity) {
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
func (b *entityBinder) setPlayerName(player *cs.Player, name string, isBot, provisional bool) {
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
func (b *entityBinder) matchRawPlayerToController(slot int, isBot bool, controllerEntity *st.Entity) *cs.PlayerInfo {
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

func (b *entityBinder) bindNewPlayerController(controllerEntity *st.Entity) {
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

	b.markInventoriesChangedOnUpdate(controllerEntity, "m_hPawn", "m_hPlayerPawn") // Player.actingPawn()
	b.trackMoneySpentTotal(controllerEntity)

	stOnDestroy(controllerEntity, func() {
		pl := currentPlayer()
		csPlayer(pl).ConnectDispatched = false

		if d := b.dirtyControllers[controllerEntity.ID()]; d != nil && d.entity == controllerEntity {
			delete(b.dirtyControllers, controllerEntity.ID())
		}

		delete(b.provisionalNames, pl)
		delete(b.gameState.playersByEntityID, controllerEntity.ID())
		delete(b.gameState.playerControllerEntities, controllerEntity.ID())
		delete(b.moneySpentTotals, controllerEntity.ID())

		// A controller without userinfo creates an "unknown" player that's never entered in
		// playersByUserID - its user-ID can belong to another, connected player.
		if b.gameState.playersByUserID[pl.UserID()] == pl {
			delete(b.gameState.playersByUserID, pl.UserID())
		}
	})
}

// moneySpentTotal is a player's cs.Player.MoneySpentTotal() and the tick it last fell on.
type moneySpentTotal struct {
	value    int
	fellTick int
}

func (b *entityBinder) trackMoneySpentTotal(controllerEntity *st.Entity) {
	prop := controllerEntity.Property("m_pInGameMoneyServices.m_iTotalCashSpent")
	if prop == nil {
		return
	}

	total := &moneySpentTotal{fellTick: math.MinInt}

	stOnUpdate(prop, func(val st.PropertyValue) {
		if val.Any == nil {
			return
		}

		b.moneySpentTotals[controllerEntity.ID()] = total

		if val.Int() < total.value {
			total.fellTick = b.gameState.ingameTick
		}

		total.value = val.Int()
	})
}

// isMoneyReset reports whether the player's money rose on this tick because the server set it, not because of a refund.
// A refund lowers the total the player spent. A round restore doesn't, and a match restart sets it to 0 for everyone.
func (b *entityBinder) isMoneyReset(pl *cs.Player) bool {
	tick := b.gameState.ingameTick

	total, tracked := b.moneySpentTotals[pl.EntityID()]
	if !tracked {
		return false
	}

	if total.fellTick != tick {
		return true
	}

	othersFell := false // if not, the player's only purchase was refunded, or nobody else had spent money before a restart

	for _, other := range b.moneySpentTotals {
		if other.value != 0 {
			return false
		}

		othersFell = othersFell || other != total && other.fellTick == tick
	}

	return othersFell
}

//nolint:funlen
func (b *entityBinder) bindNewPlayerPawn(pawnEntity *st.Entity) {
	var prevControllerHandle st.Handle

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

		controllerEntityID := controllerHandle.EntityID()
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

	// not in bindPlayerWeapons(): a player may also act through a pawn that has no controller (yet)
	b.markInventoriesChangedOnUpdate(pawnEntity, constants.PlayerWeaponSlotProps[:]...)
	b.markInventoriesChangedOnUpdate(pawnEntity, constants.PlayerWeaponsProp, constants.ActiveWeaponProp)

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
				ButtonsState: cs.ButtonBitMask(state),
			})
		})
	}
}

// bindPlayerWeapons keeps gs.weapons current for the pawn's weapon slots (m_hMyWeapons), which Player.Weapons() and
// the parser's weapon lookups (GameState.playerWeapons()) read, and sets the weapons' owner to currentPlayer().
func (b *entityBinder) bindPlayerWeapons(pawnEntity *st.Entity, currentPlayer func() *cs.Player) {
	getWep := func(wepSlotPropertyValue st.PropertyValue) *cs.Equipment {
		handle := wepSlotPropertyValue.Handle()

		entityID := handle.EntityID()
		if entityID < 0 || entityID == constants.InvalidEntityIndexSource2 {
			return nil
		}

		wep := b.gameState.weapons[entityID]

		// If the index is re-used for a new weapon (see sendtables.Entity.Replaced()), the map may still hold the
		// previous weapon when the pawn gets the new one before the new weapon entity is created in the same packet.
		// The other way around (new weapon created first) the pawn may still reference the previous serial in
		// slots that haven't been updated yet, so only a newer serial makes the entry stale.
		isStale := wep != nil && wep.Entity() != nil && isNewerSerial(handle.SerialNum(), wep.Entity().SerialNum())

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

			if wep := getWep(val); wep != nil {
				csEquipment(wep).Owner = currentPlayer()
			}

			// Track grenades for the fallback in bindGrenadeProjectiles (#580), also mid-frame.
			// Not deleted when a grenade disappears from the inventory - see updateLastKnownGrenadeWeapons.
			b.gameState.updateLastKnownGrenadeWeapons(currentPlayer())
		}

		property := pawnEntity.Property(slot)
		updateWeapon(property.Value())
		stOnUpdate(property, updateWeapon)
	}

	b.gameState.markInventoriesChanged()
}

// markInventoriesChangedOnUpdate calls markInventoriesChanged() on updates of the entity's properties props,
// those it doesn't have are ignored.
func (b *entityBinder) markInventoriesChangedOnUpdate(entity *st.Entity, props ...string) {
	for _, name := range props {
		if prop := entity.Property(name); prop != nil {
			stOnUpdate(prop, func(st.PropertyValue) { b.gameState.markInventoriesChanged() })
		}
	}
}
