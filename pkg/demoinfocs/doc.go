/*
Package demoinfocs provides a demo parser for the game Counter-Strike 2 (CS2).
It was originally based on the official demoinfogo tool by Valve as well as Stats Helix's demoinfo.
CS:GO demos are not supported anymore, use v3 (CS:GO only) or v4 (CS:GO and CS2) of this library for those.

A good entry point to using the library is the Parser type, see NewParser() and ParseFile().

Demo events are documented in the events package.

Collections returned by the game state are either live or copies:
  - Live: GameState.GrenadeProjectiles(), Infernos(), Weapons(), Entities() and GameRules.ConVars() return the
    parser's own maps, which change as parsing continues. Don't modify them and only read them inside handlers;
    copy them (e.g. maps.Clone) to keep them.
  - Copies: e.g. the maps and slices of all Participants methods, GameState.Hostages(), TeamState.Members(),
    Inferno.Fires(), Fires.Active() and sendtables.ServerClasses.All() are new on every call, and the parser never
    updates them. Fires.List() returns that Fires' own slice.

Either way pointer elements (e.g. *cs.Player, *sendtables.Entity) are the parser's own objects and keep changing.
*/
package demoinfocs
