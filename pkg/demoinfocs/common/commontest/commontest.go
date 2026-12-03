// Package commontest provides test doubles of common types for unit-testing event handlers without parsing a demo,
// like net/http/httptest does for net/http.
//
// The doubles model only the state their function documents. Everything else reads as the zero value, the same as
// for a common type's zero value (e.g. a TeamState's ClanName() is "" and Members() is empty, an Equipment's
// Entity() and Owner() are nil). For richer state (e.g. players with names, teams and weapons), parse a demo.
//
// Handlers that only pass values along can also use zero values, e.g. new(common.Player) or &common.Equipment{}.
package commontest

import (
	"sync/atomic"

	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
)

// Teams returns the Terrorist and CT TeamState, as each other's Opponent().
func Teams() (t, ct *common.TeamState) {
	t, ct = new(common.TeamState), new(common.TeamState)
	commonbridge.InitTeamStates(t, ct, nil, nil)

	return t, ct
}

var lastUniqueID atomic.Uint64

// Equipment returns equipment of the given type that only exists in game events (no Entity()),
// e.g. for events.Kill.Weapon.
//
// Each call returns a new UniqueID(), unique within the process.
func Equipment(typ common.EquipmentType) *common.Equipment {
	return commonbridge.NewEquipment(nil, nil, int(typ), lastUniqueID.Add(1)).(*common.Equipment)
}
