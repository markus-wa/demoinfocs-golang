# Migrating from v5 to v6

One line per breaking change, old → new, in two groups:

- [Code must change](#code-must-change): removals, renames and signature changes. The compiler finds most of them. Not all: where a field became a method, code that uses it without calling it can still compile. `pl.Entity != nil` is always true and `proj.Thrower == nil` always false. Run `go vet` as well: it reports these comparisons and `fmt` / `log` arguments like `fmt.Println(pl.Name)`, but not methods passed as any other `any` (struct fields, `map[string]any`, `slog`, `json.Marshal`), so search for those yourself.
- [Results change](#results-change): code that still compiles but gets different values, events, ordering, timing or errors. Mostly fixes; check them where your output depends on them.

Package `msg` isn't covered by [SemVer](https://semver.org/): it's generated from CS2's protobufs, so any release may change it, and with it what you read from `OnNetMessage`, `UserCmd.Command` and `GenericGameEvent.Data`.

## Code must change

This updates the import paths, including the moved packages, from v5 or an earlier v6 pre-release (use at your own risk, commit first):

```sh
find . -name '*.go' -not -path './vendor/*' -exec perl -pi -e '
  s#^(\s*|import )"(github.com/markus-wa/demoinfocs-golang/v[56]/\S+/(common|cstv|sendtablescs2))"#$1$3 "$2"#;
  s#(demoinfocs-golang/v[56]/pkg/demoinfocs)/common"#$1/cs"#;
  s#(demoinfocs-golang/v[56]/pkg/demoinfocs)/cstv"#$1/broadcast"#;
  s#(demoinfocs-golang/v5/pkg/demoinfocs/sendtables)/sendtablescs2"#$1"#;
  s#demoinfocs-golang/v5#demoinfocs-golang/v6#;
' {} +
```

It keeps the old package names as import aliases (`common`, `cstv`, `sendtablescs2`), so `common.Player` still works. Imports of removed packages (`fake`, `constants`, `option`) need manual changes, see below.

- Go: requires at least `go 1.24` → `go 1.27`.
- Import path `github.com/markus-wa/demoinfocs-golang/v5/...` → `github.com/markus-wa/demoinfocs-golang/v6/...`.
- Package `pkg/demoinfocs/common` → `pkg/demoinfocs/cs` (`common.Player` → `cs.Player`); cheapest: change the import path and keep the old name as an alias, `common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"`, one line per file. The lines below use `cs.`.
- Package `pkg/demoinfocs/cstv` → `pkg/demoinfocs/broadcast` (`cstv.Reader` → `broadcast.Reader`). The new side of the lines below uses `broadcast.`.
- `NewParserWithConfig(r, ParserConfig{X: v})` → `NewParser(r, WithX(v))` for `MsgQueueBufferSize`, `IgnoreErrBombsiteIndexNotFound`, `NetMessageDecryptionKey`, `DisableMimicSource1Events`, `Source2FallbackGameEventListBin`, `IgnorePacketEntitiesPanic`.
- `DefaultParserConfig`, `ParserConfig.Format`, `DemoFormat`, `DemoFormatFile`, `DemoFormatCSTVBroadcast` → removed; no options = the same defaults, the format is detected.
- (v6 pre-releases: `option.X(v)`, `option.Option`, `option.UserCmdParsingMode`, `option.UserCmdParsing*`) → `WithX(v)`, `Option`, `UserCmdParsingMode`, `UserCmdParsing*`.
- `ParserConfig.AdditionalNetMessageCreators`, `NetMessageCreator` (v6 pre-releases: `option.AdditionalNetMessageCreators`, `option.NetMessageCreator`) → removed; they had no effect. `OnNetMessage` handlers get the message types the parser knows, without a creator.
- `Parse(r, cb)`, `ParseWithConfig(r, cfg, cb)` → `p := NewParser(r, opts...)`, register handlers, `p.ParseToEnd(ctx)`.
- `ParseFile(path, cb)`, `ParseFileWithConfig(path, cfg, cb)` → `ParseFile(ctx, path, cb, opts...)`.
- `NewCSTVBroadcastParser(url)`, `NewCSTVBroadcastParserWithConfig(url, cfg)`, `ParseCSTVBroadcast(url, cb)`, `ParseCSTVBroadcastWithConfig(url, cfg, cb)`, `ParserConfig.CSTVTimeout` → `r, err := broadcast.NewReader(ctx, url, broadcast.WithTimeout(d))` + `NewParser(r)`.
- `cstv.NewReader(url, timeout)` → `broadcast.NewReader(ctx, url, broadcast.WithTimeout(timeout), broadcast.WithHTTPClient(c))`.
- `p.ParseToEnd()` → `p.ParseToEnd(ctx)`.
- `p.Cancel()` + `err == ErrCancelled` → cancel `ctx` + `errors.Is(err, context.Canceled)`.
- `p.Close()` → removed, delete the call: the Parser holds no goroutine between `ParseToEnd()` / `ParseNextFrame()` calls. It no longer closes the demo stream either: close the file you opened (`ParseFile` closes its own). v5's example `f, _ := os.Open(path)` + `NewParser(f)` + `defer p.Close()` closed `f` only through `p.Close()`: add `defer f.Close()`. To stop parsing from another goroutine, cancel `ctx`.
- `demoinfocs.Parser`, `GameState`, `GameRules`, `Participants` (interfaces) → `*Parser`, `*GameState`, `*GameRules`, `Participants` (struct).
- `ParserCallback` `func(Parser) error` → `func(*Parser) error`.
- `sendtables.Entity`, `Property`, `ServerClass`, `ServerClasses` (interfaces) and `sendtablescs2.X` → `*sendtables.Entity`, `*sendtables.Property`, `*sendtables.ServerClass`, `sendtables.ServerClasses` and `sendtables.X`.
- `Entity.GetClassId()` / `GetClassName()` → `Entity.ServerClass().ID()` / `ServerClass().Name()`.
- `Entity.GetIndex()` / `GetSerial()` → `Entity.ID()` / `SerialNum()`.
- `Entity.Destroy()` → removed; no replacement.
- `Entity.Get(name)`, `Exists(name)`, `GetBool`/`GetInt32`/`GetUint32`/`GetUint64`/`GetFloat32`/`GetString`, `Map()` → `Entity.PropertyValue(name)`.
- `sendtablescs2.NewParser(onPanic)`, `sendtablescs2.Parser` (v6 pre-releases: `sendtables.NewParser()`, `sendtables.Parser`) → unexported; the server-classes are `demoinfocs.Parser.ServerClasses()`.
- `sendtablescs2.Parser.FindEntity(i)` → `GameState().Entities()[i]`; `FindEntityByHandle(h)` → `GameState().EntityByHandle(h)`; `FilterEntity(f)` → range over `GameState().Entities()`; `ReadEnterPVS` → removed.
- `sendtables.PropertyEntry` → removed (unused).
- `ServerClass.PropertyEntries()` → `ServerClass.PropertyNames()`.
- `sendtables.EntityOp`, `EntityOp*`, `EntityHandler` → removed (only the parser's `OnEntity` used them); use `ServerClass.OnEntityCreated`, `Entity.OnDestroy`, `OnEnterPVS`, `OnLeavePVS`.
- `Equipment.UniqueID2()` (ULID), `GrenadeProjectile.UniqueID()` / `Inferno.UniqueID()` (`int64`) → `UniqueID()` returning `cs.UniqueID` (`uint64`) on all three, `uint64(id)` for the number. IDs stored from v5 won't match.
- (v6 pre-releases: `UniqueID.Uint64()`) → `uint64(id)`.
- `msg.File_<x>_proto` → `msg.File_v6_<x>_proto`.
- `msg.E_*` option extensions → removed.
- `p.RegisterEventHandler(func(e events.Kill) {…})` → `p.On(func(e events.Kill) {…})`. Events are delivered by value; `On` panics at registration for a pointer type like `func(*events.Kill)`, which never fired before.
- `p.RegisterNetMessageHandler(func(m *msg.CSVCMsg_ServerInfo) {…})` → `p.OnNetMessage(func(m *msg.CSVCMsg_ServerInfo) {…})`. `M` must be a `proto.Message`; for all net-messages use `func(proto.Message)` instead of `func(any)`.
- `id := p.RegisterEventHandler(h)` + `p.UnregisterEventHandler(id)` → `unregister := p.On(h)` + `unregister()` (same for net-messages). `godispatch.HandlerIdentifier` is no longer part of the API.
- `pkg/demoinfocs/fake`, `pkg/demoinfocs/sendtables/fake`, or faking the parser through an interface with `RegisterEventHandler` → removed; `On` is a generic method, which interfaces can't declare; test the handlers directly, see `examples/mocking`.
- `Property.Bind(&v, sendtables.ValTypeInt)` / `Entity.BindProperty("m_x", &v, sendtables.ValTypeInt)` → `entity.Property("m_x").OnUpdate(func(val sendtables.PropertyValue) { v = val.Int() })`.
- `pkg/demoinfocs/constants` → moved to `pkg/demoinfocs/internal/constants`; no longer importable. Resolve entity handles with `GameState().EntityByHandle(h)` (nil for an invalid handle), e.g. `GameState().Weapons()[e.ID()]` for a weapon handle.
- `demoinfocs.FlyingFlashbang` → unexported (no API returned it).
- `pl.Name`, `pl.SteamID64`, `pl.UserID`, `pl.EntityID`, `pl.Entity`, `pl.IsBot`, `pl.IsUnknown`, `pl.IsDefusing` → `pl.Name()`, `pl.SteamID64()`, … (read-only).
- `pl.Team` / `pl.TeamState` / `pl.GetTeam()` → `pl.Team()` / `pl.TeamState()`.
- `pl.FlashDuration` / `pl.GetFlashDuration()`, `float32` seconds, still set after the flash ended → `pl.BlindDuration()`, a `time.Duration`, 0 when not blinded. For seconds, use `pl.BlindDuration().Seconds()`; compare with e.g. `2*time.Second`. The raw value is the pawn's `m_flFlashDuration` (`pl.PlayerPawnEntity().PropertyValue("m_flFlashDuration")`; while controlling a bot it's on the bot's pawn).
- `pl.FlashDurationTime()` / `pl.FlashDurationTimeRemaining()` → `pl.BlindDuration()` / `pl.BlindDurationRemaining()`.
- `pl.FlashTick` → `pl.IsBlinded()` / `pl.BlindDurationRemaining()`.
- `pl.ButtonsPressedState`, `PlayerButtonsStateUpdate.ButtonsState` (`uint64`) → `pl.ButtonsPressedState()`, `PlayerButtonsStateUpdate.ButtonsState` (`cs.ButtonBitMask`); `uint64(mask)` for the number.
- `pl.IsConnected` → `pl.IsConnected()`.
- `pl.ActiveWeaponID()` → removed; use `pl.ActiveWeapon()`: `UniqueID()` as a stable key, `Entity().ID()` for the entity ID (`Entity()` is nil for an `EqUnknown` placeholder).
- `pl.Inventory` (map by entity-ID) → `pl.Weapons()` (slice sorted by entity-ID).
- `pl.IsPlanting` → `pl.IsPlanting()` (timing differs, see its godoc).
- `pl.IsReloading` → `pl.IsReloading()` (timing differs, false inside `WeaponReload` handlers; see its godoc).
- `pl.FlashbangCount()` `uint64` → `int`.
- `cs.NewPlayer`, `NewEquipment`, `NewHostage`, `NewInferno`, `NewGrenadeProjectile`, `NewTeamState` (+ setting `p.Name`, `p.Team`, …) → unexported; test doubles: `cs/cstest` (`Teams()`, `Equipment(typ)`, `Player(Name(…), Team(…), Health(…), SteamID64(…))`), otherwise parse a demo.
- `eq.Type`, `eq.Entity`, `eq.OriginalString`, `eq.Owner` → `eq.Type()`, `eq.Entity()`, `eq.OriginalString()`, `eq.Owner()` (read-only).
- `Equipment.AmmoType()` → removed (always 0 with CS2 demos).
- `proj.Thrower` / `proj.Owner` → `proj.Thrower()`.
- `proj.Entity`, `proj.WeaponInstance`, `proj.Trajectory` → `proj.Entity()`, `proj.WeaponInstance()`, `proj.Trajectory()` (a copy).
- `bomb.Carrier` → `bomb.Carrier()` (nil once the C4 entity is gone). Inside `BombPickup` handlers it's already the new carrier, inside `BombDropped` handlers already nil (was the dropper).
- `bomb.LastOnGroundPosition` → `bomb.Position()`.
- `ts.Entity` / `ts.Opponent`, `inf.Entity`, `hostage.Entity` → `ts.Entity()` / `ts.Opponent()`, `inf.Entity()`, `hostage.Entity()`.
- `ts.CurrentEquipmentValue()` / `RoundStartEquipmentValue()` / `FreezeTimeEndEquipmentValue()` → `ts.EquipmentValueCurrent()` / `EquipmentValueRoundStart()` / `EquipmentValueFreezeTimeEnd()`, as on `Player`.
- `PlayerInfo.Version`, `FriendsID`, `FriendsName`, `CustomFiles0`–`CustomFiles3`, `FilesDownloaded` → removed (never set with CS2 demos).
- `PlayerInfo.IsHltv` → `PlayerInfo.IsHLTV`.
- `PropertyValue.UInt32()` / `UInt64()` / `BoolVal()` → `Uint32()` / `Uint64()` / `Bool()`.
- Entity handles: `uint64` → `sendtables.Handle` in `PropertyValue.Handle()`, `GameState.EntityByHandle(h)`, `Participants.FindByPawnHandle(h)` and `FindByControllerHandle(h)`. Pass `val.Handle()` instead of `val.Uint64()`, convert a number read from an entity property with `sendtables.Handle(n)`; `h & 0x3fff` → `h.EntityID()` (-1 for the invalid handle), `h >> 14` → `h.SerialNum()`.
- `Entity.PropertyValueMust(name)` → `Entity.MustPropertyValue(name)`.
- `Participants.FindByHandle64(h)` → `Participants.FindByControllerHandle(h)`.
- `pl.ColorOrErr()` → `pl.Color()`.
- `cs.Grey`, `Yellow`, `Purple`, `Green`, `Blue`, `Orange` → `cs.ColorGrey`, `ColorYellow`, `ColorPurple`, `ColorGreen`, `ColorBlue`, `ColorOrange`.
- `cs.ConvertSteamIDTxtTo32`, `ConvertSteamID32To64`, `ConvertSteamID64To32` → removed; use `Player.SteamID64()` / `SteamID32()`, `RankUpdate.SteamID64()`; convert with `id64 = uint64(id32) + 76561197960265728`.
- `RankUpdate.SteamID32` `int32`, negative for account IDs from 2³¹ → `uint32`, like `Player.SteamID32()`.
- `SayText.EntIdx` → `SayText.PlayerIndex`.
- `SayText2.EntIdx` → `SayText2.EntityIndex` (the entity-ID of the sender's player controller).
- `events.WarnUnknownDemoCommandMessageType` → `events.WarnTypeUnknownDemoCommandMessageType`.
- `events.WarnType*` constants: untyped → typed `events.WarnType`; use `int(c)` where an `int` is needed.
- `cs.EquipmentIndexMapping[i]` → `cs.EquipmentTypeByItemIndex(i)`.
- `cs.KnifeTypeIndexMapping[i]` → `cs.KnifeTypeByItemIndex(i)`.
- `cs.MapEquipment(name)` → `cs.EquipmentTypeByName(name)`.
- (v6 pre-releases: `cs.KnifeTypes[name]`, `cs.MapKnifeType(name)`) → `cs.KnifeTypeByName(name)`.
- `cs.KnifeTypeNames[k]` → `k.String()`.
- Registering equipment or knives by adding to those maps → no longer possible.
- `events.BomsiteUnknown` → `events.BombsiteUnknown`.
- Structs `events.BombEvent` / `GrenadeEvent`, e.g. `e.GrenadeEvent.Thrower` → `events.BombEventBase` / `GrenadeEventBase`, `e.GrenadeEventBase.Thrower` (promoted fields like `e.Thrower` are unchanged).
- Interfaces `events.BombEventIf` / `GrenadeEventIf` → `events.BombEvent` / `GrenadeEvent` (`Base()` returns the `BombEventBase` / `GrenadeEventBase`); the old names are removed.
- `events.BombEventBase` (v5: struct `events.BombEvent`) has no `Site`: `e.BombEvent.Site` → `e.Site`.
- `Kill.AttackerBlind` → `Kill.KillerBlind`.
- `PlayerHurt.Player` → `PlayerHurt.Victim`.
- `HostageHurt.Player` → `HostageHurt.Attacker`.
- `BulletDamage.IsNoScope` / `IsAttackerInAir` → `BulletDamage.NoScope` / `AttackerInAir`.
- `BulletDamage.NumPenetrations` → `BulletDamage.PenetratedObjects`.
- `BulletDamage.DamageDirX` / `DamageDirY` / `DamageDirZ` (`float32`) → `BulletDamage.DamageDir` (`r3.Vector`).
- `Property.OnUpdate`, `ServerClass.OnEntityCreated`, `Entity.OnCreateFinished`, `OnDestroy`, `OnEnterPVS`, `OnLeavePVS`, `OnPositionUpdate`, `OnUpdateFinished`: no result → `unregister func()`, like `Parser.On`. Calls compile unchanged; only code that stores the method as a value or declares it in an interface breaks.
- `sendtables.PropertyValueType`, `ValTypeInt`, `ValTypeFloat32`, … → removed (internal; no public API takes them since `Property.Bind` was removed).

## Results change

- Handlers during `ParseNextFrame()`: on a goroutine of the parser → on the calling goroutine (`ParseToEnd()` unchanged).
- `WithMsgQueueBufferSize` (v5: `ParserConfig.MsgQueueBufferSize`): default 50000, each net-message counts as one and each frame as two → default 20000, each KB of queued data counts as one more, and consecutive user commands of a packet count as one message if only their buttons are read (the default). Re-check a size you tuned for v5.
- `cstv.NewReader` on a non-200 response to the initial requests: a JSON error or an error page in the demo stream → `broadcast.ErrUnexpectedStatus`.
- `panic(...)` in a handler to stop parsing → cancel `ctx` (`context.WithCancelCause`).
- A panic in a handler: returned as an error string → re-panicked on the caller's goroutine as `*PanicError` by `ParseToEnd`/`ParseNextFrame`; later calls return `ErrParserStopped`.
- Corrupt data: an error string or a panic → `*DecodeError` (`errors.Is(err, ErrDecodeFailed)`, with `Frame`, `Cause`, `Stack`).
- Errors from your `io.Reader`: a panic → an error `reading demo: …`.
- `NewParser` on an empty or failing stream: panics → returns the parser; the error comes from `ParseToEnd`/`ParseNextFrame`.
- Corrupt frame other than `DEM_FullPacket`: `ParserWarn` + empty message → `ErrDecodeFailed`.
- Broadcasts: `OnNetMessage(*msg.CDemoSpawnGroups)` called with a guessed payload → not called (#887).
- Frames above 16 MiB (64 MiB for `DEM_AnimationData`), field indices / collection sizes above 65536, entity state beyond the per-parse budgets: allocated and read → `ErrDecodeFailed`.
- `PropertyValueMust` panics with a `string` → with `*sendtables.PropertyNotFoundError`; inside a handler, parsing returns it as `*DecodeError`.
- `cs` getters on a demo without the property they read (e.g. `Player.ViewmodelFOV()` on 2023 demos): panic → zero value + one `ParserWarn{Type: WarnTypeMissingProperty}` per server-class and property; `Player.Color()` returns `ErrNotSupportedByDemo`.
- `Equipment.AmmoInMagazine()` / `Player.FlashbangCount()` on a demo without the property they read: `-1` / `0` without a warning → `0` + the same `ParserWarn`.
- `Equipment.AmmoInMagazine()`, `AmmoReserve()`, `ZoomLevel()`, `RecoilIndex()`, `Silenced()`, `Player.FlashbangCount()`, `IsSpottedBy()`, `Inferno.Fires()` while the property has no value yet, e.g. on POV demos: panic → zero value; `Fires()` leaves out fires whose position has none.
- `ParserConfig.IgnorePacketEntitiesPanic`: printed to stderr → `WithIgnorePacketEntitiesPanic(true)` dispatches `ParserWarn{Type: WarnTypePacketEntitiesPanic}`.
- `ParserConfig.IgnorePacketEntitiesPanic`: also swallowed your handlers' panics → `WithIgnorePacketEntitiesPanic(true)` no longer does.
- `ErrInvalidFileType` message `expecting HL2DEMO` → `expecting PBDEMS2`; match it with `errors.Is`.
- `github.com/pkg/errors` wrapping: `errors.Cause(err) == ErrX` → `errors.Is(err, ErrX)`; `%+v` no longer prints a stack trace.
- `events.WarnTypeMissingNetMessageDecryptionKey` / `WarnTypeCantReadEncryptedNetMessage` value `10` / `11` → `14` / `15` (only stored numbers are affected).
- `Property.Value()` of a held `*sendtables.Property` from several goroutines after parsing: read-only → writes on first read; synchronize those reads yourself.
- `PropertyValue.Array()`, `Value().Any` of an array or struct property, and the value an update handler gets (v5: the parser's own slice, with `*fieldState` elements you couldn't name) → a copy: structs and nested arrays are `[]any`, and writing to it doesn't change the parser. Re-read it to see later updates.
- `[]byte` / `[]float32` property values (e.g. 2D and 4D vectors), also as elements of the arrays above: usually each entity had its own → entities of the same class can share the values they were created with (#942). Don't write to them, copy first.
- Property names that exist in several send-nodes of a class, e.g. `m_vecX` → the send-node-prefixed name, e.g. `m_vecVelocity.m_vecX`, `m_vecViewOffset.m_vecX`. Unique names like `m_iHealth` are unaffected.
- Proto full name `CSVCMsg_ServerInfo` → `com.github.markus_wa.demoinfocs_golang.v6.CSVCMsg_ServerInfo` (`protoregistry`, `anypb`). Go types are unchanged.
- Your `PacketEntities` / `ServerInfo` net-message handlers: ran before the parser applied the message if registered before parsing, after it if registered later (e.g. in `DataTablesParsed`) → always after, so `GameState().Entities()` includes the message's changes; changing the message in a handler no longer affects the parser.
- `PlayerHurt.HealthDamageTaken`: `dmg_health` minus over-damage → the HP actually removed, health before the hit minus `Health` (can be `dmg_health + 1`; `dmg_health` if the hit pawn isn't networked); use `PlayerHurt.HealthDamage` to reproduce HLTV's ADR.
- `PlayerHurt.Victim.Health()` (v5: `PlayerHurt.Player`) → the HP before the hit (the event is dispatched before the entity update); `PlayerHurt.Health` is the HP after.
- `BombDropped.EntityID`: the player's entity ID → the C4's; the player's is `BombDropped.Player.EntityID()`.
- Handlers for all bomb events (`events.BombEvent`, v5: `BombEventIf`): not called for `BombDropped` and `BombPickup` → called for them too.
- `BombPlanted` / `BombExplode` when the planter's pawn arrives after the planted C4: dispatched at C4 creation with a nil `Player` → at the end of the frame, with the planter if it resolves.
- `Player.Name()` / `SteamID64()`: from userinfo → from `CCSPlayerController` (`m_iszPlayerName` / `m_steamID`); the Steam name is in `PlayerInfo` / `PlayerConnect`.
- `Player.IsBot()`: userinfo's `IsFakePlayer` → `m_steamID == 0`.
- A slot taken over by someone else: same `*Player` → a new `*Player`; the previous one gets `PlayerDisconnected`.
- `PlayerNameChange`: dispatched on userinfo changes → on `CCSPlayerController` name changes, not for placeholder names (empty / SteamID64).
- `PlayerInfo` / `StringTablePlayerUpdateApplied`: on every re-send → only when a slot's info changes.
- Reading a `Player` in your own `CCSPlayerController` property handlers → in `Entity.OnUpdateFinished(func())`; the parser applies controller changes there.
- PVS re-entry with the same serial: new `*Entity`, `ServerClass.OnEntityCreated` → same `*Entity`, no `OnEntityCreated`, `Entity.OnEnterPVS`.
- PVS re-entry with the same serial: property handlers fire for every value of the re-created entity → only for values that changed.
- `GameState().EntityByHandle(h)` for a stale handle: the entity that re-used the index → nil.
- `Entity.Position()` / `OnPositionUpdate(h)` of an entity without a position, e.g. a player controller: panic → the zero vector / `h` is never called.
- `Player.PlayerPawnEntity()`: any entity at the pawn handle → nil unless it's a `CCSPlayerPawn`.
- `GrenadeEvent.Grenade`: the last grenade of that type the player threw → the projectile's `WeaponInstance`.
- `Kill.Weapon` / `PlayerHurt.Weapon` for a grenade that isn't found among the thrown ones: nil, or for an inferno whose projectile isn't known the last fire grenade the player threw → a new `Equipment` of the event's type with a nil `Entity()`.
- `ItemPickup` / `ItemEquip` / `ItemDrop` of a Medi-Shot, `cs.EquipmentTypeByName("healthshot")` (v5: `MapEquipment`): `EqUnknown` → `EqHealthShot`.
- `EquipmentType.String()` of `EqHealthShot`, `EqShield`, `EqFists`, `EqAxe`, `EqHammer`, `EqWrench`, `EqTablet`, `EqSnowball`, `EqBumpMine`, `EqBreachCharge`, `EqZoneRepulsor`, `EqTacticalAwarenessGrenade`, `EqHeavyAssaultSuit`, `EqNightVision`: `""` → their name, e.g. `Medi-Shot`.
- `ItemRefund` of a weapon the player dropped and took back, or whose previous owner's money changed since: could be missing → dispatched. One caused only by the previous owner's money: dispatched → not anymore.
- `ItemRefund` when the server resets the money (match start or restart, round restore): dispatched → not anymore, except at a restart when only one player had spent money.
- `InfernoStart`: dispatched on inferno creation → at the end of the inferno's creation frame.
- POV demos on PVS re-entry of a projectile / inferno: repeated `GrenadeProjectileThrow`, grenade `WeaponFire`, `InfernoStart` → dispatched once.
- `FlashExplode` on demos with `flashbang_detonate` game-events: twice per flashbang → once; with `WithDisableMimicSource1Events(true)`: never → once per `flashbang_detonate`.
- `PlayerFlashed` victims: paired with flashbangs in FIFO order → by detonation.
- `PlayerFlashed.FlashDuration()`, `pl.BlindDuration()`, `pl.BlindDurationRemaining()`: off by up to 256 ns (float32 maths) → the networked value cut to whole ns.
- `p.CurrentTime()`, `p.TickTime()`, `PlayerSound.Duration`: rounded by `float32` maths (`CurrentTime()` to steps of 262 µs around one hour of game time) → computed in `float64`.
- `BombExplode`: also when the server removed a planted bomb at shutdown → only on a real detonation.
- `Player.Weapons()`, `GameState().Hostages()`, `Participants.SpottersOf()` / `SpottedBy()`: map order → sorted by entity ID.
- `GameState().Weapons()` for an invalid handle in a weapon slot: an `EqUnknown` placeholder at key `16383` → no entry.
- Projectiles / infernos left at round end: destroyed in throw order → in entity-ID order.
- `ParserWarn` of type `WarnTypeUnknownProtobufMessage`: net-message handler `func(events.ParserWarn)` → `p.On(func(events.ParserWarn))`; net-message handlers no longer receive any `ParserWarn`.
- `ParserWarn` of type `WarnTypeUnknownDemoCommandMessageType`: dispatched on the parsing goroutine, concurrently with other handlers → on the handlers' goroutine, in order with the frames. All handlers now run sequentially, one at a time.
- `ParserWarn.Type` of an unknown game-event, an unknown `SayText2` `MsgName` and a rank update for an unknown player: `WarnTypeUndefined` → `WarnTypeUnknownGameEvent` / `WarnTypeUnknownSayText2MsgName` / `WarnTypeRankUpdateUnknownPlayer`.
- Unknown demo commands: skipped at any size and not counted → above 16 MiB `ErrDecodeFailed`; each one counts as a frame (`CurrentFrame()`, `FrameDone`).
- A game-event without a descriptor or with fewer keys than its descriptor: parsing fails → skipped with `ParserWarn{Type: WarnTypeBrokenGameEvent}`, no `GenericGameEvent`.
- Bot take-overs: `pl.Inventory` of the human only (the bot kept its weapons from before the take-over) → `Weapons()`, `ActiveWeapon()`, `FlashbangCount()`, `IsDefusing()`, `IsPlanting()`, `IsReloading()` of the human and of the bot both read the bot's pawn.
- `eq.Owner()` of a destroyed weapon: nil → its last owner.
- `PlayerInfo.XUID` from a `[U:1:N]` networkid (when `player_connect`'s `xuid` is 0): account ID `N*2+1` → `N`; an unparseable networkid: parsing fails → `ParserWarn{Type: WarnTypeXUIDParsingFailure}` and XUID 0.
- `%v`/`%s`/`%q`/`%x` of `Team`, `EquipmentClass`, `ZoomLevel`, `HostageState`, `ButtonBitMask` (now also `PlayerButtonsStateUpdate.ButtonsState`), `RoundEndReason`, `RoundMVPReason`, `Bombsite`, `HitGroup`, `WarnType`: the number → the constant's name without its type prefix (e.g. `CounterTerrorists`, `Attack|Jump`; hex-encoded for `%x`); use `%d` for the number.
- `UserCmdParsingDisabled` (v6 pre-releases: the `CSVCMsg_UserCommands` of demo packets were still decoded and passed to `OnNetMessage` handlers, including ones for `proto.Message` and other interfaces they satisfy) → skipped without decoding: those handlers don't receive them, and a malformed one no longer fails the parse with `ErrDecodeFailed`; `UserCmdParsingNetMessagesOnly` keeps the old behaviour.
