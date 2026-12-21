package demoinfocs

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// msgBufPool recycles the byte slices that hold frame payloads, see readFramePayload().
// proto.Unmarshal always copies bytes fields into the message, and net-messages are copied into the frameBatch,
// so the payload isn't used anymore once the frame is queued.
var msgBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 1024)
		return &b
	},
}

func getMsgBuf(n int) *[]byte {
	bp := msgBufPool.Get().(*[]byte)
	if cap(*bp) < n {
		*bp = make([]byte, 0, n)
	}

	*bp = (*bp)[:0]

	return bp
}

func putMsgBuf(bp *[]byte) {
	// Large buffers (from rare large payloads) aren't kept, so they don't stay allocated.
	if bp != nil && cap(*bp) <= maxPooledBuffer {
		msgBufPool.Put(bp)
	}
}

const (
	gameRulesPrefixS2 = "m_pGameRules"
)

const (
	// Filestamps found in the first 8 bytes of demo files, identifying the demo format.
	filestampS1 = "HL2DEMO"
	filestampS2 = "PBDEMS2"

	// GUID assigned to bot players.
	botGUID = "BOT"
)

// parseHeader attempts to parse the header of the demo and stores it in p.header.
// If not done manually this will be called by Parser.ParseNextFrame() or Parser.ParseToEnd().
//
// Returns ErrInvalidFileType if the filestamp (first 8 bytes) doesn't match PBDEMS2.
func (p *Parser) parseHeader() error {
	var h header

	isCSTVBroadcast := p.config.Format == demoFormatCSTVBroadcast

	if isCSTVBroadcast {
		h.Filestamp = filestampS2
	} else {
		h.Filestamp = p.bitReader.ReadCString(8)
	}

	switch h.Filestamp {
	case filestampS1:
		return fmt.Errorf("%w: CS:GO demos are no longer supported, use v3 (CS:GO only) or v4 (CS:GO and CS2)", ErrInvalidFileType)

	case filestampS2:
		if !isCSTVBroadcast {
			p.bitReader.Skip(8 << 3) // skip 8 bytes
		}

	default:
		return ErrInvalidFileType
	}

	bufferSize := p.config.MsgQueueBufferSize
	if bufferSize < 0 {
		// The amount of ticks seems to be a good indicator of how many events we'll get
		bufferSize = msgQueueSize(h.PlaybackTicks)
	}

	p.queue = newFrameQueue(bufferSize, p.handleFrames)

	p.header = &h

	return nil
}

func msgQueueSize(ticks int) int {
	const (
		msgQueueMinSize = 20000
		msgQueueMaxSize = 500000
	)

	size := math.Max(msgQueueMinSize, float64(ticks))
	size = math.Min(msgQueueMaxSize, size)

	return int(size)
}

// ParseToEnd attempts to parse the demo until the end.
//
// Parsing is aborted when ctx is done (it may be cancelled from a handler or another goroutine):
// no further events are dispatched, all handlers are unregistered, net-messages that are already
// queued are dropped and context.Cause(ctx) is returned, so errors.Is(err, context.Canceled)
// and errors.Is(err, context.DeadlineExceeded) can be used to detect it.
// Entity handlers (sendtables callbacks such as ServerClass.OnEntityCreated() and Property.OnUpdate()) can still be
// called for the rest of the CSVCMsg_PacketEntities message that's being applied when ctx is done.
// If ctx is already done, ParseToEnd returns right away without parsing anything.
// To stop parsing from a handler, cancel ctx (e.g. via context.WithCancelCause()) - don't panic.
//
// Returned errors:
//   - ErrUnexpectedEndOfDemo (also matches io.ErrUnexpectedEOF) if the demo is truncated.
//     All net-messages read up to that point are still handled.
//   - a *DecodeError (matches ErrDecodeFailed) if some data couldn't be decoded,
//     because it's corrupt or uses a schema / format this version doesn't support.
//     Sizes read from the demo are limited (e.g. frames to 16 MiB, far above what real demos use),
//     larger ones are a DecodeError too.
//     DEM_FullPacket frames whose content can't be decoded are skipped with a ParserWarn instead,
//     see events.WarnTypeBrokenFullPacket.
//   - ErrInvalidFileType if the stream doesn't contain a CS2 demo.
//   - errors returned by the demo stream (wrapped).
//   - context.Cause(ctx), see above.
//
// If several of these happen, the one of the earliest frame of the demo is returned: e.g. a decoding failure
// of a frame that was read before the demo turned out to be truncated takes precedence over ErrUnexpectedEndOfDemo.
// Between a cancellation and an error, the one that happened first is returned (e.g. a cancellation after the
// demo turned out to be truncated doesn't replace ErrUnexpectedEndOfDemo, and vice versa).
// The events dispatched before an error are valid.
//
// If a handler panics, parsing stops and ParseToEnd panics with a *PanicError on the calling goroutine,
// which contains the original panic value and stack trace. This takes precedence over any error.
//
// ParseToEnd can't be resumed after it returned (or panicked):
// further calls (to ParseToEnd() or ParseNextFrame()) return the same error, nil after success,
// or ErrParserStopped after a handler panic.
func (p *Parser) ParseToEnd(ctx context.Context) (err error) {
	if p.done {
		return p.doneErr
	}

	if ctx.Err() != nil {
		return context.Cause(ctx)
	}

	stopWatchingContext := p.watchContext(ctx)

	defer func() {
		err = p.finishParsing(recover(), err, true, stopWatchingContext)
		if err == nil {
			p.ensurePlaybackValuesAreSet()
		}
	}()

	p.ensureOpen()

	if p.header == nil {
		err = p.parseHeader()
		if err != nil {
			return err
		}
	}

	p.queue.start()

	if p.queue.limit > 0 {
		p.queue.startPreparing(p.decodeAhead)
	}

	// Errors of the message-handling goroutine and the cancellation of ctx are collected by finishParsing().
	for {
		more, err := p.parseNext()
		if err != nil {
			return err
		}

		if !more || p.aborted() {
			return nil
		}
	}
}

// watchContext aborts parsing via abortState.setCancelled() once ctx is done, which also stops
// all handlers and drains the queued backlog without dispatching it.
// Until setCancelled() has run (context.AfterFunc() runs it on a separate goroutine),
// aborted() checks ctx directly so cancelling from within a handler takes effect immediately.
//
// The returned function must be called before the message queues are removed.
// It waits for a running abort to finish so no handler is called after ParseToEnd() returns.
func (p *Parser) watchContext(ctx context.Context) (stop func()) {
	if ctx.Done() == nil {
		// ctx can never be cancelled (e.g. context.Background())
		return func() {}
	}

	p.abort.ctx = ctx

	aborted := make(chan struct{})

	stopAfterFunc := context.AfterFunc(ctx, func() {
		p.abort.setCancelled(context.Cause(ctx))
		close(aborted)
	})

	return func() {
		if !stopAfterFunc() {
			<-aborted
		} else if ctx.Err() != nil {
			// ctx was cancelled but the AfterFunc hasn't been started yet
			p.abort.setCancelled(context.Cause(ctx))
		}
	}
}

// finishParsing ends a ParseToEnd() / ParseNextFrame() call, it must be deferred by them.
//
// r is the value recovered from the parsing goroutine (nil if it didn't panic), readerErr the error it returned.
// If last is set (or there's an error), the parser is done: the message queue is closed and further
// ParseToEnd() / ParseNextFrame() calls return the resulting error.
//
// A handler panic is re-panicked as *PanicError, otherwise the error that takes precedence is returned,
// see abortState.
//
// stopWatchingContext is the function returned by watchContext().
func (p *Parser) finishParsing(r any, readerErr error, last bool, stopWatchingContext func()) error {
	if r != nil {
		readerErr = p.readerFailure(r)
	}

	// Recorded before the queue is drained (so a cancellation of ctx during the drain doesn't replace it),
	// but without stopping the handlers: all the messages that were read are still handled,
	// also if the demo is truncated or corrupt. Their errors take precedence, see abortState.
	p.abort.setReaderError(readerErr)

	// Handles every queued message.
	// After a handler panic the handlers are unregistered already (see abortState.setPanic()),
	// so this just empties the queue.
	p.queue.sync()

	// Only stop watching ctx after the queue is drained: handlers skip messages once ctx is done
	// (see aborted()), so a cancellation during the drain must still be recorded.
	stopWatchingContext()

	pe, err := p.abort.result()
	if pe != nil {
		p.markDone(ErrParserStopped)

		panic(pe)
	}

	if err == nil {
		if last {
			p.markDone(nil)
		}

		return nil
	}

	// stops the handlers, if the error didn't already (errors of the parsing goroutine don't)
	p.abort.stop()
	p.markDone(err)

	return err
}

// readerFailure converts the panic r of the parsing goroutine into an error.
// A panic of user code (the demo stream, see demoReader; handler panics are recovered by handleFrames()) is
// recorded instead, nil is returned.
func (p *Parser) readerFailure(r any) error {
	switch classifyPanic(r) {
	case panics.KindUser:
		p.abort.setPanic(panics.Capture(r))

		return nil

	case panics.KindEndOfDemo:
		// Only the main demo stream panics with a bare io.EOF / io.ErrUnexpectedEOF here,
		// nested readers have their own boundaries (see netMsgReader).
		return errUnexpectedEndOfDemo

	case panics.KindRead:
		return fmt.Errorf("reading demo: %w", r.(*panics.ReadError).Err) //nolint:forcetypeassert // see Classify()

	case panics.KindDecode:
	}

	return newDecodeError(panics.NewFailure(r), p.readerFrame)
}

// markDone marks the parser as done, further ParseToEnd() / ParseNextFrame() calls return err.
// It drops what's only needed for parsing, callers may keep the Parser around (e.g. for GameState()).
func (p *Parser) markDone(err error) {
	p.queue.close()

	p.queue, p.batch, p.pendingMessagesCache = nil, nil, nil
	p.demostream = nil
	p.bitReader = nil
	p.largeFrameBuf = nil
	p.snappyScratch = nil

	p.done = true
	p.doneErr = err
}

/*
ParseNextFrame attempts to parse the next frame / demo-tick (not ingame tick).

Returns true unless the demo command 'stop' or an error was encountered.
The returned errors are the same as for ParseToEnd() (except for the cancellation):
e.g. ErrUnexpectedEndOfDemo for truncated demos and a *DecodeError if some data couldn't be decoded.

If a handler panics, ParseNextFrame panics with a *PanicError, see ParseToEnd().

Once ParseNextFrame returned false (or panicked), further calls return the same error, nil after the end of the demo,
or ErrParserStopped after a handler panic.

ParseNextFrame doesn't take a context.Context: callers that need cancellation
should check their context between frames and stop calling ParseNextFrame once it's done.

See also: ParseToEnd() for parsing the complete demo in one go (faster).
*/
func (p *Parser) ParseNextFrame() (moreFrames bool, err error) {
	if p.done {
		return false, p.doneErr
	}

	defer func() {
		r := recover()
		if r != nil {
			moreFrames = false
		}

		err = p.finishParsing(r, err, !moreFrames, func() {})
		if err != nil {
			moreFrames = false
		}
	}()

	p.ensureOpen()

	if p.header == nil {
		err = p.parseHeader()
		if err != nil {
			return false, err
		}
	}

	return p.parseFrame()
}

var demoCommandMsgsCreators = map[msg.EDemoCommands]func() proto.Message{
	msg.EDemoCommands_DEM_Stop:            func() proto.Message { return &msg.CDemoStop{} },
	msg.EDemoCommands_DEM_FileHeader:      func() proto.Message { return &msg.CDemoFileHeader{} },
	msg.EDemoCommands_DEM_FileInfo:        func() proto.Message { return &msg.CDemoFileInfo{} },
	msg.EDemoCommands_DEM_SyncTick:        func() proto.Message { return &msg.CDemoSyncTick{} },
	msg.EDemoCommands_DEM_SendTables:      func() proto.Message { return &msg.CDemoSendTables{} },
	msg.EDemoCommands_DEM_ClassInfo:       func() proto.Message { return &msg.CDemoClassInfo{} },
	msg.EDemoCommands_DEM_StringTables:    func() proto.Message { return &msg.CDemoStringTables{} },
	msg.EDemoCommands_DEM_Packet:          func() proto.Message { return &msg.CDemoPacket{} },
	msg.EDemoCommands_DEM_SignonPacket:    func() proto.Message { return &msg.CDemoPacket{} },
	msg.EDemoCommands_DEM_ConsoleCmd:      func() proto.Message { return &msg.CDemoConsoleCmd{} },
	msg.EDemoCommands_DEM_CustomData:      func() proto.Message { return &msg.CDemoCustomData{} },
	msg.EDemoCommands_DEM_UserCmd:         func() proto.Message { return &msg.CDemoUserCmd{} },
	msg.EDemoCommands_DEM_FullPacket:      func() proto.Message { return &msg.CDemoFullPacket{} },
	msg.EDemoCommands_DEM_SaveGame:        func() proto.Message { return &msg.CDemoSaveGame{} },
	msg.EDemoCommands_DEM_SpawnGroups:     func() proto.Message { return &msg.CDemoSpawnGroups{} },
	msg.EDemoCommands_DEM_AnimationData:   func() proto.Message { return &msg.CDemoAnimationData{} },
	msg.EDemoCommands_DEM_AnimationHeader: func() proto.Message { return &msg.CDemoAnimationHeader{} },
	msg.EDemoCommands_DEM_Recovery:        func() proto.Message { return &msg.CDemoRecovery{} },
}

// readFramePayload reads the current frame's payload of the given size, as it's in the demo (i.e. maybe compressed).
//
// The payload is read into a pooled buffer bp, which the caller puts back with putMsgBuf().
// Payloads larger than maxPooledBuffer are read into a per-parser buffer instead, see readLargePayload().
// CSTV broadcasts retain buf in messages, so they get a new one. bp is nil in both cases.
//
// Outside of CSTV broadcasts, buf is only valid until the next frame is read,
// so it must not be retained, e.g. by unmarshaling with aliasing.
//
// size must be within the limit for the frame's command, see checkFramePayloadSize().
// If the demo ends within the payload, it panics with io.ErrUnexpectedEOF (truncated demo).
func (p *Parser) readFramePayload(size uint32, isCSTVBroadcast bool) (buf []byte, bp *[]byte) {
	n := int(size)

	switch {
	case isCSTVBroadcast:
		buf = make([]byte, 0, min(n, maxPreallocatedPayload))
		p.readPayloadInto(&buf, n)

		return buf, nil

	case n > maxPooledBuffer:
		buf = p.readLargePayload(n)

	default:
		bp = getMsgBuf(preallocSize(n, p.largestPayload))
		p.readPayloadInto(bp, n)
		buf = *bp
	}

	p.largestPayload = max(p.largestPayload, n)

	return buf, bp
}

// decompressPayload decompresses the payload of a frame into a per-parser buffer.
// The result is only valid until the next frame is read, like the one of readFramePayload().
func (p *Parser) decompressPayload(payload []byte, msgType msg.EDemoCommands) ([]byte, error) {
	buf, err := decodeSnappy(p.snappyScratch, payload, framePayloadLimit(msgType))
	if err != nil {
		return nil, err
	}

	p.largestPayload = max(p.largestPayload, len(buf))

	// Large scratches (from rare large payloads) aren't kept, so they don't stay allocated.
	if cap(buf) <= retainLimit(p.largestPayload) {
		p.snappyScratch = buf[:0]
	} else {
		p.snappyScratch = nil
	}

	return buf, nil
}

// readLargePayload reads a payload of n bytes (more than maxPooledBuffer) into p.largeFrameBuf and returns it.
// The buffer is kept for the next large payload (up to maxRetainedBuffer), so POV demos with many ~5 MB frames
// (DEM_AnimationData) don't allocate a new one per frame. It isn't put into msgBufPool,
// where small nested messages would take it and drop it (#743).
// The returned slice is only valid until the next frame is read, like the snappy scratch.
func (p *Parser) readLargePayload(n int) []byte {
	buf := p.largeFrameBuf[:0]
	if cap(buf) < n {
		buf = make([]byte, 0, preallocSize(n, p.largestPayload))
	}

	p.largeFrameBuf = nil

	p.readPayloadInto(&buf, n)

	// The payload was read completely, so it's real: keep the buffer, also if it grew past n while it was read.
	if cap(buf) <= maxRetainedBuffer {
		p.largeFrameBuf = buf[:0]
	}

	return buf
}

// readPayloadInto appends n bytes of the demo stream to buf.
// It panics with io.ErrUnexpectedEOF if the stream ends before (the demo is truncated):
// the bit reader returns the bytes up to the end of the stream without an error.
func (p *Parser) readPayloadInto(buf *[]byte, n int) {
	start := len(*buf)

	p.bitReader.ReadBytesInto(buf, n)

	if len(*buf)-start < n {
		panic(io.ErrUnexpectedEOF)
	}
}

// skipPayload skips the current frame's payload of the given size.
func (p *Parser) skipPayload(size uint32) {
	skipBitsInSteps(size, p.bitReader.Skip)
}

// maxSkipStep is the most bytes skipBitsInSteps() skips at once: its number of bits (1<<30) fits into a 32-bit int.
const maxSkipStep = 1 << 27

// skipBitsInSteps calls skipBits with the number of bits of size bytes,
// in steps so the number of bits doesn't overflow int on 32-bit platforms.
func skipBitsInSteps(size uint32, skipBits func(bits int)) {
	for remaining := size; remaining > 0; {
		step := min(remaining, maxSkipStep)

		skipBits(int(step) * 8)

		remaining -= step
	}
}

// queuedParserWarn is a ParserWarn of the parsing goroutine. It's queued like the net-messages, so it reaches
// the event handlers on the message-handling goroutine like every other event, in order with the frames.
type queuedParserWarn events.ParserWarn

func (p *Parser) handleQueuedParserWarn(w queuedParserWarn) {
	if p.aborted() {
		return
	}

	p.eventDispatcher.Dispatch(events.ParserWarn(w))
}

// queueFrame queues a frame with the given messages.
//
// If counted isn't set, only its tick and messages are handled. Otherwise it ends with FrameDone and increments
// currentFrame (see handleFrameParsed()). readerFrame is the same count on the parsing goroutine.
func (p *Parser) queueFrame(tick ingameTickNumber, counted bool, msgs ...any) {
	b := p.queue.begin()
	defer p.queue.publish()

	for _, m := range msgs {
		b.msgs = append(b.msgs, queuedMsg{msg: m})
	}

	p.endFrame(b, tick, counted)
}

// endFrame ends the frame with the messages added to b since the last one, see queueFrame().
// The sections of ParseSections() after the first handle the demo's signon frames uncounted: they're the first one's.
func (p *Parser) endFrame(b *frameBatch, tick ingameTickNumber, counted bool) {
	s := p.section
	b.endFrame(tick, counted && (s == nil || p.readerFrame >= s.signonFrames))

	if !counted {
		return
	}

	p.readerFrame++

	if s != nil && p.readerFrame == s.start {
		b.msgs = append(b.msgs, queuedMsg{msg: sectionWarmingUp(false)})
		b.endFrame(tick, false)
	}
}

// handleFrames handles the frames and their messages in order, it's called on the message-handling goroutine.
func (p *Parser) handleFrames(b *frameBatch) {
	defer func() {
		if r := recover(); r != nil {
			p.handlePanic(r) // stops all handlers, so the remaining frames don't have to be handled
		}
	}()

	p.batch = b

	defer func() { p.stParser.ReleaseDecoded(b.decoded) }()

	i := 0

	for _, f := range b.frames {
		if p.abort.stopped.Load() {
			return
		}

		p.gameState.handleIngameTickNumber(f.tick)

		for ; i < f.endMsg; i++ {
			p.handleMsg(&b.msgs[i])
		}

		if f.counted {
			p.handleFrameParsed()
		}
	}
}

// maxDecodedAhead is the number of bytes of entity data per batch after which decodeAhead() stops,
// so corrupt data can't make it allocate a lot before ApplyPacketEntities() notices.
const maxDecodedAhead = 1 << 20

// decodeAhead decodes the CSVCMsg_PacketEntities of a batch, it's called on the preparing goroutine (see frameQueue).
//
// What's decoded depends on the schema and instance baselines, so it stops at the messages that change them
// and returns false. The message-handling goroutine handles the batch before this one goes on,
// and decodes the batch's other CSVCMsg_PacketEntities itself.
func (p *Parser) decodeAhead(b *frameBatch) (goOn bool) {
	p.decodeAheadMu.Lock()
	defer p.decodeAheadMu.Unlock()

	if p.decodeAheadStopped {
		return true
	}

	size := 0

	for _, queued := range b.msgs {
		var entities *msg.CSVCMsg_PacketEntities

		switch m := queued.msg.(type) {
		case *packetEntities:
			entities = &m.msg
		case *msg.CSVCMsg_PacketEntities:
			entities = m

		case *msg.CSVCMsg_ServerInfo, *msg.CDemoSendTables, *msg.CDemoClassInfo,
			*msg.CDemoStringTables, *msg.CSVCMsg_CreateStringTable, *msg.CSVCMsg_UpdateStringTable:
			return false

		case *msg.CSVCMsg_EncryptedData:
			// It may contain any of these messages, see handleEncryptedData().
			if p.decryptionKey != nil {
				return false
			}
		}

		if entities == nil {
			continue
		}

		if p.abort.stopped.Load() {
			return true
		}

		if size += len(entities.GetEntityData()); size > maxDecodedAhead {
			return false
		}

		b.decoded = p.stParser.DecodePacketEntities(b.decoded, entities)
		b.decodedAhead++
	}

	return true
}

// parseFrame reads the next frame and queues its messages.
// It returns false after the last frame, failures to decode the frame are returned as *DecodeError.
//
//nolint:funlen
func (p *Parser) parseFrame() (more bool, err error) {
	cmd := msg.EDemoCommands(p.bitReader.ReadVarInt32())

	msgType := cmd & ^msg.EDemoCommands_DEM_IsCompressed
	msgCompressed := (cmd & msg.EDemoCommands_DEM_IsCompressed) != 0

	var (
		tick uint32
		size uint32
	)

	isCSTVBroadcast := p.config.Format == demoFormatCSTVBroadcast

	if isCSTVBroadcast {
		tick = uint32(p.bitReader.ReadInt(32))

		p.bitReader.Skip(8)

		if cmd == msg.EDemoCommands_DEM_Stop {
			p.queueFrame(ingameTickNumber(int32(tick)), true)

			return false, nil
		}

		size = uint32(p.bitReader.ReadInt(32))
	} else {
		tick = p.bitReader.ReadVarInt32()

		// This appears to actually be an int32, where a -1 means pre-game.
		if tick == 4294967295 {
			tick = 0
		}

		if msgType == msg.EDemoCommands_DEM_Stop {
			p.queueFrame(ingameTickNumber(int32(tick)), true)

			return false, nil
		}

		size = p.bitReader.ReadVarInt32()
	}

	ingameTick := ingameTickNumber(int32(tick))

	// A frame that's too large isn't read: its size is corrupt (real frames are far below the limit),
	// so the rest of the demo can't be read either, not even when it's a DEM_FullPacket (see below).
	err = checkFramePayloadSize(msgType, size)
	if err != nil {
		p.queueFrame(ingameTick, false) // its tick is still the current one

		return false, newDecodeError(err, p.readerFrame)
	}

	msgCreator := demoCommandMsgsCreators[msgType]
	if msgCreator == nil {
		p.queueFrame(ingameTick, true, queuedParserWarn{
			Message: fmt.Sprintf("skipping unknown demo commands message type with value %d", msgType),
			Type:    events.WarnTypeUnknownDemoCommandMessageType,
		})

		p.skipPayload(size)

		return true, nil
	}

	queued := false

	defer func() {
		// The tick of a frame that can't be read (or decoded) is still the current one.
		if !queued {
			p.queueFrame(ingameTick, false)
		}
	}()

	err = p.decodeFrame(ingameTick, msgCreator, size, msgType, msgCompressed, isCSTVBroadcast)
	if err != nil {
		// Some Valve matchmaking demos (~10% in 2023) contain a broken DEM_FullPacket, which the game skips as well (#409).
		// Full packets are snapshots of the state that's also sent with the regular packets, so they can be skipped.
		// The frame is still counted (see queueFrame()), so CurrentFrame() stays the same for all later frames.
		if msgType != msg.EDemoCommands_DEM_FullPacket {
			return false, newDecodeError(err, p.readerFrame)
		}

		de := newDecodeError(err, p.readerFrame)

		queued = true

		p.queueFrame(ingameTick, true, queuedParserWarn{
			Message: fmt.Sprintf("skipped broken DEM_FullPacket: %v", de.Cause),
			Type:    events.WarnTypeBrokenFullPacket,
			Err:     de,
		})

		return true, nil
	}

	queued = true

	return msgType != msg.EDemoCommands_DEM_Stop, nil
}

// decodeFrame reads and decodes the payload of the current frame and queues it.
// For (full) packets, the embedded net-messages are queued as well (see queueNetMessages()),
// nothing is queued for a frame that can't be decoded completely. Broadcast DEM_SpawnGroups frames are skipped (#887).
func (p *Parser) decodeFrame(
	tick ingameTickNumber,
	msgCreator func() proto.Message,
	size uint32,
	msgType msg.EDemoCommands,
	msgCompressed, isCSTVBroadcast bool,
) error {
	// shortcut(#887): the broadcast layout of DEM_SpawnGroups is unknown, so it's skipped and no *msg.CDemoSpawnGroups is dispatched
	if isCSTVBroadcast && msgType == msg.EDemoCommands_DEM_SpawnGroups {
		p.skipPayload(size)
		p.queueFrame(tick, true)

		return nil
	}

	buf, bp := p.readFramePayload(size, isCSTVBroadcast)
	defer putMsgBuf(bp)

	if msgType == msg.EDemoCommands_DEM_Packet || msgType == msg.EDemoCommands_DEM_SignonPacket {
		return p.queueDemoPacket(tick, buf, msgCompressed, isCSTVBroadcast)
	}

	var err error

	if msgCompressed {
		if isCSTVBroadcast {
			buf, err = decodeSnappy(nil, buf, framePayloadLimit(msgType))
		} else {
			buf, err = p.decompressPayload(buf, msgType)
		}

		if err != nil {
			return err
		}
	}

	m := msgCreator()

	err = proto.Unmarshal(buf, m)
	if err != nil {
		return err
	}

	if m, ok := m.(*msg.CDemoFullPacket); ok {
		return p.queueFullPacket(tick, m)
	}

	p.queueFrame(tick, true, m)

	return nil
}

func (p *Parser) handlePacketEntities(m *msg.CSVCMsg_PacketEntities) {
	if p.aborted() {
		return
	}

	// Used by Player.Velocity(). Also set for snapshots ApplyPacketEntities() ignores (e.g. the ones of
	// DEM_FullPacket, which repeat the last server tick) - position recording skips repeated ticks.
	if m.ServerTick != nil {
		p.snapshotTick = int(m.GetServerTick())
	}

	p.processingSnapshot = true

	b := p.batch

	if b.decodedAhead > 0 && p.decodeAheadStopped {
		p.dropDecoded()
	}

	if b.decodedAhead > 0 {
		b.decodedAhead--
	} else {
		b.decoded = p.stParser.DecodePacketEntities(b.decoded, m)
	}

	err := p.stParser.ApplyPacketEntities(b.decoded)
	if err != nil {
		// the entities before the failure were updated, but onEntity() wasn't called for them
		p.gameState.markInventoriesChanged()

		de := newDecodeError(err, p.CurrentFrame())

		// a warm-up fails instead, so the section before parses the frames, see ParseSections()
		if !p.ignorePacketEntitiesPanic || p.warmingUp {
			p.processingSnapshot = false

			p.setError(de)

			return
		}

		p.resetDecoder()

		p.eventDispatcher.Dispatch(events.ParserWarn{
			Message: fmt.Sprintf("encountered PacketEntities panic: %v", err),
			Type:    events.WarnTypePacketEntitiesPanic,
			Err:     de,
		})
	}

	// backstop for controller identity & connection changes not applied per entity yet
	p.entityBinder.flushPlayerControllerUpdates()

	p.processingSnapshot = false
}

// resetDecoder makes decoding go on from the entities as they were applied, after applying failed
// (e.g. for the entity budget): the entities after the failure were decoded, but not applied.
// Entities aren't decoded ahead anymore, and the ones that were are decoded again.
func (p *Parser) resetDecoder() {
	p.decodeAheadMu.Lock()
	defer p.decodeAheadMu.Unlock()

	p.decodeAheadStopped = true
	p.stParser.ResetDecoder()
	p.dropDecoded()
}

// dropDecoded drops the decoded entities of the batch that's being handled.
func (p *Parser) dropDecoded() {
	p.stParser.ReleaseDecoded(p.batch.decoded)
	p.batch.decoded, p.batch.decodedAhead = nil, 0
}

func (p *Parser) handleFrameParsed() {
	if p.aborted() {
		return
	}

	p.processFrameGameEvents()

	// Cache grenade weapons for the case where CS2 removes a grenade from the thrower's
	// inventory before the projectile entity is fully created (#580).
	// Iterates the underlying map directly: no snapshot allocation or sorting
	// is needed because updateLastKnownGrenadeWeapons only reads the player
	// and mutates parser-owned cache state, and map order doesn't matter here.
	if p.gameState.inventoriesChanged {
		p.gameState.inventoriesChanged = false
		p.gameState.activeGrenadeMatters = false

		for _, pl := range p.gameState.participantsRaw() {
			p.gameState.updateLastKnownGrenadeWeapons(pl)
		}
	}

	p.currentFrame.Add(1)
	p.eventDispatcher.Dispatch(events.FrameDone{})

	// Record positions after FrameDone so that handlers see the velocity relative to the previous frame.
	// Used by Player.Velocity() when m_vecVelocity isn't networked (demos before the AnimGraph 2 update).
	// Players only get registered once Velocity() is called for them (or with WithEagerVelocityTracking(true)).
	// Recorders of players whose controller is gone return false and are dropped.
	p.framePositionRecorders = slices.DeleteFunc(p.framePositionRecorders, func(record func() bool) bool {
		return !record()
	})
}

// CS2 demos playback info are available in the CDemoFileInfo message that should be parsed at the end of the demo.
// Demos may not contain it, as a workaround we update values with the last parser information at the end of parsing.
func (p *Parser) ensurePlaybackValuesAreSet() {
	if p.header.PlaybackTicks == 0 {
		p.header.PlaybackTicks = p.gameState.ingameTick
		p.playbackFrames.Store(p.currentFrame.Load())
		p.header.PlaybackTime = time.Duration(float32(p.header.PlaybackTicks)*float32(p.tickInterval)) * time.Second
	}
}
