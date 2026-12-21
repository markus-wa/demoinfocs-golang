package demoinfocs_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// TestGrenadeEvent_Projectile checks that grenade events carry the projectile they're about,
// which allows tracking individual grenades from throw to effect (see #601 & #361).
func TestGrenadeEvent_Projectile(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Run("POV", func(t *testing.T) {
		t.Parallel()

		testGrenadeEventProjectile(t, s2POVDemPath, true)
	})

	t.Run("GOTV", func(t *testing.T) {
		t.Parallel()

		testGrenadeEventProjectile(t, demSetPathS2+"/arsham_infernocs2_1stSept23.dem", false)
	})
}

func testGrenadeEventProjectile(t *testing.T, demPath string, isPOV bool) {
	t.Helper()

	f := openFile(t, demPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	counts := make(map[string]int)
	projectilesByUniqueID := make(map[cs.UniqueID]*cs.GrenadeProjectile)
	uniqueIDsPerEvent := make(map[string]map[cs.UniqueID]bool)

	p.On(func(e events.GrenadeEvent) {
		base := e.Base()
		name := fmt.Sprintf("%T", e)
		counts[name]++

		switch e.(type) {
		case events.FireGrenadeStart, events.FireGrenadeExpired:
			if _, isStart := e.(events.FireGrenadeStart); isStart && isPOV {
				// in POV demos inferno_startburn is sent before the inferno entity is created,
				// so the projectile isn't linked yet
				return
			}

			if !assert.NotNil(t, base.Projectile, name) {
				return
			}

			assert.Contains(t, []cs.EquipmentType{cs.EqMolotov, cs.EqIncendiary}, base.Projectile.WeaponInstance().Type())

		default:
			if !assert.NotNil(t, base.Projectile, name) {
				return
			}

			assert.Same(t, p.GameState().GrenadeProjectiles()[base.GrenadeEntityID], base.Projectile, "%s: Projectile should be the live projectile with GrenadeEntityID", name)
			assert.Equal(t, base.GrenadeType, base.Projectile.WeaponInstance().Type(), name)
		}

		assert.Same(t, base.Projectile.WeaponInstance(), base.Grenade, "%s: Grenade should be Projectile.WeaponInstance", name)
		assert.Same(t, base.Projectile.Thrower(), base.Thrower, name)

		// UniqueID must identify the projectile
		if other, ok := projectilesByUniqueID[base.Projectile.UniqueID()]; ok {
			assert.Same(t, other, base.Projectile, "%s: two projectiles share the same UniqueID", name)
		}

		projectilesByUniqueID[base.Projectile.UniqueID()] = base.Projectile

		// each grenade explodes / pops once
		switch e.(type) {
		case events.HeExplode, events.FlashExplode, events.SmokeStart, events.SmokeExpired:
			if uniqueIDsPerEvent[name] == nil {
				uniqueIDsPerEvent[name] = make(map[cs.UniqueID]bool)
			}

			assert.False(t, uniqueIDsPerEvent[name][base.Projectile.UniqueID()], "%s dispatched twice for the same projectile", name)
			uniqueIDsPerEvent[name][base.Projectile.UniqueID()] = true
		}
	})

	var infernoEvents, infernoEventsWithProjectile int

	checkInfernoProjectile := func(inf *cs.Inferno, proj *cs.GrenadeProjectile) {
		infernoEvents++

		if proj == nil {
			return
		}

		infernoEventsWithProjectile++

		assert.Contains(t, []cs.EquipmentType{cs.EqMolotov, cs.EqIncendiary}, proj.WeaponInstance().Type())
		assert.Same(t, inf.Thrower(), proj.Thrower())
	}

	p.On(func(e events.InfernoStart) { checkInfernoProjectile(e.Inferno, e.Projectile) })
	p.On(func(e events.InfernoExpired) { checkInfernoProjectile(e.Inferno, e.Projectile) })

	err := p.ParseToEnd(t.Context())
	assert.NoError(t, err)

	names := []string{"events.HeExplode", "events.FlashExplode", "events.SmokeStart", "events.SmokeExpired", "events.FireGrenadeExpired"}
	if !isPOV {
		names = append(names, "events.FireGrenadeStart")

		// POV demos re-create infernos re-entering the PVS, those can't be linked
		assert.Equal(t, infernoEvents, infernoEventsWithProjectile, "InfernoStart/Expired without Projectile")
	}

	for _, name := range names {
		assert.Positive(t, counts[name], "expected %s events in the demo", name)
	}

	t.Logf("inferno events: %d, with projectile: %d", infernoEvents, infernoEventsWithProjectile)
}

// TestFlashExplode_OncePerFlashbang checks that each flashbang explodes once, on demos with and without
// flashbang_detonate game-events (#914).
func TestFlashExplode_OncePerFlashbang(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	tests := []struct {
		name         string
		demPath      string
		disableMimic bool
		// whether the demo has flashbang_detonate game-events
		detonateEvents bool
	}{
		{name: "with flashbang_detonate", demPath: demSetPathS2 + "/arsham_infernocs2_1stSept23.dem", detonateEvents: true},
		{name: "without flashbang_detonate", demPath: s2DemPath},
		{name: "with flashbang_detonate, not mimicked", demPath: demSetPathS2 + "/arsham_infernocs2_1stSept23.dem", disableMimic: true, detonateEvents: true},
		{name: "without flashbang_detonate, not mimicked", demPath: s2DemPath, disableMimic: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := openFile(t, tc.demPath)
			defer mustClose(t, f)

			p := demoinfocs.NewParser(f, demoinfocs.WithDisableMimicSource1Events(tc.disableMimic))

			var detonateEvents, flashThrows int

			explodesPerProjectile := make(map[cs.UniqueID]int)

			p.On(func(e events.GenericGameEvent) {
				if e.Name == "flashbang_detonate" {
					detonateEvents++
				}
			})
			p.On(func(e events.GrenadeProjectileThrow) {
				if e.Projectile.WeaponInstance().Type() == cs.EqFlash {
					flashThrows++
				}
			})
			p.On(func(e events.FlashExplode) {
				if !assert.NotNil(t, e.Projectile, "FlashExplode.Projectile") {
					return
				}

				explodesPerProjectile[e.Projectile.UniqueID()]++
			})

			err := p.ParseToEnd(t.Context())
			require.NoError(t, err)

			require.Positive(t, flashThrows)

			if !tc.detonateEvents {
				require.Zero(t, detonateEvents, "the demo shouldn't have flashbang_detonate game-events")
			} else {
				require.Equal(t, flashThrows, detonateEvents, "the demo should have a flashbang_detonate game-event per flashbang")
			}

			for uid, n := range explodesPerProjectile {
				assert.Equal(t, 1, n, "FlashExplode dispatched %d times for projectile %d", n, uid)
			}

			switch {
			case !tc.disableMimic:
				// from the projectile entities
				assert.Len(t, explodesPerProjectile, flashThrows)
			case tc.detonateEvents:
				// from the game-events
				assert.Len(t, explodesPerProjectile, detonateEvents)
			default:
				// nothing to take them from
				assert.Empty(t, explodesPerProjectile)
			}
		})
	}
}
