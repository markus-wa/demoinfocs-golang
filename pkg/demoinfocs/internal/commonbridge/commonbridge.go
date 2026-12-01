// Package commonbridge gives package demoinfocs write access to the parser state that package common keeps in
// unexported fields, e.g. of a Player.
//
// Package common sets the hooks in its init(). They take any because package common imports this package,
// so this package can't import it back.
package commonbridge

import (
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// PlayerState is the parser state of a common.Player, for what no entity prop carries (reliably).
type PlayerState struct {
	Entity              *st.Entity // the player controller, nil once a different person took it over in place
	EntityID            int        // the controller's entity ID, kept when Entity is nil
	UserID              int
	Name                string // the controller's m_iszPlayerName, a provisional name or "unknown"
	SteamID64           uint64 // the controller's m_steamID, never changes
	IsUnknown           bool
	FlashTick           int // in-game tick at which the player was last flashed
	ButtonsPressedState uint64
	// ConnectDispatched is set when PlayerConnect / BotConnect is dispatched for the player and cleared when it
	// disconnects. Player.IsConnected() reads the controller instead.
	ConnectDispatched bool
}

// Player returns the parser state of p, a *common.Player.
var Player func(p any) *PlayerState
