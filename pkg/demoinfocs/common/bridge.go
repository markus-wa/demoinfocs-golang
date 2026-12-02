package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Write access to the parser state of common types for package demoinfocs, see commonbridge.
func init() {
	commonbridge.Player = func(p any) *commonbridge.PlayerState {
		return &p.(*Player).state
	}
	commonbridge.Equipment = func(e any) *commonbridge.EquipmentState {
		return &e.(*Equipment).state
	}
	commonbridge.GrenadeProjectile = func(g any) *commonbridge.GrenadeProjectileState {
		return &g.(*GrenadeProjectile).state
	}
	commonbridge.Bomb = func(b any) *commonbridge.BombState {
		return &b.(*Bomb).state
	}
	commonbridge.ActiveWeaponID = func(p any) int {
		return p.(*Player).activeWeaponID()
	}
	commonbridge.ActingPawn = func(p any) *st.Entity {
		return p.(*Player).actingPawn()
	}
	commonbridge.InitTeamStates = func(t, ct, members, demoInfo any) {
		tState, ctState := t.(*TeamState), ct.(*TeamState)
		membersCallback, provider := members.(func(Team) []*Player), demoInfo.(demoInfoProvider)
		*tState = newTeamState(TeamTerrorists, membersCallback, provider, ctState)
		*ctState = newTeamState(TeamCounterTerrorists, membersCallback, provider, tState)
	}
	commonbridge.SetTeamStateEntity = func(ts any, entity *st.Entity) {
		ts.(*TeamState).entity = entity
	}
}
