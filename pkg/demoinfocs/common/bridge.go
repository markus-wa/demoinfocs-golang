package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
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
	commonbridge.TeamState = func(ts any) *commonbridge.TeamStateState {
		return &ts.(*TeamState).state
	}
}
