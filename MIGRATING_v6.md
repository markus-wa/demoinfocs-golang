# Migrating from v5 to v6

One line per breaking change, old → new.

- Go: requires at least `go 1.24` → `go 1.27`.
- `ParserWarn` of type `WarnTypeUnknownProtobufMessage`: net-message handler `func(events.ParserWarn)` → `p.On(func(events.ParserWarn))`; net-message handlers no longer receive any `ParserWarn`.
- `ParserWarn` of type `WarnTypeUnknownDemoCommandMessageType`: dispatched on the parsing goroutine, concurrently with other handlers → on the handlers' goroutine, in order with the frames. All handlers now run sequentially on one goroutine.
- `p.RegisterEventHandler(func(e events.Kill) {…})` → `p.On(func(e events.Kill) {…})`. Events are delivered by value; `On` panics at registration for a pointer type like `func(*events.Kill)`, which never fired before.
- `p.RegisterNetMessageHandler(func(m *msg.CSVCMsg_ServerInfo) {…})` → `p.OnNetMessage(func(m *msg.CSVCMsg_ServerInfo) {…})`. `M` must be a `proto.Message`; for all net-messages use `func(proto.Message)` instead of `func(any)`.
- `id := p.RegisterEventHandler(h)` + `p.UnregisterEventHandler(id)` → `unregister := p.On(h)` + `unregister()` (same for net-messages). `godispatch.HandlerIdentifier` is no longer part of the API.
- Faking the parser through an interface with `RegisterEventHandler`: `On` is a generic method, which interfaces can't declare → test the handlers directly, see `examples/mocking`.
- `Property.Bind(&v, sendtables.ValTypeInt)` / `Entity.BindProperty("m_x", &v, sendtables.ValTypeInt)` → `entity.Property("m_x").OnUpdate(func(val sendtables.PropertyValue) { v = val.Int() })`.
- `pkg/demoinfocs/constants` → moved to `pkg/demoinfocs/internal/constants`; no longer importable. Copy the values you need (e.g. `InvalidEntityHandleSource2 = 1<<24 - 1`).
- `demoinfocs.FlyingFlashbang` → unexported (no API returned it).
- `common.NewPlayer`, `NewEquipment`, `NewHostage`, `NewInferno`, `NewGrenadeProjectile`, `NewTeamState`: unchanged, but now documented as for tests and mocks only and not covered by API stability guarantees.
