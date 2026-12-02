package demoinfocs_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// During a bot take-over the human and the bot both have the weapons of the bot's pawn (#812):
// CS2 credits the human for the pawn's hits and kills, mimicked events.WeaponFire names the bot.
func TestBotTakeOver_Weapons(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	// shortcut: skipped until bot_takeover.dem (5eplay nuke, 14 take-overs) is in the s2.7z archive of cs-demos
	f, err := os.Open(demSetPathS2 + "/bot_takeover.dem")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("test demo missing")
	}

	require.NoError(t, err)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	// driverOf returns the human controlling the bot, nil if pl isn't a bot being controlled
	driverOf := func(pl *common.Player) *common.Player {
		for _, h := range p.GameState().Participants().All() {
			if h != pl && h.IsControllingBot() && h.ControlledBot() == pl {
				return h
			}
		}

		return nil
	}
	inTakeOver := func(pl *common.Player) bool {
		return pl != nil && (pl.IsControllingBot() || driverOf(pl) != nil)
	}

	checked := map[string]int{}

	// the event's weapon must be one of the named player's, compared by entity: thrown grenades are copies
	assertHasWeapon := func(kind string, pl *common.Player, wep *common.Equipment) {
		if !inTakeOver(pl) || wep == nil || wep.Entity() == nil {
			return
		}

		checked[kind]++

		assert.True(t, slices.ContainsFunc(pl.Weapons(), func(w *common.Equipment) bool { return w.Entity() == wep.Entity() }),
			"%s: %s's weapons %v lack %s", kind, pl, pl.Weapons(), wep)
	}

	p.On(func(e events.WeaponFire) { assertHasWeapon("fire", e.Shooter, e.Weapon) })
	p.On(func(e events.PlayerHurt) { assertHasWeapon("hurt", e.Attacker, e.Weapon) })
	p.On(func(e events.Kill) { assertHasWeapon("kill", e.Killer, e.Weapon) })

	p.On(func(events.FrameDone) {
		for _, h := range p.GameState().Participants().All() {
			if !h.IsControllingBot() {
				continue
			}

			bot := h.ControlledBot()
			if !assert.NotNil(t, bot, "%s controls an unknown bot", h) {
				continue
			}

			checked["frame"]++

			assert.Equal(t, bot.Weapons(), h.Weapons(), "%s and the bot %s it controls", h, bot)
			assert.Same(t, bot.ActiveWeapon(), h.ActiveWeapon(), "%s and the bot %s it controls", h, bot)
		}
	})

	assert.NoError(t, p.ParseToEnd(t.Context()))

	for _, kind := range []string{"frame", "fire", "hurt", "kill"} {
		assert.Positive(t, checked[kind], "no %s checked during a take-over", kind)
	}
}
