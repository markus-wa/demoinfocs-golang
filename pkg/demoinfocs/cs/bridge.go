package cs

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Constructors of and write access to the parser state of cs types for package demoinfocs, see csbridge.
func init() {
	csbridge.NewPlayer = func(demoInfo any) any {
		return newPlayer(orNil[demoInfoProvider](demoInfo))
	}
	csbridge.NewEquipment = func(demoInfo any, entity *st.Entity, typ int, id uint64) any {
		return newEquipment(orNil[demoInfoProvider](demoInfo), entity, EquipmentType(typ), UniqueID(id))
	}
	csbridge.NewGrenadeProjectile = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		return newGrenadeProjectile(orNil[demoInfoProvider](demoInfo), entity, orNil[*Player](thrower), UniqueID(id))
	}
	csbridge.NewInferno = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		return newInferno(orNil[demoInfoProvider](demoInfo), entity, orNil[*Player](thrower), UniqueID(id))
	}
	csbridge.NewHostage = func(demoInfo any, entity *st.Entity) any {
		return &Hostage{demoInfoProvider: orNil[demoInfoProvider](demoInfo), entity: entity}
	}
	csbridge.InitTeamStates = func(t, ct, members, demoInfo any) {
		tState, ctState := t.(*TeamState), ct.(*TeamState)
		membersCallback, provider := orNil[func(Team) []*Player](members), orNil[demoInfoProvider](demoInfo)
		*tState = newTeamState(TeamTerrorists, membersCallback, provider, ctState)
		*ctState = newTeamState(TeamCounterTerrorists, membersCallback, provider, tState)
	}
	csbridge.Player = func(p any) *csbridge.PlayerState {
		return &p.(*Player).state
	}
	csbridge.Equipment = func(e any) *csbridge.EquipmentState {
		return &e.(*Equipment).state
	}
	csbridge.GrenadeProjectile = func(g any) *csbridge.GrenadeProjectileState {
		return &g.(*GrenadeProjectile).state
	}
	csbridge.Bomb = func(b any) *csbridge.BombState {
		return &b.(*Bomb).state
	}
	csbridge.ActiveWeaponID = func(p any) int {
		return p.(*Player).activeWeaponID()
	}
	csbridge.ActingPawn = func(p any) *st.Entity {
		return p.(*Player).actingPawn()
	}
	csbridge.SetTeamStateEntity = func(ts any, entity *st.Entity) {
		ts.(*TeamState).entity = entity
	}
}

// orNil returns v as T, the zero value if v is nil. It panics if v is a non-nil value of another type,
// e.g. a mock provider that no longer implements demoInfoProvider.
func orNil[T any](v any) T {
	if v == nil {
		var zero T

		return zero
	}

	return v.(T)
}
