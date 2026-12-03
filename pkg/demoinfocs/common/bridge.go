package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Constructors of and write access to the parser state of common types for package demoinfocs, see commonbridge.
func init() {
	commonbridge.NewPlayer = func(demoInfo any) any {
		return newPlayer(orNil[demoInfoProvider](demoInfo))
	}
	commonbridge.NewEquipment = func(demoInfo any, entity *st.Entity, typ int, id uint64) any {
		return newEquipment(orNil[demoInfoProvider](demoInfo), entity, EquipmentType(typ), UniqueID(id))
	}
	commonbridge.NewGrenadeProjectile = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		return newGrenadeProjectile(orNil[demoInfoProvider](demoInfo), entity, orNil[*Player](thrower), UniqueID(id))
	}
	commonbridge.NewInferno = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		return newInferno(orNil[demoInfoProvider](demoInfo), entity, orNil[*Player](thrower), UniqueID(id))
	}
	commonbridge.NewHostage = func(demoInfo any, entity *st.Entity) any {
		return &Hostage{demoInfoProvider: orNil[demoInfoProvider](demoInfo), entity: entity}
	}
	commonbridge.InitTeamStates = func(t, ct, members, demoInfo any) {
		tState, ctState := t.(*TeamState), ct.(*TeamState)
		membersCallback, provider := orNil[func(Team) []*Player](members), orNil[demoInfoProvider](demoInfo)
		*tState = newTeamState(TeamTerrorists, membersCallback, provider, ctState)
		*ctState = newTeamState(TeamCounterTerrorists, membersCallback, provider, tState)
	}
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
	commonbridge.SetTeamStateEntity = func(ts any, entity *st.Entity) {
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
