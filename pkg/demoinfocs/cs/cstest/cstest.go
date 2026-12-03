// Package cstest provides test doubles of cs types for unit-testing event handlers without parsing a demo,
// like net/http/httptest does for net/http.
//
// The doubles model only the state their function documents. Everything else reads as the zero value, the same as
// for a cs type's zero value (e.g. a TeamState's ClanName() is "", an Equipment's Entity() and Owner() are nil,
// a Player's Weapons() are empty). For richer state (e.g. players with weapons or positions), parse a demo.
//
// Handlers that only pass values along can also use zero values, e.g. new(cs.Player) or &cs.Equipment{}.
package cstest

import (
	"sync"
	"sync/atomic"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
)

// Teams returns the Terrorist and CT TeamState, as each other's Opponent().
// Their Members() are the players made with Team(t) or Team(ct), in creation order.
func Teams() (t, ct *cs.TeamState) {
	t, ct = new(cs.TeamState), new(cs.TeamState)
	r := new(roster)
	csbridge.InitTeamStates(t, ct, r.members, nil)
	rosters.Store(t, r)
	rosters.Store(ct, r)

	return t, ct
}

// rosters maps each TeamState from Teams() to the roster of its pair.
// shortcut: entries are never removed, so TeamStates live as long as the test binary; remove them (e.g. with
// runtime.AddCleanup) if a long fuzz or benchmark run leaks.
var rosters sync.Map // *cs.TeamState -> *roster

// roster holds the players of a pair of TeamStates from Teams().
type roster struct {
	mu      sync.Mutex
	players []*cs.Player
}

func (r *roster) add(p *cs.Player) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.players = append(r.players, p)
}

func (r *roster) members(team cs.Team) []*cs.Player {
	r.mu.Lock()
	defer r.mu.Unlock()

	var res []*cs.Player

	for _, p := range r.players {
		if p.Team() == team {
			res = append(res, p)
		}
	}

	return res
}

var lastUniqueID atomic.Uint64

// Equipment returns equipment of the given type that only exists in game events (no Entity()),
// e.g. for events.Kill.Weapon.
//
// Each call returns a new UniqueID(), unique within the process.
func Equipment(typ cs.EquipmentType) *cs.Equipment {
	return csbridge.NewEquipment(nil, nil, int(typ), lastUniqueID.Add(1)).(*cs.Equipment)
}
