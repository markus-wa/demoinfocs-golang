package demoinfocs

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func grenadeEventData(entityID int32) map[string]*msg.CMsgSource1LegacyGameEventKeyT {
	return map[string]*msg.CMsgSource1LegacyGameEventKeyT{
		"entityid": {ValShort: proto.Int32(entityID)},
		"x":        {ValFloat: proto.Float32(1)},
		"y":        {ValFloat: proto.Float32(2)},
		"z":        {ValFloat: proto.Float32(3)},
	}
}

// newTestProjectile returns a projectile with an entity with the id and props, and wep (may be nil) as WeaponInstance().
func newTestProjectile(id int, thrower *cs.Player, wep *cs.Equipment, props ...stfake.Prop) *cs.GrenadeProjectile {
	proj := csNewGrenadeProjectile(demoInfoProvider{}, stfake.NewEntity(id, props...), thrower, cs.UniqueID(id))

	if wep != nil {
		csGrenadeProjectile(proj).WeaponInstance = wep
	}

	return proj
}

// Two smokes thrown by the same player are in the air - the event must use the weapon of the
// projectile it refers to, not the player's last thrown smoke.
func TestNadeEvent_ResolvesProjectileByEntityID(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := namedPlayer("thrower")

	smoke1 := cstest.Equipment(cs.EqSmoke)
	smoke2 := cstest.Equipment(cs.EqSmoke)
	proj1 := newTestProjectile(10, pl, smoke1)
	p.gameState.grenadeProjectiles[42] = proj1
	p.gameState.grenadeProjectiles[43] = newTestProjectile(11, pl, smoke2)

	var got []events.SmokeStart
	p.On(func(e events.SmokeStart) {
		got = append(got, e)
	})

	p.gameEventHandler.smokeGrenadeDetonate(grenadeEventData(42))

	assert.Len(t, got, 1)
	assert.Same(t, proj1, got[0].Projectile)
	assert.Same(t, smoke1, got[0].Grenade)
	assert.Same(t, pl, got[0].Thrower, "thrower should be taken from the projectile if missing in the event")
	assert.Equal(t, 42, got[0].GrenadeEntityID)
	assert.Equal(t, cs.EqSmoke, got[0].GrenadeType)
}

func TestNadeEvent_UnknownProjectile_FallsBackToThrownGrenade(t *testing.T) {
	p := NewParser(rand.Reader)

	var got []events.HeExplode
	p.On(func(e events.HeExplode) {
		got = append(got, e)
	})

	p.gameEventHandler.heGrenadeDetonate(grenadeEventData(42))

	assert.Len(t, got, 1)
	assert.Nil(t, got[0].Projectile)
	assert.Nil(t, got[0].Grenade)
	assert.Nil(t, got[0].Thrower)
}

func TestNadeEvent_ProjectileWithoutWeaponInstance_FallsBack(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	he := cstest.Equipment(cs.EqHE)
	p.gameState.grenadeProjectiles[41] = newTestProjectile(41, pl, he)

	proj := newTestProjectile(10, pl, nil)
	p.gameState.grenadeProjectiles[42] = proj

	var got []events.HeExplode
	p.On(func(e events.HeExplode) {
		got = append(got, e)
	})

	p.gameEventHandler.heGrenadeDetonate(grenadeEventData(42))

	assert.Len(t, got, 1)
	assert.Same(t, proj, got[0].Projectile)
	assert.Same(t, he, got[0].Grenade)
}

// FlashExplode comes from the projectile's destruction when Source 1 events are mimicked, so
// flashbang_detonate must only dispatch it when they aren't - otherwise each flashbang explodes twice (#914).
func TestFlashBangDetonate_DispatchesOnlyWithoutMimicking(t *testing.T) {
	for _, disableMimic := range []bool{false, true} {
		t.Run(fmt.Sprintf("disableMimic=%v", disableMimic), func(t *testing.T) {
			p := NewParser(rand.Reader)
			p.disableMimicSource1GameEvents = disableMimic

			pl := namedPlayer("thrower")
			flash := cstest.Equipment(cs.EqFlash)
			proj := newTestProjectile(10, pl, flash)
			p.gameState.grenadeProjectiles[42] = proj

			var got []events.FlashExplode
			p.On(func(e events.FlashExplode) {
				got = append(got, e)
			})

			p.gameEventHandler.flashBangDetonate(grenadeEventData(42))

			if !disableMimic {
				assert.Empty(t, got, "FlashExplode is dispatched when the projectile is destroyed")

				return
			}

			assert.Equal(t, []events.FlashExplode{{GrenadeEventBase: events.GrenadeEventBase{
				GrenadeType:     cs.EqFlash,
				Grenade:         flash,
				Projectile:      proj,
				Position:        r3.Vector{X: 1, Y: 2, Z: 3},
				Thrower:         pl,
				GrenadeEntityID: 42,
			}}}, got)
		})
	}
}

// player_blind doesn't say which flashbang blinded the player: it's the one of the last flashbang_detonate,
// not another one its thrower still has in the air.
func TestPlayerBlind_LastDetonatedFlashbang(t *testing.T) {
	p := NewParser(rand.Reader, WithDisableMimicSource1Events(true))
	pl := namedPlayer("thrower")
	detonated := newTestProjectile(10, pl, cstest.Equipment(cs.EqFlash))
	p.gameState.grenadeProjectiles[42] = detonated
	p.gameState.grenadeProjectiles[43] = newTestProjectile(11, pl, cstest.Equipment(cs.EqFlash))

	var got []events.PlayerFlashed
	p.On(func(e events.PlayerFlashed) {
		got = append(got, e)
	})

	p.gameEventHandler.flashBangDetonate(grenadeEventData(42))
	p.gameEventHandler.playerBlind(nil)

	assert.Equal(t, []events.PlayerFlashed{{Attacker: pl, Projectile: detonated}}, got)
}

func TestLinkInfernoProjectile(t *testing.T) {
	const (
		frame      = 100
		owner      = st.Handle(1234)
		otherOwner = st.Handle(5678)
		infernoID  = 77
	)

	projectileLink := func(proj *cs.GrenadeProjectile, frame int, owner st.Handle) pendingInfernoLink {
		return pendingInfernoLink{frame: frame, ownerHandle: owner, projectile: proj}
	}
	infernoLink := func(frame int, owner st.Handle) pendingInfernoLink {
		return pendingInfernoLink{frame: frame, ownerHandle: owner, infernoEntityID: infernoID}
	}

	tests := []struct {
		name   string
		links  func(proj, other *cs.GrenadeProjectile) []pendingInfernoLink
		linked bool
	}{
		{
			name: "projectile destroyed before inferno created",
			links: func(proj, _ *cs.GrenadeProjectile) []pendingInfernoLink {
				return []pendingInfernoLink{projectileLink(proj, frame, owner), infernoLink(frame, owner)}
			},
			linked: true,
		},
		{
			name: "inferno created before projectile destroyed",
			links: func(proj, _ *cs.GrenadeProjectile) []pendingInfernoLink {
				return []pendingInfernoLink{infernoLink(frame, owner), projectileLink(proj, frame, owner)}
			},
			linked: true,
		},
		{
			name: "other owner's projectile isn't linked",
			links: func(_, other *cs.GrenadeProjectile) []pendingInfernoLink {
				return []pendingInfernoLink{projectileLink(other, frame, otherOwner), infernoLink(frame, owner)}
			},
		},
		{
			name: "projectile destroyed in an earlier frame isn't linked",
			links: func(proj, _ *cs.GrenadeProjectile) []pendingInfernoLink {
				return []pendingInfernoLink{projectileLink(proj, frame-1, owner), infernoLink(frame, owner)}
			},
		},
		{
			name: "ambiguous - two projectiles of the same owner",
			links: func(proj, other *cs.GrenadeProjectile) []pendingInfernoLink {
				return []pendingInfernoLink{projectileLink(proj, frame, owner), projectileLink(other, frame, owner), infernoLink(frame, owner)}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(rand.Reader)
			proj := newTestProjectile(1, nil, cstest.Equipment(cs.EqMolotov))
			other := newTestProjectile(2, nil, cstest.Equipment(cs.EqMolotov))

			for _, link := range tc.links(proj, other) {
				p.currentFrame.Store(int64(link.frame))
				p.entityBinder.linkInfernoProjectile(link)
			}

			if tc.linked {
				assert.Same(t, proj, p.gameState.infernoProjectiles[infernoID])
			} else {
				assert.Nil(t, p.gameState.infernoProjectiles[infernoID])
			}
		})
	}
}

func TestFireGrenadeEvents_UseLinkedProjectile(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	molotov := cstest.Equipment(cs.EqMolotov)
	proj := newTestProjectile(1, pl, molotov)

	const infernoID = 77

	p.gameState.infernoProjectiles[infernoID] = proj
	// a projectile entity with the inferno's entity-ID must not be used for fire events
	p.gameState.grenadeProjectiles[infernoID] = newTestProjectile(2, pl, cstest.Equipment(cs.EqSmoke))

	var got []events.GrenadeEvent
	p.On(func(e events.GrenadeEvent) {
		got = append(got, e)
	})

	p.gameEventHandler.infernoStartBurn(grenadeEventData(infernoID))
	p.gameEventHandler.infernoExpire(grenadeEventData(infernoID))

	assert.Len(t, got, 2)
	assert.IsType(t, events.FireGrenadeStart{}, got[0])
	assert.IsType(t, events.FireGrenadeExpired{}, got[1])

	for _, e := range got {
		assert.Same(t, proj, e.Base().Projectile)
		assert.Same(t, molotov, e.Base().Grenade)
		assert.Same(t, pl, e.Base().Thrower)
		assert.Equal(t, cs.EqIncendiary, e.Base().GrenadeType)
	}

	p.gameEventHandler.infernoExpire(grenadeEventData(infernoID + 1))
	assert.Nil(t, got[2].Base().Projectile)
}

// The entity-ID of an event may have been re-used by a different grenade - don't attribute the event to it.
func TestNadeEvent_ProjectileOfDifferentType_Ignored(t *testing.T) {
	p := NewParser(rand.Reader)
	pl := &cs.Player{}
	p.gameState.grenadeProjectiles[42] = newTestProjectile(1, pl, cstest.Equipment(cs.EqSmoke))

	var got []events.HeExplode
	p.On(func(e events.HeExplode) {
		got = append(got, e)
	})

	p.gameEventHandler.heGrenadeDetonate(grenadeEventData(42))

	assert.Len(t, got, 1)
	assert.Nil(t, got[0].Projectile)
	assert.Nil(t, got[0].Grenade)
}

// Molotovs and incendiaries may be reported as each other, that's not a different grenade.
func TestIsSameGrenadeType(t *testing.T) {
	assert.True(t, isSameGrenadeType(cs.EqSmoke, cs.EqSmoke))
	assert.True(t, isSameGrenadeType(cs.EqMolotov, cs.EqIncendiary))
	assert.True(t, isSameGrenadeType(cs.EqIncendiary, cs.EqMolotov))
	assert.False(t, isSameGrenadeType(cs.EqSmoke, cs.EqHE))
	assert.False(t, isSameGrenadeType(cs.EqMolotov, cs.EqHE))
}
