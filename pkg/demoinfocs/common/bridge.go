package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
)

// Write access to the parser state of common types for package demoinfocs, see commonbridge.
func init() {
	commonbridge.Player = func(p any) *commonbridge.PlayerState {
		return &p.(*Player).state
	}
}
