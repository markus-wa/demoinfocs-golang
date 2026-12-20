package demoinfocs

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// See #90
func TestRoundEnd_LoserState_Score(t *testing.T) {
	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true

	csSetTeamStateEntity(&p.gameState.tState, stfake.NewEntity(1, stfake.P("m_scoreTotal", int32(1))))
	csSetTeamStateEntity(&p.gameState.ctState, stfake.NewEntity(2, stfake.P("m_scoreTotal", int32(2))))
	eventOccurred := 0

	p.On(func(e events.RoundEnd) {
		eventOccurred++
		assert.Equal(t, e, events.RoundEnd{
			Winner:      cs.TeamTerrorists,
			WinnerState: p.GameState().TeamTerrorists(),
			LoserState:  p.GameState().TeamCounterTerrorists(),
			Message:     "test",
			Reason:      events.RoundEndReasonTerroristsWin,
		})
	})

	p.gameEventDescs = map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT{
		1: {
			Name: proto.String("round_end"),
			Keys: []*msg.CMsgSource1LegacyGameEventListKeyT{
				{Name: proto.String("winner")},
				{Name: proto.String("message")},
				{Name: proto.String("reason")},
			},
		},
	}

	ge := new(msg.CMsgSource1LegacyGameEvent)
	ge.Eventid = proto.Int32(1)
	ge.EventName = proto.String("round_end")
	ge.Keys = []*msg.CMsgSource1LegacyGameEventKeyT{
		{ValByte: proto.Int32(2)},
		{ValString: proto.String("test")},
		{ValByte: proto.Int32(9)},
	}
	p.handleGameEvent(ge)

	assert.Equal(t, 1, eventOccurred)
}

func TestGetPlayerWeapon_NilPlayer(t *testing.T) {
	wep := newGameState(demoInfoProvider{}).getPlayerWeapon(nil, cs.EqAK47, "", cs.UniqueID(1))

	assert.NotNil(t, wep)
	assert.Equal(t, cs.EqAK47, wep.Type())
}

// playerWithWeapon returns a game state and a player whose pawn has wep in a weapon slot.
func playerWithWeapon(wep *cs.Equipment) (*GameState, *cs.Player) {
	const wepID = 300

	p := newParser()
	pawn := newTestPawn(p, testThrowerPawnID)
	pl := newTestPlayer(p, testThrowerControllerID, testThrowerPawnID, 1)

	stfake.Set(pawn, stfake.P(constants.PlayerWeaponSlotProps[0], uint64(wepID)))
	p.gameState.weapons[wepID] = wep

	return p.gameState, pl
}

func TestGetPlayerWeapon_Found(t *testing.T) {
	ak := cstest.Equipment(cs.EqAK47)
	gs, pl := playerWithWeapon(ak)

	wep := gs.getPlayerWeapon(pl, cs.EqAK47, "ak47", cs.UniqueID(1))

	assert.True(t, wep == ak)
	assert.Equal(t, "ak47", wep.OriginalString())
}

func TestGetPlayerWeapon_NotFound(t *testing.T) {
	ak := cstest.Equipment(cs.EqAK47)
	gs, pl := playerWithWeapon(ak)

	wep := gs.getPlayerWeapon(pl, cs.EqM4A1, "", cs.UniqueID(1))

	assert.Equal(t, cs.EqM4A1, wep.Type())
}

func TestGetPlayerWeapon_OriginalString(t *testing.T) {
	wep := newGameState(demoInfoProvider{}).getPlayerWeapon(nil, cs.EqKnife, "knife_karambit", cs.UniqueID(1))

	assert.Equal(t, cs.EqKnife, wep.Type())
	assert.Equal(t, "knife_karambit", wep.OriginalString())
}

func TestGetPlayerWeapon_OriginalString_NonKnife(t *testing.T) {
	wep := newGameState(demoInfoProvider{}).getPlayerWeapon(nil, cs.EqAK47, "ak47", cs.UniqueID(1))

	assert.Equal(t, "ak47", wep.OriginalString())
}

func TestAddThrownGrenade_NilPlayer(t *testing.T) {
	p := NewParser(rand.Reader)
	he := cstest.Equipment(cs.EqHE)

	assert.Empty(t, p.gameState.thrownGrenades)

	p.gameState.addThrownGrenade(nil, he)

	assert.Empty(t, p.gameState.thrownGrenades)
}

func TestAddThrownGrenade(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)

	assert.Empty(t, p.gameState.thrownGrenades)

	p.gameState.addThrownGrenade(pl, he)

	assert.NotEmpty(t, p.gameState.thrownGrenades)
	assert.NotEmpty(t, p.gameState.thrownGrenades[pl])
	assert.Equal(t, p.gameState.thrownGrenades[pl][cs.EqHE][0], he)
}

func TestGetThrownGrenade_NilPlayer(t *testing.T) {
	p := NewParser(rand.Reader)
	he := cstest.Equipment(cs.EqHE)

	wep := p.gameState.getThrownGrenade(nil, he.Type())

	assert.Nil(t, wep)
}

func TestGetThrownGrenade_NotFound(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}

	he := cstest.Equipment(cs.EqSmoke)

	wep := p.gameState.getThrownGrenade(pl, he.Type())

	assert.Nil(t, wep)
}

func TestGetThrownGrenade_Found(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)

	p.gameState.addThrownGrenade(pl, he)
	wep := p.gameState.getThrownGrenade(pl, he.Type())

	assert.Equal(t, wep.Type(), he.Type())
	assert.Equal(t, wep, he)
}

// TestGetThrownGrenade_CircularControlledBot verifies that getThrownGrenade doesn't
// infinitely recurse when ControlledBot() creates a circular reference between two players (see #620).
func TestGetThrownGrenade_CircularControlledBot(t *testing.T) {
	p := NewParser(rand.Reader)
	provider := demoInfoProvider{parser: p}

	playerA := csNewPlayer(provider)
	csPlayer(playerA).SteamID64 = 1
	playerB := csNewPlayer(provider)
	csPlayer(playerB).SteamID64 = 2

	// Add players to the game state indexed by entity ID so FindPlayerByControllerHandle can find them.
	p.gameState.playersByEntityID[1] = playerA
	p.gameState.playersByEntityID[2] = playerB

	// Create circular bot references: playerA.ControlledBot() returns playerB and vice versa.
	// ControlledBot() reads "m_hOriginalControllerOfCurrentPawn" from the entity and calls
	// FindPlayerByControllerHandle. Handle(2).EntityID() == 2, Handle(1).EntityID() == 1.
	csPlayer(playerA).Entity = stfake.NewEntity(1, stfake.P("m_hOriginalControllerOfCurrentPawn", uint64(2)))
	csPlayer(playerB).Entity = stfake.NewEntity(2, stfake.P("m_hOriginalControllerOfCurrentPawn", uint64(1)))

	smoke := cstest.Equipment(cs.EqSmoke)
	he := cstest.Equipment(cs.EqHE)

	// Should not panic or infinite loop - returns nil since no grenade was added
	wep := p.gameState.getThrownGrenade(playerA, smoke.Type())
	assert.Nil(t, wep)

	// Should find a grenade stored for playerB when searching via playerA
	p.gameState.addThrownGrenade(playerB, smoke)
	wep = p.gameState.getThrownGrenade(playerA, smoke.Type())
	assert.Equal(t, smoke, wep)

	// Should also find a grenade stored for playerA when searching via playerB (different grenade type)
	p.gameState.addThrownGrenade(playerA, he)
	wep = p.gameState.getThrownGrenade(playerB, he.Type())
	assert.Equal(t, he, wep)
}

func TestDeleteThrownGrenade_NilPlayer(t *testing.T) {
	p := NewParser(rand.Reader)
	he := cstest.Equipment(cs.EqHE)

	// Do nothing, we just keep sure it doesn't crash
	p.gameState.deleteThrownGrenade(nil, he.Type())
}

func TestDeleteThrownGrenade_NotFound(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)

	assert.Empty(t, p.gameState.thrownGrenades)

	p.gameState.addThrownGrenade(pl, he)

	assert.NotEmpty(t, p.gameState.thrownGrenades[pl])

	p.gameState.deleteThrownGrenade(pl, cs.EqSmoke)

	assert.NotEmpty(t, p.gameState.thrownGrenades[pl])
}

func TestDeleteThrownGrenade_Found(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)

	assert.Empty(t, p.gameState.thrownGrenades)

	p.gameState.addThrownGrenade(pl, he)

	assert.NotEmpty(t, p.gameState.thrownGrenades[pl])

	p.gameState.deleteThrownGrenade(pl, he.Type())

	assert.Empty(t, p.gameState.thrownGrenades[pl])
}

// Without a known grenade the most recently thrown one of the type is resolved and deleted - grenades that
// already detonated may still be in the list (e.g. an HE projectile lingers after the explosion).
func TestThrownGrenade_MostRecentFirst(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he1 := cstest.Equipment(cs.EqHE)
	he2 := cstest.Equipment(cs.EqHE)

	p.gameState.addThrownGrenade(pl, he1)
	p.gameState.addThrownGrenade(pl, he2)

	assert.Same(t, he2, p.gameState.getThrownGrenade(pl, cs.EqHE))

	p.gameState.deleteThrownGrenade(pl, cs.EqHE)

	assert.Same(t, he1, p.gameState.getThrownGrenade(pl, cs.EqHE))
}

// A known grenade is removed exactly, regardless of its position in the list.
func TestRemoveThrownGrenade(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	smoke1 := cstest.Equipment(cs.EqSmoke)
	smoke2 := cstest.Equipment(cs.EqSmoke)
	he := cstest.Equipment(cs.EqHE)

	p.gameState.addThrownGrenade(pl, smoke1)
	p.gameState.addThrownGrenade(pl, smoke2)
	p.gameState.addThrownGrenade(pl, he)

	p.gameState.removeThrownGrenade(smoke2)

	assert.Equal(t, []*cs.Equipment{smoke1}, p.gameState.thrownGrenades[pl][cs.EqSmoke])
	assert.Equal(t, []*cs.Equipment{he}, p.gameState.thrownGrenades[pl][cs.EqHE])

	// not thrown (anymore) - no-op
	p.gameState.removeThrownGrenade(smoke2)
	p.gameState.removeThrownGrenade(nil)

	p.gameState.removeThrownGrenade(smoke1)
	p.gameState.removeThrownGrenade(he)

	assert.Empty(t, p.gameState.thrownGrenades[pl])
}

// The grenade is removed even if it was stored for a different player than the one an event reports
// (e.g. the projectile's thrower changed or the event has no thrower).
func TestRemoveThrownGrenade_StoredForOtherPlayer(t *testing.T) {
	p := NewParser(rand.Reader)
	thrower := namedPlayer("thrower")
	other := namedPlayer("other")
	smokeOther := cstest.Equipment(cs.EqSmoke)
	smoke := cstest.Equipment(cs.EqSmoke)

	p.gameState.addThrownGrenade(other, smokeOther)
	p.gameState.addThrownGrenade(thrower, smoke)

	p.gameState.removeThrownGrenade(smoke)

	assert.Empty(t, p.gameState.thrownGrenades[thrower])
	assert.Equal(t, []*cs.Equipment{smokeOther}, p.gameState.thrownGrenades[other][cs.EqSmoke])
}

// An expired inferno removes the grenade of the projectile it's linked to, even without a known thrower.
func TestInfernoExpired_RemovesLinkedProjectilesGrenade(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	molotov1 := cstest.Equipment(cs.EqMolotov)
	molotov2 := cstest.Equipment(cs.EqMolotov)

	p.gameState.addThrownGrenade(pl, molotov1)
	p.gameState.addThrownGrenade(pl, molotov2)

	const infernoID = 77

	infEntity := stfake.NewEntity(infernoID)

	inf := csNewInferno(p.demoInfoProvider, infEntity, nil, 3)
	p.gameState.infernos[infernoID] = inf
	p.gameState.infernoProjectiles[infernoID] = newTestProjectile(4, nil, molotov2)

	var got []events.InfernoExpired
	p.On(func(e events.InfernoExpired) {
		got = append(got, e)
	})

	p.entityBinder.infernoExpired(inf)

	assert.Len(t, got, 1)
	assert.Same(t, molotov2, got[0].Projectile.WeaponInstance())
	assert.Equal(t, []*cs.Equipment{molotov1}, p.gameState.thrownGrenades[pl][cs.EqMolotov])
	assert.Empty(t, p.gameState.infernoProjectiles)
}

// Leftover projectiles and infernos are destroyed at round end in ascending entity-ID order,
// not in Go's randomised map order.
func TestClearGrenadeProjectiles_DeterministicOrder(t *testing.T) {
	ids := []int{30, 5, 117, 17, 64}

	for range 20 {
		p := NewParser(rand.Reader)
		pl := &cs.Player{}

		for i, id := range ids {
			he := cstest.Equipment(cs.EqHE)
			p.gameState.grenadeProjectiles[id] = newTestProjectile(id, pl, he)

			infID := id + 1000
			molotov := cstest.Equipment(cs.EqMolotov)
			p.gameState.infernos[infID] = csNewInferno(p.demoInfoProvider, stfake.NewEntity(infID), nil, cs.UniqueID(200+i))
			p.gameState.infernoProjectiles[infID] = newTestProjectile(2000+i, nil, molotov)
		}

		var (
			destroyed []int
			expired   []int
		)

		p.On(func(e events.GrenadeProjectileDestroy) {
			assert.Empty(t, expired, "projectiles must be destroyed before infernos expire")
			destroyed = append(destroyed, e.Projectile.Entity().ID())
		})
		p.On(func(e events.InfernoExpired) {
			expired = append(expired, e.Inferno.Entity().ID())
		})

		p.gameEventHandler.clearGrenadeProjectiles()

		assert.Equal(t, []int{5, 17, 30, 64, 117}, destroyed)
		assert.Equal(t, []int{1005, 1017, 1030, 1064, 1117}, expired)
		assert.Empty(t, p.gameState.grenadeProjectiles)
		assert.Empty(t, p.gameState.infernos)
	}
}

// Several leftover molotovs of the same owner and one inferno of that owner waiting for its projectile
// in the current frame: the molotov with the lowest entity-ID is linked to the inferno.
func TestClearGrenadeProjectiles_LinksLowestLeftoverMolotov(t *testing.T) {
	const (
		ownerHandle = uint64(42)
		infernoID   = 500
	)

	for range 20 {
		p := NewParser(rand.Reader)
		pl := &cs.Player{}

		for _, id := range []int{40, 12, 77} {
			molotov := cstest.Equipment(cs.EqMolotov)
			p.gameState.grenadeProjectiles[id] = newTestProjectile(id, pl, molotov, stfake.P("m_hOwnerEntity", ownerHandle))
		}

		p.gameState.infernos[infernoID] = csNewInferno(p.demoInfoProvider, stfake.NewEntity(infernoID), nil, 100)
		p.gameState.pendingInfernoLinks = []pendingInfernoLink{{
			frame:           p.CurrentFrame(),
			ownerHandle:     st.Handle(ownerHandle),
			infernoEntityID: infernoID,
		}}

		var expired []events.InfernoExpired
		p.On(func(e events.InfernoExpired) {
			expired = append(expired, e)
		})

		p.gameEventHandler.clearGrenadeProjectiles()

		if assert.Len(t, expired, 1) && assert.NotNil(t, expired[0].Projectile) {
			assert.Equal(t, 12, expired[0].Projectile.Entity().ID())
		}
	}
}

// Grenades thrown while controlling a bot are stored for the bot and deleted from there.
func TestDeleteThrownGrenade_ControlledBot(t *testing.T) {
	p := NewParser(rand.Reader)
	provider := demoInfoProvider{parser: p}

	human := csNewPlayer(provider)
	csPlayer(human).SteamID64 = 1
	bot := csNewPlayer(provider)
	csPlayer(bot).SteamID64 = 0

	p.gameState.playersByEntityID[2] = bot
	csPlayer(human).Entity = stfake.NewEntity(1, stfake.P("m_hOriginalControllerOfCurrentPawn", uint64(2)))
	csPlayer(bot).Entity = stfake.NewEntity(2, stfake.P("m_hOriginalControllerOfCurrentPawn", uint64(constants.InvalidEntityHandleSource2)))

	smoke := cstest.Equipment(cs.EqSmoke)
	p.gameState.addThrownGrenade(bot, smoke)

	assert.Same(t, smoke, p.gameState.getThrownGrenade(human, cs.EqSmoke))

	p.gameState.deleteThrownGrenade(human, cs.EqSmoke)

	assert.Empty(t, p.gameState.thrownGrenades[bot])
}

// Molotovs may be reported as incendiaries and vice versa (e.g. by InfernoExpired), deleting must handle that too.
func TestDeleteThrownGrenade_MolotovReportedAsIncendiary(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	molotov := cstest.Equipment(cs.EqMolotov)

	p.gameState.addThrownGrenade(pl, molotov)
	p.gameState.deleteThrownGrenade(pl, cs.EqIncendiary)

	assert.Empty(t, p.gameState.thrownGrenades[pl])
}

func TestGetEquipmentInstance_NotGrenade(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}

	wep := p.gameEventHandler.getEquipmentInstance(pl, cs.EqAK47, "")

	assert.Equal(t, cs.EqAK47, wep.Type())
}

func TestGetEquipmentInstance_Grenade_NotThrown(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}

	wep := p.gameEventHandler.getEquipmentInstance(pl, cs.EqSmoke, "")

	assert.Nil(t, wep)
}

func TestGetEquipmentInstance_Grenade_Thrown(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)

	p.gameState.addThrownGrenade(pl, he)
	wep := p.gameEventHandler.getEquipmentInstance(pl, he.Type(), "")

	assert.Equal(t, he, wep)
}

func TestAttackerWeaponType_UnknownStaysUnknownWithoutContext(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(24)

	wepType := p.gameEventHandler.attackerWeaponType(cs.EqUnknown, 123)

	assert.Equal(t, cs.EqUnknown, wepType)
}

func TestAttackerWeaponType_FallDamageWins(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(36)
	p.gameEventHandler.userIDToFallDamageFrame[123] = p.CurrentFrame()

	wepType := p.gameEventHandler.attackerWeaponType(cs.EqUnknown, 123)

	assert.Equal(t, cs.EqWorld, wepType)
}

func TestAttackerWeaponType_RoundEndReasonTargetBombedWins(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(48)
	p.gameEventHandler.frameToRoundEndReason[p.CurrentFrame()] = events.RoundEndReasonTargetBombed

	wepType := p.gameEventHandler.attackerWeaponType(cs.EqUnknown, 123)

	assert.Equal(t, cs.EqBomb, wepType)
}

func TestPlayerHurt_UnknownWeaponDefaultsToWorld(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(60)

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	p.gameEventHandler.playerHurt(playerHurtEventData(11, 65535, ""))

	assert.Len(t, got, 1)
	assert.NotNil(t, got[0].Weapon)
	assert.Equal(t, cs.EqWorld, got[0].Weapon.Type())
}

func TestPlayerHurt_UnknownWeaponUsesBombWhenBombExplodedThisFrame(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(72)
	p.gameEventHandler.frameToBombExploded[p.CurrentFrame()] = true

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	p.gameEventHandler.playerHurt(playerHurtEventData(12, 65535, ""))

	assert.Len(t, got, 1)
	assert.NotNil(t, got[0].Weapon)
	assert.Equal(t, cs.EqBomb, got[0].Weapon.Type())
}

func TestPlayerHurt_KnownWeaponDispatchesImmediately(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(84)

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	p.gameEventHandler.playerHurt(playerHurtEventData(13, 7, "ak47"))

	assert.Len(t, got, 1)
	assert.NotNil(t, got[0].Weapon)
	assert.Equal(t, cs.EqAK47, got[0].Weapon.Type())
}

// newPlayerWithPawnHealth registers a victim whose pawn reports the given (start-of-tick) health.
func newPlayerWithPawnHealth(p *Parser, health int) *cs.Player {
	const (
		pawnHandle = 7
		userID     = 42
	)

	controller := stfake.NewEntity(1,
		stfake.P("m_hPawn", uint64(pawnHandle)),
		stfake.P("m_hPlayerPawn", uint64(pawnHandle)),
	)

	p.gameState.setEntity(pawnHandle, stfake.NewPawn(pawnHandle, stfake.P("m_iHealth", int32(health))))

	victim := csNewPlayer(demoInfoProvider{parser: p})
	csPlayer(victim).Entity = controller
	csPlayer(victim).UserID = userID
	p.gameState.playersByUserID[userID] = victim

	return victim
}

func TestPlayerHurt_HealthDamageTakenIsHealthDrop(t *testing.T) {
	p := NewParser(rand.Reader)
	p.gameState.ingameTick = 5000

	victim := newPlayerWithPawnHealth(p, 100)

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	// On many server builds a hit can remove dmg_health+1 HP (fractional damage).
	data := playerHurtEventData(int32(victim.UserID()), 1, "ak47")
	data["health"].ValByte = proto.Int32(73)
	data["armor"].ValByte = proto.Int32(50)
	data["dmg_health"].ValShort = proto.Int32(26)

	p.gameEventHandler.playerHurt(data)

	assert.Len(t, got, 1)
	assert.Equal(t, 26, got[0].HealthDamage)
	assert.Equal(t, 27, got[0].HealthDamageTaken)
}

// The hit pawn may be missing from the event (e.g. POV demos) or not networked: dmg_health is kept then.
func TestPlayerHurt_HealthDamageTakenFallsBackToDmgHealthWithoutTheHitPawn(t *testing.T) {
	p := NewParser(rand.Reader)
	p.gameState.ingameTick = 5000

	victim := newPlayerWithPawnHealth(p, 0)

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	data := playerHurtEventData(int32(victim.UserID()), 1, "ak47")
	data["health"].ValByte = proto.Int32(73)
	data["armor"].ValByte = proto.Int32(50)
	data["dmg_health"].ValShort = proto.Int32(27)

	p.gameEventHandler.playerHurt(data)

	assert.Len(t, got, 1)
	assert.Equal(t, 27, got[0].HealthDamageTaken)
}

// A player who took control of a bot after dying is hit through the bot's pawn, while the victim's own
// (dead) pawn still reports 0 health. The event's userid_pawn is the hit pawn, so the HP removed is its
// pre-hit health minus the reported post-hit health - also for a lethal hit (no 0, no over-damage).
func TestPlayerHurt_HealthDamageTakenUsesTheHitPawn(t *testing.T) {
	p := NewParser(rand.Reader)
	p.gameState.ingameTick = 5000

	victim := newPlayerWithPawnHealth(p, 0) // the victim's own (dead) pawn

	// userid_pawn from a real demo: a game-event handle (15-bit index, serial from bit 15), sign-extended.
	// 0xc62100c8 is index 200 and serial 0x18c42, of which networked handles keep the lower 10 bits (66).
	const hitPawnHandle, hitPawnID = int32(-0x39deff38), 200

	p.gameState.setEntity(hitPawnID, stfake.New(stfake.Spec{Class: "CCSPlayerPawn", ID: hitPawnID, Serial: 66,
		Props: []stfake.Prop{stfake.P("m_iHealth", int32(30))}}))

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	data := playerHurtEventData(int32(victim.UserID()), 1, "ak47")
	data["userid_pawn"] = &msg.CMsgSource1LegacyGameEventKeyT{ValLong: proto.Int32(hitPawnHandle)}
	data["health"].ValByte = proto.Int32(0)        // the hit pawn died
	data["dmg_health"].ValShort = proto.Int32(100) // ...so dmg_health includes 70 over-damage
	data["armor"].ValByte = proto.Int32(50)

	p.gameEventHandler.playerHurt(data)

	assert.Len(t, got, 1)
	assert.Equal(t, 30, got[0].HealthDamageTaken, "the hit pawn's pre-hit HP: not dmg_health, not 0")
}

func TestPlayerHurt_SameTickHitsMeasuredFromPriorHitHealth(t *testing.T) {
	p := NewParser(rand.Reader)
	p.currentFrame.Store(100)
	p.gameState.ingameTick = 5000

	victim := newPlayerWithPawnHealth(p, 50)

	var got []events.PlayerHurt
	p.On(func(e events.PlayerHurt) {
		got = append(got, e)
	})

	// First hit: non-fatal, dmg_health 14 but victim drops from 50 to 35.
	data := playerHurtEventData(int32(victim.UserID()), 1, "ak47")
	data["health"].ValByte = proto.Int32(35)
	data["armor"].ValByte = proto.Int32(50)
	data["dmg_health"].ValShort = proto.Int32(14)

	p.gameEventHandler.playerHurt(data)

	// Second hit, same tick: fatal (health 0). Must be measured from the victim's HP right
	// before it (35), not the start-of-tick value (50) which would over-report.
	data2 := playerHurtEventData(int32(victim.UserID()), 1, "ak47")
	data2["health"].ValByte = proto.Int32(0)
	data2["armor"].ValByte = proto.Int32(50)
	data2["dmg_health"].ValShort = proto.Int32(100)

	p.gameEventHandler.playerHurt(data2)

	assert.Len(t, got, 2)
	assert.Equal(t, 15, got[0].HealthDamageTaken)
	assert.Equal(t, 35, got[1].HealthDamageTaken)
}

func playerHurtEventData(userID int32, attacker int32, weapon string) map[string]*msg.CMsgSource1LegacyGameEventKeyT {
	return map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid": {
			ValShort: proto.Int32(userID),
		},
		"attacker": {
			ValShort: proto.Int32(attacker),
		},
		"weapon": {
			ValString: proto.String(weapon),
		},
		"health": {
			ValByte: proto.Int32(92),
		},
		"armor": {
			ValByte: proto.Int32(0),
		},
		"dmg_health": {
			ValShort: proto.Int32(8),
		},
		"dmg_armor": {
			ValByte: proto.Int32(0),
		},
		"hitgroup": {
			ValByte: proto.Int32(int32(events.HitGroupGeneric)),
		},
	}
}

func TestGetCommunityId(t *testing.T) {
	xuid, err := guidToSteamID64("STEAM_0:1:26343269")
	assert.Nil(t, err)
	assert.Equal(t, uint64(76561198012952267), xuid)
}

func TestEntityKilled_DispatchesOtherDeathForNonPlayerEntity(t *testing.T) {
	p := NewParser(rand.Reader)

	killed := stfake.New(stfake.Spec{
		Class: "CDynamicProp",
		ID:    5,
		Props: []stfake.Prop{stfake.Pos(r3.Vector{X: 1, Y: 2, Z: 3})},
	})

	p.gameState.setEntity(5, killed)

	inflictor := stfake.New(stfake.Spec{Class: "CInferno", ID: 12})

	p.gameState.setEntity(12, inflictor)

	newTestPawn(p, 50)
	killer := newTestPlayer(p, 1, 50, 1)

	var got []events.OtherDeath
	p.On(func(e events.OtherDeath) {
		got = append(got, e)
	})

	p.gameEventHandler.entityKilled(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"entindex_killed":    {ValLong: proto.Int32(5)},
		"entindex_inflictor": {ValLong: proto.Int32(12)},
		"entindex_attacker":  {ValLong: proto.Int32(50)},
	})

	assert.Len(t, got, 1)
	assert.Same(t, killer, got[0].Killer)
	assert.Equal(t, "CDynamicProp", got[0].OtherType)
	assert.Equal(t, int32(5), got[0].OtherID)
	assert.Equal(t, r3.Vector{X: 1, Y: 2, Z: 3}, got[0].OtherPosition)
	assert.Equal(t, "CInferno", got[0].InflictorType)
}

func TestEntityKilled_SkipsPlayerPawns(t *testing.T) {
	p := NewParser(rand.Reader)

	for _, className := range []string{"CCSPlayerPawn", "CCSPlayerPawnBase"} {
		killed := stfake.New(stfake.Spec{Class: className, ID: 5})

		p.gameState.setEntity(5, killed)

		var got []events.OtherDeath
		p.On(func(e events.OtherDeath) {
			got = append(got, e)
		})

		p.gameEventHandler.entityKilled(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
			"entindex_killed":    {ValLong: proto.Int32(5)},
			"entindex_inflictor": {ValLong: proto.Int32(0)},
			"entindex_attacker":  {ValLong: proto.Int32(0)},
		})

		assert.Empty(t, got, "player-pawn deaths should be surfaced via player_death, not OtherDeath")
	}
}

func TestEntityKilled_UnknownEntityIsSkipped(t *testing.T) {
	p := NewParser(rand.Reader)

	var got []events.OtherDeath
	p.On(func(e events.OtherDeath) {
		got = append(got, e)
	})

	p.gameEventHandler.entityKilled(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"entindex_killed":    {ValLong: proto.Int32(999)},
		"entindex_inflictor": {ValLong: proto.Int32(0)},
		"entindex_attacker":  {ValLong: proto.Int32(0)},
	})

	assert.Empty(t, got)
}

func TestGetCommunityId_BOT(t *testing.T) {
	xuid, err := guidToSteamID64("BOT")
	assert.Zero(t, xuid)
	assert.Nil(t, err)
}

func TestGetCommunityId_Error(t *testing.T) {
	_, err := guidToSteamID64("STEAM_0:1:abc")
	assert.ErrorIs(t, err, strconv.ErrSyntax)
}

// [U:1:N] is account ID N, not N*2+1 (#826).
func TestGetCommunityId_Steam3(t *testing.T) {
	xuid, err := guidToSteamID64("[U:1:52686539]")
	assert.NoError(t, err)
	assert.Equal(t, uint64(76561198012952267), xuid)
}

func TestPlayerConnect_UnparseableNetworkIDWarns(t *testing.T) {
	p := NewParser(rand.Reader)

	var warns []events.ParserWarn
	p.On(func(e events.ParserWarn) {
		warns = append(warns, e)
	})

	p.gameEventHandler.playerConnect(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid":    {ValShort: proto.Int32(3)},
		"name":      {ValString: proto.String("A")},
		"networkid": {ValString: proto.String("STEAM_foo:1:5")},
		"xuid":      {ValUint64: proto.Uint64(0)},
	})

	assert.False(t, p.aborted())
	require.Len(t, warns, 1)
	assert.Equal(t, events.WarnTypeXUIDParsingFailure, warns[0].Type)
	assert.Error(t, warns[0].Err)
	assert.Equal(t, uint64(0), p.entityBinder.rawPlayers[3].XUID)
}

// ignoreUnassertPanic calls f. With -tags unassert_panic (coverage CI) the unassert.Error after a ParserWarn panics,
// that panic is ignored so the test can check the warning.
func ignoreUnassertPanic(t *testing.T, f func()) {
	t.Helper()

	defer func() {
		if r := recover(); r != nil {
			assert.Contains(t, fmt.Sprint(r), "UNASSERT")
		}
	}()

	f()
}

func TestHandleGameEvent_UnknownEventWarns(t *testing.T) {
	p := newParser()

	var warns []events.ParserWarn
	p.On(func(e events.ParserWarn) { warns = append(warns, e) })

	p.gameEventDescs = map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT{
		1: {Name: proto.String("not_a_known_event")},
	}

	ignoreUnassertPanic(t, func() {
		p.handleGameEvent(&msg.CMsgSource1LegacyGameEvent{Eventid: proto.Int32(1)})
	})

	require.Len(t, warns, 1)
	assert.Equal(t, events.WarnTypeUnknownGameEvent, warns[0].Type)
}

// A game-event that doesn't match its descriptor (corrupt or from another game version) is skipped with a warning.
func TestHandleGameEvent_BrokenEventWarns(t *testing.T) {
	for name, ge := range map[string]*msg.CMsgSource1LegacyGameEvent{
		"unknown ID":   {Eventid: proto.Int32(2)},
		"too few keys": {Eventid: proto.Int32(1), Keys: []*msg.CMsgSource1LegacyGameEventKeyT{{ValShort: proto.Int32(3)}}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newParser()

			var (
				warns   []events.ParserWarn
				generic int
			)

			p.On(func(e events.ParserWarn) { warns = append(warns, e) })
			p.On(func(events.GenericGameEvent) { generic++ })

			p.gameEventDescs = map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT{
				1: {Name: proto.String("player_death"), Keys: []*msg.CMsgSource1LegacyGameEventListKeyT{
					{Name: proto.String("userid")}, {Name: proto.String("attacker")},
				}},
			}

			p.handleGameEvent(ge)

			require.Len(t, warns, 1)
			assert.Equal(t, events.WarnTypeBrokenGameEvent, warns[0].Type)
			assert.Zero(t, generic, "the event is skipped")
			assert.False(t, p.aborted(), "no decode error")
		})
	}
}

// CS2's bomb_dropped game-event has the C4's entity-ID in entindex.
func TestBombDropped_EntityIDFromEntindex(t *testing.T) {
	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true

	var got []events.BombDropped
	p.On(func(e events.BombDropped) {
		got = append(got, e)
	})

	p.gameEventHandler.bombDropped(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid":   {ValShort: proto.Int32(3)},
		"entindex": {ValLong: proto.Int32(586)},
	})

	assert.Len(t, got, 1)
	assert.Equal(t, 586, got[0].EntityID)
}

// bomb_dropped falls back to userid_pawn if userid doesn't resolve.
func TestBombDropped_PlayerFromUserIDPawn(t *testing.T) {
	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true
	pl := addFakeBombCarrier(p.gameState)

	var got []events.BombDropped
	p.On(func(e events.BombDropped) {
		got = append(got, e)
	})

	p.gameEventHandler.bombDropped(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid_pawn": {ValLong: proto.Int32(int32(testBombPawnHandle))},
		"entindex":    {ValLong: proto.Int32(586)},
	})

	assert.Equal(t, []events.BombDropped{{BombEventBase: events.BombEventBase{Player: pl}, EntityID: 586}}, got)
}

// CS2's bomb_pickup has no userid, only userid_pawn.
func TestBombPickup_PlayerFromUserIDPawn(t *testing.T) {
	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true
	pl := addFakeBombCarrier(p.gameState)

	var got []events.BombPickup
	p.On(func(e events.BombPickup) {
		got = append(got, e)
	})

	p.gameEventHandler.bombPickup(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid_pawn": {ValLong: proto.Int32(int32(testBombPawnHandle))},
	})

	assert.Equal(t, []events.BombPickup{{BombEventBase: events.BombEventBase{Player: pl}}}, got)
}

// Data and events of player_sound are only created if something handles them, also if that's registered later on.
//
//nolint:paralleltest // AllocsPerRun
func TestHandleGameEvent_PlayerSoundHandlers(t *testing.T) {
	newSoundParser := func() (p *Parser, sound func()) {
		p = NewParser(rand.Reader)
		p.gameEventDescs = map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT{1: {
			Name: proto.String("player_sound"),
			Keys: []*msg.CMsgSource1LegacyGameEventListKeyT{{Name: proto.String("radius")}},
		}}
		ge := &msg.CMsgSource1LegacyGameEvent{
			Eventid: proto.Int32(1),
			Keys:    []*msg.CMsgSource1LegacyGameEventKeyT{{ValLong: proto.Int32(30)}},
		}

		return p, func() { p.handleGameEvent(ge) }
	}

	t.Run("no handler", func(t *testing.T) {
		p, sound := newSoundParser()
		newTestPlayer(p, 1, 2, 3)

		if !raceEnabled {
			sound()
			assert.Zero(t, testing.AllocsPerRun(100, sound))
		}
	})

	t.Run("registered by a handler of the same game event", func(t *testing.T) {
		p, sound := newSoundParser()
		newTestPlayer(p, 1, 2, 3)

		var got []events.GenericGameEvent

		p.On(func(e events.PlayerSound) {
			assert.Equal(t, 30, e.Radius)
			p.On(func(e events.GenericGameEvent) { got = append(got, e) })
		})
		sound()
		require.Len(t, got, 1)
		assert.Equal(t, int32(30), got[0].Data["radius"].GetValLong())
	})

	t.Run("registered before the delayed event", func(t *testing.T) {
		p, sound := newSoundParser()

		var got []events.PlayerSound

		sound() // delayed until the end of the frame, there are no players yet
		p.On(func(e events.PlayerSound) { got = append(got, e) })
		p.processFrameGameEvents()
		assert.Equal(t, []events.PlayerSound{{Radius: 30}}, got)
	})
}

// A game event with fewer values than its descriptor has keys is skipped with a warning, whether or not something handles it.
func TestHandleGameEvent_MissingValuesWithoutHandler(t *testing.T) {
	p := NewParser(rand.Reader)
	newTestPlayer(p, 1, 2, 3)

	var warns []events.ParserWarn

	p.On(func(e events.ParserWarn) { warns = append(warns, e) })

	p.gameEventDescs = map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT{1: {
		Name: proto.String("player_sound"),
		Keys: []*msg.CMsgSource1LegacyGameEventListKeyT{{Name: proto.String("radius")}},
	}}

	assert.NotPanics(t, func() { p.handleGameEvent(&msg.CMsgSource1LegacyGameEvent{Eventid: proto.Int32(1)}) })
	require.Len(t, warns, 1)
	assert.Equal(t, events.WarnTypeBrokenGameEvent, warns[0].Type)
}

// Inferno fire properties without a value hold the default (not burning), e.g. the flag of an
// extinguished fire after a re-entry into the PVS on POV demos. They don't panic and don't block InfernoFireOut.
func TestProcessInfernoFireOut_UndecodedFireProperties(t *testing.T) {
	p := NewParser(rand.Reader)

	const infernoID = 77

	infEntity := stfake.NewEntity(infernoID,
		stfake.P("m_fireCount", nil),
		stfake.P("m_bFireIsBurning", make([]any, 2)),
	)

	inf := csNewInferno(p.demoInfoProvider, infEntity, nil, 1)
	p.gameState.infernos[infernoID] = inf

	var got []events.InfernoFireOut
	p.On(func(e events.InfernoFireOut) {
		got = append(got, e)
	})

	assert.NotPanics(t, p.processInfernoFireOut, "undecoded m_fireCount")
	assert.False(t, p.gameState.infernoFireStates[infernoID].wasBurning)

	stfake.Set(infEntity, stfake.P("m_fireCount", int32(2)), stfake.P("m_bFireIsBurning.0001", true))
	assert.NotPanics(t, p.processInfernoFireOut, "undecoded m_bFireIsBurning.0000")
	assert.True(t, p.gameState.infernoFireStates[infernoID].wasBurning)
	assert.Empty(t, got)

	stfake.Set(infEntity, stfake.P("m_bFireIsBurning.0001", false))
	p.processInfernoFireOut()
	p.processInfernoFireOut()
	assert.Len(t, got, 1, "an undecoded flag counts as not burning")
	assert.Same(t, inf, got[0].Inferno)
}

func TestProcessInfernoFireOut_MissingFireCount(t *testing.T) {
	p := NewParser(rand.Reader)

	const infernoID = 77

	p.gameState.infernos[infernoID] = csNewInferno(p.demoInfoProvider, stfake.NewEntity(infernoID), nil, 1)

	assert.NotPanics(t, p.processInfernoFireOut)
	assert.False(t, p.gameState.infernoFireStates[infernoID].wasBurning)
}

// Infernos that flame out on the same frame are dispatched in entity-ID order.
// The check runs for every inferno on every frame, so it mustn't allocate while nothing changes.
//
//nolint:paralleltest // AllocsPerRun
func TestProcessInfernoFireOut_SeveralInfernos(t *testing.T) {
	const nInfernos, nBurntOut = 20, 2

	p := NewParser(rand.Reader)

	var got []int

	want := make([]int, 0, nInfernos)

	p.On(func(e events.InfernoFireOut) { got = append(got, e.Inferno.Entity().ID()) })

	for id := range nInfernos {
		entity := stfake.NewEntity(id,
			stfake.P("m_fireCount", int32(nBurntOut+1)),
			stfake.P("m_bFireIsBurning", []any{false, false, true, true}),
		)
		p.gameState.infernos[id] = csNewInferno(p.demoInfoProvider, entity, nil, 1)
		want = append(want, id)
	}

	p.processInfernoFireOut()

	if !raceEnabled {
		assert.Zero(t, testing.AllocsPerRun(100, p.processInfernoFireOut))
	}

	for _, inf := range p.gameState.infernos {
		stfake.Set(inf.Entity(), stfake.P("m_fireCount", int32(nBurntOut)))
	}

	assert.Empty(t, got)
	p.processInfernoFireOut()
	p.processInfernoFireOut()
	assert.Equal(t, want, got)
}

func TestBombEvents_Site(t *testing.T) {
	const siteIndex = 7

	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true
	p.entityBinder.bombsiteB.index = siteIndex

	var got []events.BombEvent
	p.On(func(e events.BombEvent) {
		got = append(got, e)
	})

	data := map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"site": {ValShort: proto.Int32(siteIndex)},
	}
	p.gameEventHandler.bombBeginPlant(data)
	p.gameEventHandler.bombPlanted(data)
	p.gameEventHandler.bombDefused(data)
	p.gameEventHandler.bombExploded(data)

	assert.Equal(t, []events.BombEvent{
		events.BombPlantBegin{Site: events.BombsiteB},
		events.BombPlanted{Site: events.BombsiteB},
		events.BombDefused{Site: events.BombsiteB},
		events.BombExplode{Site: events.BombsiteB},
	}, got)
}

func TestBombEvents_SiteAsLong(t *testing.T) {
	p := NewParser(rand.Reader)
	p.entityBinder.bombsiteA.index = 70_000

	base, site, err := p.gameEventHandler.bombEvent(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"site": {Type: proto.Int32(gameEventKeyTypeLong), ValLong: proto.Int32(70_000)},
	})

	assert.NoError(t, err)
	assert.Equal(t, events.BombEventBase{}, base)
	assert.Equal(t, events.BombsiteA, site)
}

func TestBombEvents_UnknownSiteIndex(t *testing.T) {
	data := map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"site": {ValShort: proto.Int32(7)},
	}

	for _, tc := range []struct {
		name       string
		ignore     bool
		wantErr    error
		wantEvents []events.BombEvent
	}{
		{"error", false, ErrBombsiteIndexNotFound, nil},
		{"ignored", true, nil, []events.BombEvent{events.BombExplode{Site: events.BombsiteUnknown}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(rand.Reader, WithIgnoreErrBombsiteIndexNotFound(tc.ignore))
			p.disableMimicSource1GameEvents = true

			var got []events.BombEvent
			p.On(func(e events.BombEvent) {
				got = append(got, e)
			})

			p.gameEventHandler.bombExploded(data)

			assert.ErrorIs(t, errorOf(&p.abort), tc.wantErr)
			assert.Equal(t, tc.wantEvents, got)
		})
	}
}

func TestBombBeginDefuse(t *testing.T) {
	const userID = 1

	for _, tc := range []struct {
		name     string
		c4       *st.Entity
		wantSite events.Bombsite
	}{
		{"closest bombsite", stfake.NewEntity(1, stfake.Pos(r3.Vector{X: 90})), events.BombsiteB},
		{"unknown bomb position", nil, events.BombsiteUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(rand.Reader)
			p.disableMimicSource1GameEvents = true
			p.entityBinder.bombsiteA.center = r3.Vector{X: 10}
			p.entityBinder.bombsiteB.center = r3.Vector{X: 100}
			csBomb(&p.gameState.bomb).PlantedC4 = tc.c4
			defuser := newTestPlayer(p, testThrowerControllerID, testThrowerPawnID, userID)

			var got []events.BombDefuseStart
			p.On(func(e events.BombDefuseStart) {
				got = append(got, e)
			})

			p.gameEventHandler.bombBeginDefuse(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
				"userid": {ValShort: proto.Int32(userID)},
				"haskit": {ValBool: proto.Bool(true)},
			})

			assert.Equal(t, []events.BombDefuseStart{{
				BombEventBase: events.BombEventBase{Player: defuser},
				Site:          tc.wantSite,
				HasKit:        true,
			}}, got)
			assert.Same(t, defuser, p.gameState.currentDefuser)
		})
	}
}

func TestHostageHurt(t *testing.T) {
	const (
		userID    = 1
		hostageID = 200
	)

	p := NewParser(rand.Reader)
	attacker := newTestPlayer(p, testThrowerControllerID, testThrowerPawnID, userID)
	hostage := csNewHostage(p.demoInfoProvider, stfake.NewEntity(hostageID))
	p.gameState.hostages[hostageID] = hostage

	var got []events.HostageHurt
	p.On(func(e events.HostageHurt) {
		got = append(got, e)
	})

	p.gameEventHandler.hostageHurt(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid":  {ValShort: proto.Int32(userID)},
		"hostage": {ValShort: proto.Int32(hostageID)},
	})

	assert.Equal(t, []events.HostageHurt{{Attacker: attacker, Hostage: hostage}}, got)
}

func TestWeaponFire(t *testing.T) {
	const userID = 1

	p := NewParser(rand.Reader)
	p.disableMimicSource1GameEvents = true
	shooter := newTestPlayer(p, testThrowerControllerID, testThrowerPawnID, userID)

	var got []events.WeaponFire
	p.On(func(e events.WeaponFire) {
		got = append(got, e)
	})

	p.gameEventHandler.weaponFire(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid": {ValShort: proto.Int32(userID)},
		"weapon": {ValString: proto.String("weapon_ak47")},
	})

	require.Len(t, got, 1)
	assert.Same(t, shooter, got[0].Shooter)
	assert.Equal(t, cs.EqAK47, got[0].Weapon.Type())
	assert.Equal(t, "weapon_ak47", got[0].Weapon.OriginalString())
}

func TestBulletDamage(t *testing.T) {
	p := NewParser(rand.Reader)

	var got []events.BulletDamage
	p.On(func(e events.BulletDamage) {
		got = append(got, e)
	})

	p.gameEventHandler.bulletDamage(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"damage_dir_x": {ValFloat: proto.Float32(0.1)},
		"damage_dir_y": {ValFloat: proto.Float32(-0.5)},
		"damage_dir_z": {ValFloat: proto.Float32(0.25)},
		"no_scope":     {ValBool: proto.Bool(true)},
	})
	p.gameEventHandler.bulletDamage(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"in_air": {ValBool: proto.Bool(true)},
	})

	assert.Equal(t, []events.BulletDamage{
		// the nearest float32 to 0.1 is 0.100000001490116119384765625
		{DamageDir: r3.Vector{X: 0.100000001490116119384765625, Y: -0.5, Z: 0.25}, NoScope: true},
		{AttackerInAir: true},
	}, got)
}

func TestGameEventHandler_PlayerSound_Duration(t *testing.T) {
	p := newParser()

	var got []events.PlayerSound

	p.On(func(e events.PlayerSound) { got = append(got, e) })

	p.gameEventHandler.playerSound(map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"userid":   {ValShort: proto.Int32(1)},
		"radius":   {ValLong: proto.Int32(1100)},
		"duration": {ValFloat: proto.Float32(0.3)},
	})

	// the float32 closest to 0.3 is 0.30000001192
	assert.Equal(t, []events.PlayerSound{{Radius: 1100, Duration: 300*time.Millisecond + 11*time.Nanosecond}}, got)
}
