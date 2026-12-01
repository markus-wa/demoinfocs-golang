# Migrating from v5 to v6

One line per breaking change, old → new.

- Go: requires at least `go 1.24` → `go 1.27`.
- `ParserWarn` of type `WarnTypeUnknownProtobufMessage`: `RegisterNetMessageHandler(func(events.ParserWarn))` → `RegisterEventHandler(func(events.ParserWarn))`; net-message handlers no longer receive any `ParserWarn`.
- `ParserWarn` of type `WarnTypeUnknownDemoCommandMessageType`: dispatched on the parsing goroutine, concurrently with other handlers → on the handlers' goroutine, in order with the frames. All handlers now run sequentially on one goroutine.
