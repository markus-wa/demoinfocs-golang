package demoinfocs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync/atomic"
	"time"

	dp "github.com/markus-wa/godispatch"
	"google.golang.org/protobuf/proto"

	bit "github.com/markus-wa/demoinfocs-golang/v6/internal/bitread"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/broadcast"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// sendTablesParser is the send-tables parser, see stbridge.Parser.
type sendTablesParser = stbridge.Parser[st.ServerClasses, func(*st.Entity, stbridge.EntityOp) error]

// header contains information from a demo's header.
type header struct {
	Filestamp       string        // aka. File-type
	NetworkProtocol int           // Not sure what this is for
	ServerName      string        // Server's 'hostname' config value
	ClientName      string        // Usually 'GOTV Demo'
	MapName         string        // E.g. de_cache, de_nuke, cs_office, etc.
	GameDirectory   string        // Usually 'csgo'
	PlaybackTime    time.Duration // Demo duration in seconds (= PlaybackTicks / Server's tickrate)
	PlaybackTicks   int           // Game duration in ticks (= PlaybackTime * Server's tickrate)
}

/*
Parser can parse a CS2 demo.
A Parser must be created with NewParser(); the zero value is not usable.

Parser.ParseNextFrame() and Parser.ParseToEnd() can be used to parse the demo
(the demo header is parsed automatically when parsing starts).

Use Parser.On() to receive notifications about events and Parser.OnNetMessage() for net-messages.

Example (without error handling):

	f, _ := os.Open("/path/to/demo.dem")
	p := demoinfocs.NewParser(f)
	defer p.Close()
	p.On(func(e events.BombExplode) {
		fmt.Printf("%c site went BOOM!\n", e.Site)
	})
	p.ParseToEnd(context.Background())

Prints out '{A/B} site went BOOM!' when a bomb explodes.

Errors of the parser itself (e.g. truncated or corrupt demos) are returned by ParseToEnd() and ParseNextFrame().
Panics of handlers are re-panicked on the calling goroutine as *PanicError, see ParseToEnd().
To stop parsing from a handler, cancel the context passed to ParseToEnd() - don't panic.

Concurrency: all handlers (event, net-message and entity handlers) run sequentially on one goroutine,
so they can share state without synchronization. GameState() and the objects it returns are only safe to read
inside handlers (or after parsing). CurrentFrame(), Progress() and FrameCount() are safe to call from any goroutine,
e.g. to show the progress in a UI.
Close() is not safe to call while ParseToEnd() or ParseNextFrame() is running (it's a data race),
see Parser.Close() for how to stop parsing from another goroutine.

Handlers are plain functions, so the logic that reacts to events can be unit-tested by calling
the handlers directly, without a Parser, see examples/mocking.
*/
type Parser struct {
	// Important fields

	config                          config
	demostream                      io.Reader      // the stream passed to NewParser(), opened lazily, see ensureOpen()
	bitReader                       *bit.BitReader // nil until the demo stream is opened, see ensureOpen()
	stParser                        sendTablesParser
	msgQueue                        chan any       // Queue of net-messages
	msgDispatcher                   *dp.Dispatcher // Net-message dispatcher
	decryptionKey                   []byte         // Stored in `match730_*.dem.info` see MatchInfoDecryptionKey().
	gameEventHandler                gameEventHandler
	entityBinder                    entityBinder
	eventDispatcher                 *dp.Dispatcher
	currentFrame                    atomic.Int64 // Demo-frame, not ingame-tick. Atomic: CurrentFrame() / Progress() may be polled from any goroutine
	playbackFrames                  atomic.Int64 // Number of frames of the demo (from CDemoFileInfo). Not in header (unlike PlaybackTicks): Progress() / FrameCount() read it from any goroutine
	readerFrame                     int          // Like currentFrame, but counted on the parsing goroutine, see queueFrameParsed()
	tickInterval                    float32      // Duration between ticks in seconds
	header                          *header      // Pointer so we can check for nil
	gameState                       *GameState
	demoInfoProvider                demoInfoProvider // Provides demo infos to other packages that the core package depends on
	abort                           abortState       // Why parsing stops (errors, cancellation, handler panics), see aborted()
	done                            bool             // Set once parsing has finished (successfully or not), see finishParsing()
	doneErr                         error            // The result of parsing once done is set
	source2FallbackGameEventListBin []byte           // sv_hibernate_when_empty bug workaround
	ignorePacketEntitiesPanic       bool             // Report PacketEntities decoding failures as ParserWarn instead of failing (some POV demos have rare broken PacketEntities)
	/**
	 * Set to the client slot of the recording player.
	 * Always -1 for GOTV demos.
	 */
	recordingPlayerSlot           int
	disableMimicSource1GameEvents bool
	eagerVelocityTracking         bool
	snapshotTick                  int           // server tick of the last svc_PacketEntities, see Player.Velocity()
	processingSnapshot            bool          // true while a svc_PacketEntities is applied, see Player.Velocity()
	framePositionRecorders        []func() bool // see Player.Velocity()
	lazyVelocityTrackingWarned    bool
	missingPropsWarned            map[missingProperty]struct{} // see demoInfoProvider.PropertyMissing()

	// Additional fields, mainly caching & tracking things

	gameEventDescs       map[int32]*msg.CMsgSource1LegacyGameEventListDescriptorT // Maps game-event IDs to descriptors
	stringTables         []*msg.CSVCMsg_CreateStringTable                         // Contains all created sendtables, needed when updating them
	delayedEventHandlers []func()                                                 // Contains event handlers that need to be executed at the end of a tick (e.g. flash events because FlashDuration isn't updated before that)
	pendingMessagesCache []pendingMessage                                         // Cache for pending messages that need to be dispatched after the current tick
	pendingMsgBufs       []*[]byte                                                // Pool entries backing pendingMessagesCache's buffers, returned to msgBufPool when the packet is done
	pendingMsgs          []any                                                    // The decoded net-messages (and warnings) of the current packet, see decodeDemoPacket()
	snappyScratch        []byte                                                   // Reusable snappy decode destination for compressed frames (single-threaded frame parsing)
	largeFrameBuf        []byte                                                   // Reusable buffer for frame payloads larger than maxPooledBuffer, see readLargePayload()
	largestPayload       int                                                      // Largest frame payload (raw or decoded) read completely so far, see retainLimit()
	userCmdStates        map[int32]*userCmdPlayerState                            // Per-player command-number ring reconstructed from full + delta updates
	userCmdButtonStates  map[int32]*userCmdButtonPlayerState                      // Per-player buttonstate1 of the current command, see UserCmdParsingButtonsOnly
	userCmdsHandled      atomic.Bool                                              // Set once a net-message handler that receives CSVCMsg_UserCommands was registered, see pendUserCmdButtons()
	hasUserCmdMessages   bool                                                     // True once a CSVCMsg_UserCommands message has been seen; replace the legacy m_nButtonDownMaskPrev prop
	lastUniqueID         uint64                                                   // Backs nextUniqueID; ids for grenades/infernos/equipment created during this parse
}

// nextUniqueID returns the next monotonically increasing id for entities created during this parse
// (grenade projectiles, infernos, equipment instances). Ids are unique within the Parser and
// reproducible across parses of the same demo (creation follows the deterministic parse order).
// Ids from different Parser instances may collide, so don't key data across demos by them.
//
// All construction happens on the message-handling goroutine, but the atomic keeps it
// race-detector-clean if that ever changes.
func (p *Parser) nextUniqueID() cs.UniqueID {
	return cs.UniqueID(atomic.AddUint64(&p.lastUniqueID, 1))
}

// ServerClasses returns the server-classes of this demo.
// These are available after events.DataTablesParsed has been fired.
// Before that it is empty, but a value obtained early still reflects classes that are registered later.
func (p *Parser) ServerClasses() st.ServerClasses {
	return p.stParser.ServerClasses()
}

// GameState returns the current game-state.
// It contains most of the relevant information about the game such as players, teams, scores, grenades etc.
func (p *Parser) GameState() *GameState {
	return p.gameState
}

// CurrentFrame return the number of the current frame, aka. 'demo-tick' (Since demos often have a different tick-rate than the game).
// Starts with frame 0, should go up to FrameCount() but might not be the case (usually it's just close to it).
// Safe to call from any goroutine, also while parsing.
func (p *Parser) CurrentFrame() int {
	return int(p.currentFrame.Load())
}

// CurrentTime returns the time elapsed since the start of the demo
func (p *Parser) CurrentTime() time.Duration {
	return time.Duration(float64(p.gameState.ingameTick) * float64(p.tickInterval) * float64(time.Second))
}

// TickRate returns the tick-rate the server ran on during the game.
//
// Returns tick rate based on CSVCMsg_ServerInfo if possible.
// Otherwise returns tick rate based on demo header or -1 if the header info isn't available.
func (p *Parser) TickRate() float64 {
	if p.tickInterval != 0 {
		return 1.0 / float64(p.tickInterval)
	}

	if p.header != nil {
		return legacyTickRate(*p.header)
	}

	return -1
}

func legacyTickRate(h header) float64 {
	if h.PlaybackTime == 0 {
		return 0
	}

	return float64(h.PlaybackTicks) / h.PlaybackTime.Seconds()
}

// TickTime returns the time a single tick takes.
//
// Returns tick time based on CSVCMsg_ServerInfo if possible.
// Otherwise returns tick time based on demo header or -1 if the header info isn't available.
func (p *Parser) TickTime() time.Duration {
	if p.tickInterval != 0 {
		return time.Duration(float64(time.Second) * float64(p.tickInterval))
	}

	if p.header != nil {
		return legayTickTime(*p.header)
	}

	return -1
}

func legayTickTime(h header) time.Duration {
	if h.PlaybackTicks == 0 {
		return 0
	}

	return time.Duration(h.PlaybackTime.Nanoseconds() / int64(h.PlaybackTicks))
}

// Progress returns the parsing progress from 0 to 1.
// Where 0 means nothing has been parsed yet and 1 means the demo has been parsed to the end.
//
// Might not be 100% correct since it's just based on the reported tick count of the header.
// May always return 0 if the demo header is corrupt.
//
// Safe to call from any goroutine, also while parsing.
func (p *Parser) Progress() float32 {
	frames := p.playbackFrames.Load()
	if frames == 0 {
		return 0
	}

	return float32(p.currentFrame.Load()) / float32(frames)
}

// FrameCount returns the total number of frames in the demo, or -1 if it is not yet known.
//
// For Source 2 (CS2) demos the total only becomes available once the trailing CDemoFileInfo has
// been parsed - typically at the very end of ParseToEnd - and is absent from the pre-parse header,
// so this returns -1 throughout parsing for those demos. Use it to branch cleanly rather than
// relying on Progress() (which returns 0 while the total is unknown).
// Safe to call from any goroutine, also while parsing.
func (p *Parser) FrameCount() int {
	frames := p.playbackFrames.Load()
	if frames <= 0 {
		return -1
	}

	return int(frames)
}

/*
On registers a handler for game events of type E and returns a function that removes it again.

Events are delivered by value: E is an event type from package events (e.g. events.Kill),
an interface that event types implement (e.g. events.BombEvent) or any for all events.
On panics if E is a pointer type, since such a handler would never be called.

Example:

	p.On(func(e events.WeaponFire) {
		fmt.Printf("%s fired their %s\n", e.Shooter.Name(), e.Weapon)
	})

The returned function may be called from inside a handler; calling it more than once has no further effect.
A handler that's unregistered by another one while an event is being dispatched still gets that event, but no later ones.
*/
func (p *Parser) On[E any](h func(E)) (unregister func()) {
	if t := reflect.TypeFor[E](); t.Kind() == reflect.Pointer {
		panic(fmt.Sprintf("Parser.On: events are delivered by value, use func(%s) instead of func(%s)", t.Elem(), t))
	}

	id := p.eventDispatcher.RegisterHandler(func(e E) { //nolint:forbidigo // public API, registers user handlers
		// ctx can be done before watchContext() has unregistered the handlers, see #868
		if p.aborted() {
			return
		}

		h(e)
	})

	return func() { p.eventDispatcher.UnregisterHandler(id) }
}

/*
OnNetMessage registers a handler for net-messages of type M and returns a function that removes it again.

Net-messages are delivered by pointer: M is a message type from package msg, e.g. *msg.CSVCMsg_ServerInfo.

The messages are shared with the parser, which keeps some of them (e.g. *msg.CSVCMsg_CreateStringTable,
*msg.CMsgSource1LegacyGameEventList and the baseline bytes of *msg.CDemoStringTables) for later parsing.
Handlers must not modify them, changing one corrupts what's parsed afterwards - use proto.Clone() for a copy.

Handlers run after the parser's own handling of the message, so GameState() includes its changes
(e.g. the entities of a *msg.CSVCMsg_PacketEntities). Events the parser dispatches for a message may come later though:
some game-events of a *msg.CMsgSource1LegacyGameEvent are only dispatched at the end of the frame.

The messages of a DEM_FullPacket (*msg.CDemoStringTables, *msg.CNETMsg_Tick and *msg.CSVCMsg_PacketEntities) are
dispatched after its *msg.CDemoFullPacket. They repeat state that was already sent: the CNETMsg_Tick equals the previous
one and the CSVCMsg_PacketEntities isn't a delta. Only its user commands are filtered out, in every UserCmdParsingMode.

See also: On
*/
func (p *Parser) OnNetMessage[M proto.Message](h func(M)) (unregister func()) {
	if _, ok := any((*msg.CSVCMsg_UserCommands)(nil)).(M); ok {
		p.userCmdsHandled.Store(true)
	}

	id := p.msgDispatcher.RegisterHandler(func(m M) { //nolint:forbidigo // public API, registers user handlers
		// ctx can be done before watchContext() has unregistered the handlers, see #868
		if p.aborted() {
			return
		}

		h(m)
	})

	return func() { p.msgDispatcher.UnregisterHandler(id) }
}

// Close closes any open resources used by the Parser (go routines, file handles).
// If the demo stream passed to NewParser() implements io.Closer, it's closed too.
// This must be called before discarding the Parser to avoid memory leaks.
// Returns an error if closing of underlying resources fails (all of them are closed regardless).
//
// Close must not be called while ParseToEnd() or ParseNextFrame() is running,
// neither from another goroutine nor from a handler: it's a data race that can make parsing hang or fail.
// To stop parsing early, cancel the context passed to ParseToEnd(), wait for it to return and then call Close()
// (with ParseNextFrame(), stop calling it, then call Close()).
func (p *Parser) Close() error {
	p.msgDispatcher.RemoveAllQueues()

	// Release the reused frame buffers (up to maxRetainedBuffer each), callers may keep the Parser around.
	p.largeFrameBuf = nil
	p.snappyScratch = nil

	var errs []error

	if p.bitReader != nil {
		// Doesn't close the demo stream, see demoReader.
		err := p.bitReader.Close()
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to close BitReader: %w", err))
		}
	}

	if closer, ok := p.demostream.(io.Closer); ok {
		err := closer.Close()
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to close demo stream: %w", err))
		}
	}

	return errors.Join(errs...)
}

// ensureOpen opens the demo stream for reading, unless it's open already.
// It's called when parsing starts, so NewParser() doesn't read from the stream.
//
// May panic (e.g. with io.EOF for an empty stream), so it must be called within
// the recover scope of ParseToEnd() / ParseNextFrame().
func (p *Parser) ensureOpen() {
	if p.bitReader != nil {
		return
	}

	r := newDemoReader(p.demostream)

	if p.config.Format == demoFormatFile {
		p.bitReader = bit.NewLargeBitReader(r)
	} else {
		p.bitReader = bit.NewSmallBitReader(r)
	}
}

// aborted reports whether parsing is being aborted: a fatal error or a handler panic has been recorded
// or the context passed to ParseToEnd() is done, see abortState.
// Message handlers no-op once it is set, so the queued backlog drains without further decoding.
func (p *Parser) aborted() bool {
	return p.abort.aborted()
}

// setError records a fatal error, see abortState.setError().
func (p *Parser) setError(err error) {
	p.abort.setError(err)
}

// handlePanic is the PanicHandler of the message dispatcher, it's called on the message-handling goroutine.
// Handler panics are recorded via setPanic(), anything else is a decoding failure.
// It must never panic, otherwise the message-handling goroutine dies and parsing deadlocks.
func (p *Parser) handlePanic(r any) {
	if classifyPanic(r) == panics.KindUser {
		p.abort.setPanic(panics.Capture(r))

		return
	}

	p.abort.setError(newDecodeError(panics.NewFailure(r), p.CurrentFrame()))
}

func (p *Parser) unregisterAllHandlers() {
	if p.msgDispatcher != nil {
		p.msgDispatcher.UnregisterAllHandlers()
	}

	if p.eventDispatcher != nil {
		p.eventDispatcher.UnregisterAllHandlers()
	}
}

// poolBitReader pools r, which must wrap an in-memory reader: Pool() only fails when closing the underlying reader does.
func poolBitReader(r *bit.BitReader) {
	_ = r.Pool()
}

// NewParser creates a new Parser.
// The options are applied on top of the default configuration, see Option.
//
// The demostream io.Reader (e.g. os.File or bytes.Reader) must provide demo data in the '.DEM' format,
// unless it's a *broadcast.Reader: then the Parser reads the live CSTV broadcast frame format.
// Only a *broadcast.Reader passed directly is detected, not one wrapped in another reader (e.g. bufio.Reader).
// The stream isn't read until parsing starts (see ParseToEnd() and ParseNextFrame()).
// If it implements io.Closer, Parser.Close() closes it.
//
// Example for a live CSTV broadcast:
//
//	r, err := broadcast.NewReader(ctx, "http://localhost:8080/s85568392932860274t1733091777")
//	if err != nil {
//		return err
//	}
//
//	p := demoinfocs.NewParser(r)
//	defer p.Close()
//
//	err = p.ParseToEnd(ctx)
//
// See also: ParseFile()
func NewParser(demostream io.Reader, opts ...Option) *Parser {
	cfg := newConfig(opts)

	if _, ok := demostream.(*broadcast.Reader); ok {
		cfg.Format = demoFormatCSTVBroadcast
	}

	return newParserFromConfig(demostream, cfg)
}

// ParserCallback configures a Parser (e.g. registers handlers) before ParseFile() parses the demo.
type ParserCallback func(*Parser) error

// ParseFile parses a demo file at the given path.
// The handler is called with the Parser instance before parsing starts.
// The options are applied on top of the default configuration, see Option.
//
// Returns an error if the file can't be opened, if the parser encounters an error or ctx is done before the end of the demo.
// Panics with a *PanicError if a handler panics, see Parser.ParseToEnd().
func ParseFile(ctx context.Context, path string, configure ParserCallback, opts ...Option) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}

	defer f.Close()

	p := NewParser(f, opts...)
	defer p.Close()

	err = configure(p)
	if err != nil {
		return fmt.Errorf("failed to configure parser: %w", err)
	}

	err = p.ParseToEnd(ctx)
	if err != nil {
		return fmt.Errorf("failed to parse demo: %w", err)
	}

	return nil
}

//nolint:funlen
func newParserFromConfig(demostream io.Reader, cfg config) *Parser {
	var p Parser

	// Init parser
	p.config = cfg
	p.demostream = demostream

	p.missingPropsWarned = make(map[missingProperty]struct{})
	p.demoInfoProvider = demoInfoProvider{parser: &p}
	p.gameState = newGameState(p.demoInfoProvider)
	p.userCmdStates = make(map[int32]*userCmdPlayerState)
	p.userCmdButtonStates = make(map[int32]*userCmdButtonPlayerState)
	p.gameEventHandler = newGameEventHandler(&p, cfg.IgnoreErrBombsiteIndexNotFound)
	p.recordingPlayerSlot = -1
	p.snapshotTick = -1
	p.disableMimicSource1GameEvents = cfg.DisableMimicSource1Events
	p.eagerVelocityTracking = cfg.EagerVelocityTracking
	p.source2FallbackGameEventListBin = cfg.Source2FallbackGameEventListBin
	p.ignorePacketEntitiesPanic = cfg.IgnorePacketEntitiesPanic
	p.decryptionKey = cfg.NetMessageDecryptionKey

	// Only the message dispatcher has a queue, events are dispatched synchronously
	// (their handlers' panics reach the PanicHandler through the net-message handler that dispatched them).
	p.msgDispatcher = dp.NewDispatcherWithConfig(dp.Config{PanicHandler: p.handlePanic})
	p.eventDispatcher = new(dp.Dispatcher)
	p.abort.onStop = p.unregisterAllHandlers

	// Created up front so ServerClasses() values obtained before the header is parsed stay live.
	p.stParser = stNewParser()
	p.stParser.OnEntity(p.onEntity)

	registerInternal(&p, p.handleGameEventList)
	registerInternal(&p, p.handleGameEvent)
	registerInternal(&p, p.handleServerInfo)
	registerInternal(&p, p.handleCreateStringTable)
	registerInternal(&p, p.handleUpdateStringTable)
	registerInternal(&p, p.handleSetConVar)
	registerInternal(&p, p.handleServerRankUpdate)
	registerInternal(&p, p.handleMessageSayText)
	registerInternal(&p, p.handleMessageSayText2)
	registerInternal(&p, p.handleEncryptedData)
	registerInternal(&p, p.handleSendTables)
	registerInternal(&p, p.handleFileInfo)
	registerInternal(&p, p.handleDemoFileHeader)
	registerInternal(&p, p.handleClassInfo)
	registerInternal(&p, p.handleStringTables)
	registerInternal(&p, p.handleFrameParsed)
	registerInternal(&p, p.handleQueuedParserWarn)
	registerInternal(&p, p.gameState.handleIngameTickNumber)
	registerInternal(&p, p.handleUserCommands)
	registerInternal(&p, p.handleQueuedUserCmds)
	registerInternal(&p, p.handleFullPacketUserCommands)
	registerInternal(&p, p.handlePacketEntities)

	if cfg.MsgQueueBufferSize >= 0 {
		p.initMsgQueue(cfg.MsgQueueBufferSize)
	}

	p.entityBinder = entityBinder{
		gameState:                     p.gameState,
		eventDispatcher:               p.eventDispatcher,
		serverClasses:                 p.ServerClasses,
		bombsiteA:                     bombsite{index: -1},
		bombsiteB:                     bombsite{index: -1},
		triggers:                      make(map[int]*boundingBoxInformation),
		disableMimicSource1GameEvents: p.disableMimicSource1GameEvents,
		clearGrenadeProjectiles:       func() { p.gameEventHandler.clearGrenadeProjectiles() },
		setError:                      p.setError,
		delay:                         func(handler func()) { p.delayedEventHandlers = append(p.delayedEventHandlers, handler) },
		currentFrame:                  p.CurrentFrame,
		bombExploded:                  func() { p.gameEventHandler.recordBombExploded() },
		nextUniqueID:                  p.nextUniqueID,
		currentTime:                   p.CurrentTime,
		hasUserCmdMessages:            func() bool { return p.hasUserCmdMessages },
		rawPlayers:                    make(map[int]*cs.PlayerInfo),
		dirtyControllers:              make(map[int]*dirtyPlayerController),
		provisionalNames:              make(map[*cs.Player]struct{}),
		equipmentTypePerModel:         make(map[uint64]cs.EquipmentType),
	}

	return &p
}

func (p *Parser) initMsgQueue(buf int) {
	p.msgQueue = make(chan any, buf)
	p.msgDispatcher.AddQueues(p.msgQueue)
}

type demoInfoProvider struct {
	parser *Parser
}

func (p demoInfoProvider) IngameTick() int {
	return p.parser.gameState.IngameTick()
}

func (p demoInfoProvider) TickRate() float64 {
	return p.parser.TickRate()
}

func (p demoInfoProvider) EagerVelocityTracking() bool {
	return p.parser.eagerVelocityTracking
}

func (p demoInfoProvider) SnapshotTick() int {
	return p.parser.snapshotTick
}

func (p demoInfoProvider) ProcessingSnapshot() bool {
	return p.parser.processingSnapshot
}

func (p demoInfoProvider) TrackFramePosition(record func() bool, lazy bool) {
	p.parser.framePositionRecorders = append(p.parser.framePositionRecorders, record)

	if lazy && !p.parser.lazyVelocityTrackingWarned {
		p.parser.lazyVelocityTrackingWarned = true

		p.parser.eventDispatcher.Dispatch(events.ParserWarn{
			Message: "Player.Velocity() called on a demo without networked player velocity; deriving it from position " +
				"deltas from now on - it's zero for a newly tracked player until the next entity snapshot has been applied. " +
				"Use demoinfocs.WithEagerVelocityTracking(true) to record all players from the start.",
			Type: events.WarnTypeVelocityTrackingStartedLazily,
		})
	}
}

// NetworkProtocol returns the demo's network protocol (patch version), 0 if not (yet) known.
func (p demoInfoProvider) NetworkProtocol() int {
	if p.parser.header == nil {
		return 0
	}

	return p.parser.header.NetworkProtocol
}

func (p demoInfoProvider) RecordingPlayerSlot() int {
	return p.parser.recordingPlayerSlot
}

func (p demoInfoProvider) FindPlayerByControllerHandle(handle st.Handle) *cs.Player {
	return p.parser.gameState.Participants().FindByControllerHandle(handle)
}

func (p demoInfoProvider) FindPlayerByPawnHandle(handle st.Handle) *cs.Player {
	return p.parser.gameState.Participants().FindByPawnHandle(handle)
}

func (p demoInfoProvider) FindEntityByHandle(handle st.Handle) *st.Entity {
	return p.parser.gameState.EntityByHandle(handle)
}

func (p demoInfoProvider) FindEntityByID(id int) *st.Entity {
	return p.parser.gameState.entities[id]
}

func (p demoInfoProvider) FindWeaponByEntityID(entityID int) *cs.Equipment {
	return p.parser.gameState.weapons[entityID]
}

func (p demoInfoProvider) TeamState(team cs.Team) *cs.TeamState {
	return p.parser.gameState.Team(team)
}

// missingProperty identifies a property a getter didn't find, see demoInfoProvider.PropertyMissing().
type missingProperty struct {
	serverClass, name string
}

// PropertyMissing dispatches a WarnTypeMissingProperty ParserWarn, once per server-class and property.
func (p demoInfoProvider) PropertyMissing(entity *st.Entity, name string) {
	err := &st.PropertyNotFoundError{Name: name, EntityID: entity.ID()}
	if class := entity.ServerClass(); class != nil {
		err.ServerClass = class.Name()
	}

	key := missingProperty{serverClass: err.ServerClass, name: name}
	if _, warned := p.parser.missingPropsWarned[key]; warned {
		return
	}

	p.parser.missingPropsWarned[key] = struct{}{}

	p.parser.eventDispatcher.Dispatch(events.ParserWarn{
		Message: err.Error() + ", reading it as zero (it may be newer than the demo or renamed in a game update)",
		Type:    events.WarnTypeMissingProperty,
		Err:     err,
	})
}
