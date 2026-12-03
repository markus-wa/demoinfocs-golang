package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Constructors of and write access to the parser state of common types for package demoinfocs, see commonbridge.
func init() {
	commonbridge.NewPlayer = func(demoInfo any) any {
		return newPlayer(provider(demoInfo))
	}
	commonbridge.NewEquipment = func(demoInfo any, entity *st.Entity, typ int, id uint64) any {
		return newEquipment(provider(demoInfo), entity, EquipmentType(typ), UniqueID(id))
	}
	commonbridge.NewGrenadeProjectile = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		pl, _ := thrower.(*Player)

		return newGrenadeProjectile(provider(demoInfo), entity, pl, UniqueID(id))
	}
	commonbridge.NewInferno = func(demoInfo any, entity *st.Entity, thrower any, id uint64) any {
		pl, _ := thrower.(*Player)

		return newInferno(provider(demoInfo), entity, pl, UniqueID(id))
	}
	commonbridge.NewHostage = func(demoInfo any, entity *st.Entity) any {
		return newHostage(provider(demoInfo), entity)
	}
	commonbridge.InitTeamStates = func(t, ct, members, demoInfo any) {
		tState, ctState := t.(*TeamState), ct.(*TeamState)
		membersCallback, _ := members.(func(Team) []*Player)
		*tState = newTeamState(TeamTerrorists, membersCallback, provider(demoInfo), ctState)
		*ctState = newTeamState(TeamCounterTerrorists, membersCallback, provider(demoInfo), tState)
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

// provider returns demoInfo, nil if it's nil.
func provider(demoInfo any) demoInfoProvider {
	dip, _ := demoInfo.(demoInfoProvider)

	return dip
}
