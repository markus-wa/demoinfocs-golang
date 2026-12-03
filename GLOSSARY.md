# demoinfocs-golang

A Go library that parses CS2 demo files and exposes them as a live game state.

## Language

**Entity binder**:
The in-package `entityBinder` that binds the demo's entities to the game state: it turns entity and property updates into game state changes and events, as the `gameEventHandler` does for game events. Binding can be tested without a `Parser`.

**Family**:
One group of binding methods on the entity binder, per entity kind: rules, team states, bomb sites, players, weapons/grenades, bomb, hostages.

**Acting pawn**:
The pawn a player acts through: the pawn it controls (`m_hPawn`) if that's a player pawn, else its own. During a bot take-over the human and the bot share the bot's pawn, so both have its weapons.
_Avoid_: controlled pawn (that's also an observer pawn while dead)
