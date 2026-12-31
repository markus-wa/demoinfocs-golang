package demoinfocs

import (
	"fmt"

	"github.com/markus-wa/go-unassert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func (b *entityBinder) bindWeapons() {
	for _, sc := range b.serverClasses().All() {
		hasIndexProp := false
		hasClipProp := false
		hasThrower := false

		for _, prop := range sc.PropertyNames() {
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

// bindGrenadeProjectiles keeps track of the location of live grenades (gameState.grenadeProjectiles), actively thrown by players.
// It does NOT track the location of grenades lying on the ground, i.e. that were dropped by dead players.
//
//nolint:funlen,gocognit
func (b *entityBinder) bindGrenadeProjectiles(entity *st.Entity) {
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
func (b *entityBinder) thrownGrenadeWeapon(thrower *cs.Player, pawnID int, wepType cs.EquipmentType) *cs.Equipment {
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
			if id := val.Handle().EntityID(); id >= 0 {
				return id
			}
		}
	}

	return -1
}

// Separate function because we also use it in round_officially_ended (issue #42)
func (b *entityBinder) nadeProjectileDestroyed(proj *cs.GrenadeProjectile) {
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
func (b *entityBinder) linkInfernoProjectile(link pendingInfernoLink) {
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
func (b *entityBinder) bindWeapon(entity *st.Entity) {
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
func (b *entityBinder) bindGrenadeThrowPriming(entity *st.Entity, equipment *cs.Equipment) {
	ownerPawnID := func() int {
		ownerVal, ok := entity.PropertyValue("m_hOwnerEntity")
		if !ok || ownerVal.Any == nil {
			return -1
		}

		return ownerVal.Handle().EntityID()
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

func (b *entityBinder) bindNewInferno(entity *st.Entity) {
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
func (b *entityBinder) infernoExpired(inf *cs.Inferno) {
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

// clearGrenadeProjectiles drops the tracked grenade projectiles and infernos at a round boundary.
func (b *entityBinder) clearGrenadeProjectiles() {
	// Issue #42
	// Sometimes grenades & infernos aren't deleted / destroyed via entity-updates at the end of the round,
	// so we need to do it here for those that weren't.
	//
	// We're not deleting them from entities though as that's supposed to be as close to the actual demo data as possible.
	// We're also not destroying the entities (firing their OnDestroy handlers) because it would - in some cases - happen twice for the same entity
	// and it's supposed to be called when the demo actually says so (same case as with gameState.entities).
	//
	// Both are processed in ascending entity-ID order rather than Go's randomised map order, so the
	// dispatched events (and inferno <-> projectile linking) are deterministic across runs.
	// The handlers delete from the maps, which is why the sorted snapshots are iterated rather than the maps.
	//
	// If several leftover molotovs / incendiaries of the same owner are destroyed here while one inferno
	// of that owner is waiting for its projectile in the current frame, the one with the lowest entity-ID
	// is linked to it (see linkInfernoProjectile).
	projectiles := valuesSortedByKey(b.gameState.grenadeProjectiles)
	for _, proj := range projectiles {
		b.nadeProjectileDestroyed(proj)
	}

	infernos := valuesSortedByKey(b.gameState.infernos)
	for _, inf := range infernos {
		b.infernoExpired(inf)
	}

	// Thrown grenades could not be deleted at the end of the round (if they are thrown at the very end, they never get destroyed)
	b.gameState.thrownGrenades = make(map[*cs.Player]map[cs.EquipmentType][]*cs.Equipment)
	b.gameState.flyingFlashbangs = make([]*flyingFlashbang, 0)
	b.gameState.flashedEntitiesThisFrame = nil
}
