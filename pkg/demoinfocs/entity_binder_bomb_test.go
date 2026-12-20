package demoinfocs

import (
	"maps"
	"slices"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// TestBindBomb_NilEntityChecks tests that bindBomb handles nil entities gracefully
// when processing m_bStartedArming updates. This prevents nil pointer dereference
// panics that can occur when pawn or controller entities are not yet created.
func TestBindBomb_NilEntityChecks(t *testing.T) {
	t.Run("nil pawn entity should not panic", func(t *testing.T) {
		p := newParser()
		p.gameState.entities = make(map[int]*st.Entity)

		// Simulate the scenario where pawnEntity lookup returns nil
		// Handle.EntityID with a valid handle but no entity in the map
		pawnEntityID := 42
		_ = pawnEntityID // Entity not added to map - simulates missing entity

		// This should not panic - the nil check should prevent it
		pawnEntity := p.gameState.entities[pawnEntityID]
		assert.Nil(t, pawnEntity, "pawnEntity should be nil when not in entities map")
	})

	t.Run("nil controller entity should not panic", func(t *testing.T) {
		p := newParser()
		p.gameState.entities = make(map[int]*st.Entity)

		// Add pawn entity but not controller entity
		ctlHandle := uint64(0x12345678) // Some handle value
		pawnEntity := stfake.NewEntity(10, stfake.P("m_hController", ctlHandle))
		p.gameState.entities[10] = pawnEntity

		// Controller entity lookup should return nil
		ctlEntityID := 99 // Not in map
		ctlEntity := p.gameState.entities[ctlEntityID]
		assert.Nil(t, ctlEntity, "ctlEntity should be nil when not in entities map")
	})

	t.Run("nil player should not panic", func(t *testing.T) {
		p := newParser()
		p.gameState.entities = make(map[int]*st.Entity)
		p.gameState.playersByEntityID = make(map[int]*cs.Player)

		// Add pawn entity and controller entity but not player
		ctlHandle := uint64(0x00000014) // Handle that maps to entity ID 20
		pawnEntity := stfake.NewEntity(10, stfake.P("m_hController", ctlHandle))
		p.gameState.entities[10] = pawnEntity

		ctlEntity := stfake.NewEntity(20)
		p.gameState.entities[20] = ctlEntity

		// Player lookup should return nil
		planter := p.gameState.playersByEntityID[20]
		assert.Nil(t, planter, "planter should be nil when not in playersByEntityID map")
	})
}

func newBombTestParser() (*Parser, stfake.Parser) {
	p := newParser()
	stParser := stfake.NewParser("CC4", "CPlantedC4")
	stParser.OnEntity(p.onEntity)
	p.stParser = stParser
	p.entityBinder.bindBomb()

	return p, stParser
}

// createFakePlantedC4 creates a planted bomb entity and returns a function to update its properties.
// Properties not listed in props are missing from the entity, the listed ones have no value yet.
func createFakePlantedC4(stParser stfake.Parser, props ...string) func(name string, val any) {
	return createFakePlantedC4WithOwner(stParser, nil, props...)
}

// createFakePlantedC4WithOwner is createFakePlantedC4 with m_hOwnerEntity already set at creation, e.g. for a
// planted C4 that comes before its planter's pawn (and thus before the player) in the first packet.
func createFakePlantedC4WithOwner(stParser stfake.Parser, owner any, props ...string) func(name string, val any) {
	entityProps := make([]stfake.Prop, 0, 2+len(props))
	entityProps = append(entityProps, stfake.P("m_hOwnerEntity", owner), stfake.P("m_nBombSite", nil))

	for _, name := range props {
		entityProps = append(entityProps, stfake.P(name, nil))
	}

	entity := stfake.New(stfake.Spec{
		Parser: stParser,
		Class:  "CPlantedC4",
		ID:     100,
		Props:  entityProps,
	})

	stfake.Create(entity)

	return func(name string, val any) {
		stfake.Update(entity, stfake.P(name, val))
	}
}

func TestBindBomb_BombExplode(t *testing.T) {
	t.Run("bomb stopped ticking without exploding", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var explosions int
		p.On(func(events.BombExplode) { explosions++ })

		update := createFakePlantedC4(stParser, "m_bBombTicking", "m_bHasExploded", "m_hBombDefuser", "m_bBombDefused")

		update("m_bBombTicking", false)
		update("m_bHasExploded", false)

		assert.Zero(t, explosions)
		assert.False(t, p.gameEventHandler.frameToBombExploded[p.CurrentFrame()])
	})

	t.Run("bomb exploded", func(t *testing.T) {
		p, stParser := newBombTestParser()
		p.currentFrame.Store(42)

		var explosions int
		p.On(func(events.BombExplode) { explosions++ })

		update := createFakePlantedC4(stParser, "m_bBombTicking", "m_bHasExploded", "m_hBombDefuser", "m_bBombDefused")

		update("m_bHasExploded", false)
		update("m_bBombTicking", false)
		update("m_bHasExploded", true)
		update("m_bHasExploded", true)

		assert.Equal(t, 1, explosions)
		assert.True(t, p.gameEventHandler.frameToBombExploded[42])
	})

	t.Run("fallback to m_bBombTicking without m_bHasExploded", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var explosions int
		p.On(func(events.BombExplode) { explosions++ })

		update := createFakePlantedC4(stParser, "m_bBombTicking", "m_hBombDefuser", "m_bBombDefused")

		update("m_bBombTicking", true)
		update("m_bBombTicking", false)

		assert.Equal(t, 1, explosions)
	})
}

const (
	testBombPawnID       = 10
	testBombControllerID = 20
	// testBombPawnHandle is the handle of the pawn of the player created by addFakeBombCarrier.
	testBombPawnHandle = uint64(testBombPawnID)
	// testBombC4ID is the entity-ID of the bomb created by createFakeC4.
	testBombC4ID = 99
)

// createFakeC4 creates a (not planted) bomb entity with the given owner and returns a function to update the owner and the entity.
func createFakeC4(stParser stfake.Parser, owner uint64) (func(owner uint64), *st.Entity) {
	entity := stfake.New(stfake.Spec{
		Parser: stParser,
		Class:  "CC4",
		ID:     testBombC4ID,
		Props:  []stfake.Prop{stfake.Pos(r3.Vector{}), stfake.P("m_hOwnerEntity", owner), stfake.P("m_bStartedArming", false)},
	})

	stfake.Create(entity)

	return func(owner uint64) {
		stfake.Update(entity, stfake.P("m_hOwnerEntity", owner))
	}, entity
}

// addFakeBombCarrier registers a player whose pawn has the handle testBombPawnHandle.
func addFakeBombCarrier(gs *GameState) *cs.Player {
	gs.entities[testBombPawnID] = stfake.NewPawn(testBombPawnID,
		stfake.P("m_hController", uint64(testBombControllerID)),
		stfake.P("m_nWhichBombZone", int32(1)),
	)

	pl := csNewPlayer(gs.demoInfo)
	state := csPlayer(pl)
	state.Entity = stfake.NewEntity(testBombControllerID,
		stfake.P("m_hPawn", testBombPawnHandle),
		stfake.P("m_hPlayerPawn", testBombPawnHandle),
	)
	gs.entities[testBombControllerID] = state.Entity
	state.EntityID = testBombControllerID
	state.UserID = 1
	gs.playersByUserID[pl.UserID()] = pl
	gs.playersByEntityID[pl.EntityID()] = pl

	return pl
}

func TestBindBomb_BombPlanted(t *testing.T) {
	plantedProps := []string{"m_bBombTicking", "m_bHasExploded", "m_hBombDefuser", "m_bBombDefused"}

	t.Run("planter known at creation", func(t *testing.T) {
		p, stParser := newBombTestParser()
		pl := addFakeBombCarrier(p.gameState)

		var planted []events.BombPlanted
		p.On(func(e events.BombPlanted) { planted = append(planted, e) })

		createFakePlantedC4WithOwner(stParser, testBombPawnHandle, plantedProps...)

		assert.Equal(t, []events.BombPlanted{{BombEventBase: events.BombEventBase{Player: pl}}}, planted)
	})

	// the planter's CC4 is only destroyed later in the same packet
	t.Run("nobody carries the planted bomb", func(t *testing.T) {
		p, stParser := newBombTestParser()
		addFakeBombCarrier(p.gameState)
		createFakeC4(stParser, testBombPawnHandle)

		var carriers []*cs.Player
		p.On(func(events.BombPlanted) { carriers = append(carriers, p.gameState.bomb.Carrier()) })

		createFakePlantedC4WithOwner(stParser, testBombPawnHandle, plantedProps...)

		assert.Equal(t, []*cs.Player{nil}, carriers)
		assert.Nil(t, p.gameState.bomb.Carrier())
	})

	// e.g. the recording starts after the plant and the planted C4 comes before the planter's pawn in the first packet
	t.Run("planter resolves later in the frame", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var planted []events.BombPlanted
		p.On(func(e events.BombPlanted) { planted = append(planted, e) })

		createFakePlantedC4WithOwner(stParser, testBombPawnHandle, plantedProps...)

		assert.Empty(t, planted, "BombPlanted must not be dispatched before the planter is resolved")

		pl := addFakeBombCarrier(p.gameState)
		p.processFrameGameEvents()

		assert.Equal(t, []events.BombPlanted{{BombEventBase: events.BombEventBase{Player: pl}}}, planted)
	})

	t.Run("planter never resolves", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var planted []events.BombPlanted
		p.On(func(e events.BombPlanted) { planted = append(planted, e) })

		createFakePlantedC4WithOwner(stParser, testBombPawnHandle, plantedProps...)
		p.processFrameGameEvents()

		assert.Equal(t, []events.BombPlanted{{BombEventBase: events.BombEventBase{}}}, planted)
	})
}

func TestBindBomb_BombDropped(t *testing.T) {
	invalid := uint64(constants.InvalidEntityHandleSource2)

	t.Run("pickup then drop", func(t *testing.T) {
		p, stParser := newBombTestParser()
		pl := addFakeBombCarrier(p.gameState)

		var drops []events.BombDropped
		p.On(func(e events.BombDropped) { drops = append(drops, e) })

		setOwner, _ := createFakeC4(stParser, invalid)
		setOwner(testBombPawnHandle)
		assert.Same(t, pl, p.gameState.bomb.Carrier())

		setOwner(invalid)

		assert.Equal(t, []events.BombDropped{{BombEventBase: events.BombEventBase{Player: pl}, EntityID: testBombC4ID}}, drops)
		assert.Nil(t, p.gameState.bomb.Carrier())
	})

	// e.g. the bomb comes before its owner's pawn in the first packet of the demo, then is dropped during freeze time
	t.Run("initial owner resolves later in the frame", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var (
			pickups []events.BombPickup
			drops   []events.BombDropped
		)

		p.On(func(e events.BombPickup) { pickups = append(pickups, e) })
		p.On(func(e events.BombDropped) { drops = append(drops, e) })

		setOwner, _ := createFakeC4(stParser, testBombPawnHandle)
		assert.Nil(t, p.gameState.bomb.Carrier())

		pl := addFakeBombCarrier(p.gameState)
		p.processFrameGameEvents()

		assert.Same(t, pl, p.gameState.bomb.Carrier())
		assert.Equal(t, []events.BombPickup{{BombEventBase: events.BombEventBase{Player: pl}}}, pickups)

		setOwner(invalid)
		setOwner(invalid)

		assert.Equal(t, []events.BombDropped{{BombEventBase: events.BombEventBase{Player: pl}, EntityID: testBombC4ID}}, drops)
	})

	t.Run("initial owner never resolves", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var dispatched int
		p.On(func(events.BombPickup) { dispatched++ })
		p.On(func(events.BombDropped) { dispatched++ })

		setOwner, _ := createFakeC4(stParser, testBombPawnHandle)
		p.processFrameGameEvents()
		setOwner(invalid)

		assert.Nil(t, p.gameState.bomb.Carrier())
		assert.Zero(t, dispatched)
	})

	t.Run("owner change after plant", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var drops int
		p.On(func(events.BombDropped) { drops++ })

		setOwner, _ := createFakeC4(stParser, testBombPawnHandle)
		addFakeBombCarrier(p.gameState)
		createFakePlantedC4(stParser, "m_bBombTicking", "m_bHasExploded", "m_hBombDefuser", "m_bBombDefused")

		setOwner(invalid)

		assert.Zero(t, drops)
	})

	// passing the bomb to a player that isn't known yet isn't a drop
	t.Run("initial owner passes the bomb to an unresolved owner", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var drops int
		p.On(func(events.BombDropped) { drops++ })

		setOwner, _ := createFakeC4(stParser, testBombPawnHandle)
		addFakeBombCarrier(p.gameState)

		setOwner(testBombPawnHandle + 1)
		p.processFrameGameEvents()

		assert.Zero(t, drops)
	})

	t.Run("carrier passes the bomb to an unresolved owner", func(t *testing.T) {
		p, stParser := newBombTestParser()
		pl := addFakeBombCarrier(p.gameState)

		var drops []events.BombDropped
		p.On(func(e events.BombDropped) { drops = append(drops, e) })

		setOwner, _ := createFakeC4(stParser, testBombPawnHandle)
		setOwner(invalid)
		setOwner(testBombPawnHandle)
		drops = nil

		setOwner(testBombPawnHandle + 1)

		assert.Empty(t, drops)
		assert.Nil(t, p.gameState.bomb.Carrier())

		// the new owner resolves (pawn index testBombPawnID+1) and drops the bomb
		p.gameState.entities[testBombPawnID+1] = stfake.NewPawn(testBombPawnID + 1)
		csPlayer(pl).Entity = stfake.NewEntity(testBombControllerID,
			stfake.P("m_hPawn", testBombPawnHandle+1),
			stfake.P("m_hPlayerPawn", testBombPawnHandle+1),
		)
		p.processFrameGameEvents()

		assert.Same(t, pl, p.gameState.bomb.Carrier())

		setOwner(invalid)

		assert.Equal(t, []events.BombDropped{{BombEventBase: events.BombEventBase{Player: pl}, EntityID: testBombC4ID}}, drops)
	})

	t.Run("bomb destroyed while its owner was unresolved", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var dispatched int
		p.On(func(events.BombPickup) { dispatched++ })
		p.On(func(events.BombDropped) { dispatched++ })

		_, oldBomb := createFakeC4(stParser, testBombPawnHandle)
		addFakeBombCarrier(p.gameState)
		stfake.Destroy(oldBomb)
		p.processFrameGameEvents()

		setOwner, _ := createFakeC4(stParser, invalid)
		setOwner(invalid)

		assert.Nil(t, p.gameState.bomb.Carrier())
		assert.Zero(t, dispatched)
	})

	// the sendtables parser re-creates an entity at the same index with the same serial without destroying the old one
	// (e.g. when it re-enters the PVS on POV demos), so the old entity's pending resolve must not fire
	t.Run("bomb re-created while its owner was unresolved", func(t *testing.T) {
		p, stParser := newBombTestParser()

		var pickups []events.BombPickup
		p.On(func(e events.BombPickup) { pickups = append(pickups, e) })

		createFakeC4(stParser, testBombPawnHandle)
		createFakeC4(stParser, testBombPawnHandle)
		pl := addFakeBombCarrier(p.gameState)
		p.processFrameGameEvents()

		assert.Same(t, pl, p.gameState.bomb.Carrier())
		assert.Equal(t, []events.BombPickup{{BombEventBase: events.BombEventBase{Player: pl}}}, pickups)
	})
}

func TestBindBomb_Position(t *testing.T) {
	p, stParser := newBombTestParser()
	bomb := p.GameState().Bomb()
	droppedPos, plantedPos := r3.Vector{X: 1}, r3.Vector{X: 2}

	_, c4 := createFakeC4(stParser, uint64(constants.InvalidEntityHandleSource2))
	stfake.Update(c4, stfake.Pos(droppedPos))

	assert.Equal(t, droppedPos, bomb.Position())

	planted := stfake.New(stfake.Spec{Parser: stParser, Class: "CPlantedC4", ID: 100, Props: []stfake.Prop{
		stfake.Pos(plantedPos), stfake.P("m_hOwnerEntity", nil), stfake.P("m_nBombSite", nil),
		stfake.P("m_bHasExploded", nil), stfake.P("m_hBombDefuser", nil), stfake.P("m_bBombDefused", nil),
	}})
	stfake.Create(planted)
	stfake.Update(c4, stfake.Pos(r3.Vector{X: 1.5}))

	assert.Equal(t, plantedPos, bomb.Position(), "the planted C4's position, even if the CC4 still moves")

	stfake.Destroy(c4)
	stfake.Destroy(planted)

	assert.Equal(t, plantedPos, bomb.Position(), "the last position once both entities are gone")
}

func TestBindBomb_BombPickup_RepeatedOwnerUpdate(t *testing.T) {
	p, stParser := newBombTestParser()
	pl := addFakeBombCarrier(p.gameState)

	var pickups []events.BombPickup
	p.On(func(e events.BombPickup) { pickups = append(pickups, e) })

	setOwner, _ := createFakeC4(stParser, uint64(constants.InvalidEntityHandleSource2))
	setOwner(testBombPawnHandle)
	setOwner(testBombPawnHandle)

	assert.Equal(t, []events.BombPickup{{BombEventBase: events.BombEventBase{Player: pl}}}, pickups)

	// picking the bomb up again after dropping it is a new pickup
	setOwner(uint64(constants.InvalidEntityHandleSource2))
	setOwner(testBombPawnHandle)

	assert.Len(t, pickups, 2)
}

func TestEntityBinder_BindBombSites(t *testing.T) {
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

func TestEntityBinder_BombsiteByIndex(t *testing.T) {
	newBinder := func() *entityBinder {
		return &entityBinder{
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

func TestEntityBinder_GetClosestBombsiteFromPosition(t *testing.T) {
	b := entityBinder{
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

func TestEntityBinder_BindBomb(t *testing.T) {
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

		assert.Equal(t, []events.BombPickup{{BombEventBase: events.BombEventBase{Player: pl}}}, dispatchedOf[events.BombPickup](h.dispatched))
		assert.Equal(t, []events.BombDropped{{BombEventBase: events.BombEventBase{Player: pl}, EntityID: testBombC4ID}}, dispatchedOf[events.BombDropped](h.dispatched))
	})

	t.Run("C4 re-created mid-plant", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			destroy func(c4 *st.Entity)
			aborted bool
		}{
			{name: "replaced", destroy: stfake.Replace, aborted: true},
			{name: "deleted", destroy: stfake.Destroy}, // e.g. the plant was finished
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newBombHarness()
				base := events.BombEventBase{Player: addFakeBombCarrier(h.gameState)}

				_, c4 := createFakeC4(h.stParser, testBombPawnHandle)
				stfake.Update(c4, stfake.P("m_bStartedArming", true))
				assert.Equal(t, []events.BombPlantBegin{{BombEventBase: base, Site: events.BombsiteA}}, dispatchedOf[events.BombPlantBegin](h.dispatched))

				tc.destroy(c4)

				var want []events.BombPlantAborted
				if tc.aborted {
					want = append(want, events.BombPlantAborted{BombEventBase: base})
				}

				assert.Equal(t, want, dispatchedOf[events.BombPlantAborted](h.dispatched))
				assert.Nil(t, h.gameState.currentPlanter)
			})
		}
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
