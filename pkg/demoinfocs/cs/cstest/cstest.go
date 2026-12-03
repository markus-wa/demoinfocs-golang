// Package cstest provides test doubles of cs types for unit-testing event handlers without parsing a demo,
// like net/http/httptest does for net/http.
//
// The doubles model only the state their function documents. Everything else reads as the zero value, the same as
// for a cs type's zero value (e.g. a TeamState's ClanName() is "" and Members() is empty, an Equipment's
// Entity() and Owner() are nil). For richer state (e.g. players with names, teams and weapons), parse a demo.
//
// Handlers that only pass values along can also use zero values, e.g. new(cs.Player) or &cs.Equipment{}.
package cstest

import (
	"sync/atomic"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
)

// Teams returns the Terrorist and CT TeamState, as each other's Opponent().
func Teams() (t, ct *cs.TeamState) {
	t, ct = new(cs.TeamState), new(cs.TeamState)
	csbridge.InitTeamStates(t, ct, nil, nil)

	return t, ct
}

var lastUniqueID atomic.Uint64

// Equipment returns equipment of the given type that only exists in game events (no Entity()),
// e.g. for events.Kill.Weapon.
//
// Each call returns a new UniqueID(), unique within the process.
func Equipment(typ cs.EquipmentType) *cs.Equipment {
	return csbridge.NewEquipment(nil, nil, int(typ), lastUniqueID.Add(1)).(*cs.Equipment)
}
