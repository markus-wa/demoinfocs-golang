package demoinfocs

import (
	"math"

	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

//nolint:gocognit,gocyclo,funlen
func (b *entityBinder) bindBomb() {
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
					BombEventBase: events.BombEventBase{Player: carrier},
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
					BombEventBase: events.BombEventBase{Player: pickedUpBy},
					EntityID:      bombEntity.ID(),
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
						BombEventBase: events.BombEventBase{Player: b.gameState.currentPlanter},
						Site:          site,
					})
				}
			} else if b.gameState.currentPlanter != nil {
				b.eventDispatcher.Dispatch(events.BombPlantAborted{BombEventBase: events.BombEventBase{Player: b.gameState.currentPlanter}})
			}
		})

		stOnDestroy(bombEntity, func() {
			// the bomb was re-created (e.g. round restart) while it was being planted
			if isEntityReplaced(bombEntity) && b.gameState.currentPlanter != nil &&
				bombEntity.MustPropertyValue("m_bStartedArming").Bool() {
				b.eventDispatcher.Dispatch(events.BombPlantAborted{BombEventBase: events.BombEventBase{Player: b.gameState.currentPlanter}})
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
				BombEventBase: events.BombEventBase{Player: planter},
				Site:          site,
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

			b.bombExploded()
			b.eventDispatcher.Dispatch(events.BombExplode{
				BombEventBase: events.BombEventBase{Player: planter},
				Site:          site,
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
						BombEventBase: events.BombEventBase{Player: defuser},
						HasKit:        hasKit,
						Site:          site,
					})
				}

				return
			}

			isDefusedVal := bombEntity.MustPropertyValue("m_bBombDefused")

			if isDefusedVal.Any != nil {
				isDefused := isDefusedVal.Bool()
				if !isDefused && b.gameState.currentDefuser != nil {
					b.eventDispatcher.Dispatch(events.BombDefuseAborted{
						BombEventBase: events.BombEventBase{Player: b.gameState.currentDefuser},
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
					BombEventBase: events.BombEventBase{Player: defuser},
					Site:          site,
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
func (b *entityBinder) removeBombEntity(entity *st.Entity) {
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

func (b *entityBinder) bindBombSites() {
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

func getDistanceBetweenVectors(vectorA r3.Vector, vectorB r3.Vector) float64 {
	return math.Sqrt((vectorA.X-vectorB.X)*(vectorA.X-vectorB.X) + (vectorA.Y-vectorB.Y)*(vectorA.Y-vectorB.Y) + (vectorA.Z-vectorB.Z)*(vectorA.Z-vectorB.Z))
}

// bombsiteByIndex resolves the site index of a bomb game-event to A or B. The first time an index is
// seen, it's matched to the site whose center its trigger contains, and remembered for that site.
// found is false if no trigger has that index (e.g. retake games report 0).
func (b *entityBinder) bombsiteByIndex(index int) (site events.Bombsite, found bool) {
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

func (b *entityBinder) getClosestBombsiteFromPosition(position r3.Vector) events.Bombsite {
	distanceFromBombsiteA := getDistanceBetweenVectors(position, b.bombsiteA.center)
	distanceFromBombsiteB := getDistanceBetweenVectors(position, b.bombsiteB.center)

	if distanceFromBombsiteA < distanceFromBombsiteB {
		return events.BombsiteA
	}

	return events.BombsiteB
}

type bombsite struct {
	index  int
	center r3.Vector
}

type boundingBoxInformation struct {
	min r3.Vector
	max r3.Vector
}

func (bbi boundingBoxInformation) contains(point r3.Vector) bool {
	return point.X >= bbi.min.X && point.X <= bbi.max.X &&
		point.Y >= bbi.min.Y && point.Y <= bbi.max.Y &&
		point.Z >= bbi.min.Z && point.Z <= bbi.max.Z
}
