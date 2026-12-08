package demoinfocs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// TestWeaponPurchases asserts that a player's purchases in a round (WeaponPurchases() at the round end minus at the
// round start) are non-empty exactly when the player spent money in that round, and pins the demo's totals.
func TestWeaponPurchases(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	var (
		start                                       = make(map[uint64]map[cs.EquipmentType]int)
		byType                                      = make(map[cs.EquipmentType]int)
		playerRounds, buyRounds, bought, twoFlashes int
		mismatches                                  []string
	)

	p.On(func(events.RoundStart) {
		clear(start)

		for _, pl := range p.GameState().Participants().Playing() {
			start[pl.SteamID64()] = pl.WeaponPurchases()
		}
	})

	p.On(func(events.RoundEnd) {
		for _, pl := range p.GameState().Participants().Playing() {
			before := start[pl.SteamID64()]
			if before == nil {
				continue
			}

			n := 0

			for eq, count := range pl.WeaponPurchases() {
				d := max(count-before[eq], 0)
				n += d
				byType[eq] += d

				if eq == cs.EqFlash && d == 2 {
					twoFlashes++
				}
			}

			playerRounds++
			bought += n

			if n > 0 {
				buyRounds++
			}

			if (n > 0) != (pl.MoneySpentThisRound() > 0) {
				mismatches = append(mismatches, pl.Name())
			}
		}
	})

	require.NoError(t, p.ParseToEnd(t.Context()))

	t.Logf("%d player-rounds, %d with purchases, %d items, %d with two flashbangs, by type %v",
		playerRounds, buyRounds, bought, twoFlashes, byType)
	require.NotZero(t, buyRounds)
	assert.Empty(t, mismatches, "players whose purchases disagree with MoneySpentThisRound")
	assert.NotContains(t, byType, cs.EqUnknown)
	assert.Equal(t, 199, playerRounds)
	assert.Equal(t, 183, buyRounds)
	assert.Equal(t, 621, bought)
	assert.Equal(t, 42, byType[cs.EqAK47])
	assert.Equal(t, 106, byType[cs.EqHelmet])
	assert.Equal(t, 26, byType[cs.EqDefuseKit])
	assert.Equal(t, 102, byType[cs.EqFlash])
	assert.Equal(t, 25, twoFlashes, "player-rounds with two flashbangs bought")
}
