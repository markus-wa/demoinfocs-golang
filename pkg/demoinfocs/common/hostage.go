package common

import (
	"github.com/golang/geo/r3"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

//go:generate go run golang.org/x/tools/cmd/stringer@v0.53.0 -type=HostageState -trimprefix=HostageState

// HostageState is the type for the various HostageStateXYZ constants.
type HostageState byte

// HostageState constants give information about hostages state.
// e.g. being untied, picked up, rescued etc.
const (
	HostageStateIdle            HostageState = 0
	HostageStateBeingUntied     HostageState = 1
	HostageStateGettingPickedUp HostageState = 2
	HostageStateBeingCarried    HostageState = 3
	HostageStateFollowingPlayer HostageState = 4
	HostageStateGettingDropped  HostageState = 5
	HostageStateRescued         HostageState = 6
	HostageStateDead            HostageState = 7
)

// Hostage represents a hostage.
type Hostage struct {
	entity           *st.Entity
	demoInfoProvider demoInfoProvider
}

// Entity returns the hostage's game entity.
func (hostage *Hostage) Entity() *st.Entity {
	return hostage.entity
}

// Position returns the current position of the hostage.
func (hostage *Hostage) Position() r3.Vector {
	if hostage.entity == nil {
		return r3.Vector{}
	}

	return hostage.entity.Position()
}

// State returns the current hostage's state.
// e.g. being untied, picked up, rescued etc.
// See HostageState for all possible values.
func (hostage *Hostage) State() HostageState {
	return HostageState(getInt(hostage.demoInfoProvider, hostage.entity, "m_nHostageState"))
}

// Health returns the hostage's health points.
// ! On Valve MM matches hostages are invulnerable, it will always return 100 unless "mp_hostages_takedamage" is set to 1
func (hostage *Hostage) Health() int {
	return getInt(hostage.demoInfoProvider, hostage.entity, "m_iHealth")
}

// Leader returns the possible player leading the hostage.
// Returns nil if the hostage is not following a player.
func (hostage *Hostage) Leader() *Player {
	leaderHandle := getUint64(hostage.demoInfoProvider, hostage.entity, "m_leader")
	if leaderHandle != constants.InvalidEntityHandleSource2 {
		return hostage.demoInfoProvider.FindPlayerByPawnHandle(leaderHandle)
	}

	return hostage.demoInfoProvider.FindPlayerByPawnHandle(getUint64(hostage.demoInfoProvider, hostage.entity, "m_hHostageGrabber"))
}

// NewHostage creates a hostage.
//
// For tests and mocks; parser wiring is internal and not covered by API stability guarantees.
func NewHostage(demoInfoProvider demoInfoProvider, entity *st.Entity) *Hostage {
	return &Hostage{
		demoInfoProvider: demoInfoProvider,
		entity:           entity,
	}
}
