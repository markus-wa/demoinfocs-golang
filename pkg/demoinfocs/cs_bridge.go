package demoinfocs

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// The cs* helpers are the csbridge hooks of the same name with cs types,
// so the hooks' any and the type assertions on their results stay in this file.

func csNewPlayer(demoInfo demoInfoProvider) *cs.Player {
	return csbridge.NewPlayer(demoInfo).(*cs.Player)
}

func csNewEquipment(demoInfo demoInfoProvider, entity *st.Entity, typ cs.EquipmentType, id cs.UniqueID) *cs.Equipment {
	return csbridge.NewEquipment(demoInfo, entity, int(typ), uint64(id)).(*cs.Equipment)
}

func csNewGrenadeProjectile(demoInfo demoInfoProvider, entity *st.Entity, thrower *cs.Player, id cs.UniqueID) *cs.GrenadeProjectile {
	return csbridge.NewGrenadeProjectile(demoInfo, entity, thrower, uint64(id)).(*cs.GrenadeProjectile)
}

func csNewInferno(demoInfo demoInfoProvider, entity *st.Entity, thrower *cs.Player, id cs.UniqueID) *cs.Inferno {
	return csbridge.NewInferno(demoInfo, entity, thrower, uint64(id)).(*cs.Inferno)
}

func csNewHostage(demoInfo demoInfoProvider, entity *st.Entity) *cs.Hostage {
	return csbridge.NewHostage(demoInfo, entity).(*cs.Hostage)
}

func csInitTeamStates(t, ct *cs.TeamState, members func(cs.Team) []*cs.Player, demoInfo demoInfoProvider) {
	csbridge.InitTeamStates(t, ct, members, demoInfo)
}

func csPlayer(p *cs.Player) *csbridge.PlayerState {
	return csbridge.Player(p)
}

func csEquipment(e *cs.Equipment) *csbridge.EquipmentState {
	return csbridge.Equipment(e)
}

func csGrenadeProjectile(g *cs.GrenadeProjectile) *csbridge.GrenadeProjectileState {
	return csbridge.GrenadeProjectile(g)
}

func csBomb(b *cs.Bomb) *csbridge.BombState {
	return csbridge.Bomb(b)
}

func csActiveWeaponID(p *cs.Player) int {
	return csbridge.ActiveWeaponID(p)
}

func csActingPawn(p *cs.Player) *st.Entity {
	return csbridge.ActingPawn(p)
}

func csSetTeamStateEntity(ts *cs.TeamState, entity *st.Entity) {
	csbridge.SetTeamStateEntity(ts, entity)
}
