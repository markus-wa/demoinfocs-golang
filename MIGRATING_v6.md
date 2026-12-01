# Migrating from v5 to v6

One line per breaking change, old → new.

- Go: requires at least `go 1.24` → `go 1.27`.
- `ParserWarn` of type `WarnTypeUnknownProtobufMessage`: net-message handler `func(events.ParserWarn)` → `demoinfocs.On(p, func(events.ParserWarn))`; net-message handlers no longer receive any `ParserWarn`.
- `ParserWarn` of type `WarnTypeUnknownDemoCommandMessageType`: dispatched on the parsing goroutine, concurrently with other handlers → on the handlers' goroutine, in order with the frames. All handlers now run sequentially on one goroutine.
- `p.RegisterEventHandler(func(e events.Kill) {…})` → `demoinfocs.On(p, func(e events.Kill) {…})`. Events are delivered by value; `On` panics at registration for a pointer type like `func(*events.Kill)`, which never fired before.
- `p.RegisterNetMessageHandler(func(m *msg.CSVCMsg_ServerInfo) {…})` → `demoinfocs.OnNetMessage(p, func(m *msg.CSVCMsg_ServerInfo) {…})`. `M` must be a `proto.Message`; for all net-messages use `func(proto.Message)` instead of `func(any)`.
- `id := p.RegisterEventHandler(h)` + `p.UnregisterEventHandler(id)` → `unregister := demoinfocs.On(p, h)` + `unregister()` (same for net-messages). `godispatch.HandlerIdentifier` is no longer part of the API.
- Faking the parser through an interface with `RegisterEventHandler`: `On` is a function, not a method → test the handlers directly, see `examples/mocking`.
- `Property.Bind(&v, sendtables.ValTypeInt)` / `Entity.BindProperty("m_x", &v, sendtables.ValTypeInt)` → `entity.Property("m_x").OnUpdate(func(val sendtables.PropertyValue) { v = val.Int() })`.
