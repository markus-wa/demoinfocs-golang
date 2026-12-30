package demoinfocs

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/internal/bitread"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

/*
ParseSections parses a demo in sections, each with its own Parser, concurrently.
It's faster than Parser.ParseToEnd() on a machine with several cores, but it needs more memory
(about that of a Parser per section), and the results of the sections have to be merged by the caller.

The demo is split at DEM_FullPacket frames (snapshots of the game state, about one per minute of the demo)
into up to runtime.GOMAXPROCS(0)/2 sections of about the same size, which are parsed at the same time
(a Parser uses about two cores).
A demo that can't be split (e.g. a short one, or one without full packets) is parsed in one section, like by ParseToEnd().

configure is called for each section, in the order of the demo, on the calling goroutine before parsing starts.
It gets the section's Parser (with opts applied) to register handlers on, it must not parse.
If it returns an error, ParseSections returns it (wrapped) without parsing.

Each frame of the demo belongs to exactly one section, which dispatches the events and net-messages that ParseToEnd()
dispatches for it, so these are dispatched once (e.g. events.Kill and events.FrameDone).
Within a section, all handlers run sequentially and in the order of the demo, like with ParseToEnd(),
but the handlers of different sections run concurrently. CurrentFrame() and GameState().IngameTick() are those of the demo,
so the results of the sections can be merged by frame or tick: the events with CurrentFrame() == n belong to
the section whose events.FrameDone has CurrentFrame() == n+1. A section can be empty.
Each Parser's GameState() is the section's: it has the state of the demo at the section's frames,
with these exceptions, for which a section only knows the frames since the full packet before it (about a minute):
  - Participants() lacks the players who left before (only their userinfo string-table entries, see events.PlayerInfo).
  - The unique IDs of cs.Equipment and cs.GrenadeProjectile are unique within a section, not across.
  - Header().PlaybackTicks, PlaybackTime and PlaybackFrames, Progress() and FrameCount() come from the demo's
    CDemoFileInfo at its end: before it's parsed, they're the section's own (e.g. Progress() is 0).

To get there, a section (but the first) starts like a demo that was recorded from the full packet before its first frame:
  - First it handles the demo's signon frames and the net-messages that set what the frames before it depend on:
    their string tables and ConVars. So in each section, the events and net-messages of these are dispatched again,
    e.g. events.DataTablesParsed, events.PlayerInfo and events.ConVarsUpdated (but no events.FrameDone).
    Their CurrentFrame() is that of the warm-up's first frame and their IngameTick() that of the frame they're from,
    both before the section's own frames (the ones it dispatches events.FrameDone for), so a merge by the rule above drops them.
  - Then it parses the frames from the full packet before its first frame (its warm-up), which creates the entities
    and the state derived from earlier frames (e.g. grenades in the air, who is planting the bomb).
    The handlers registered with On() and OnNetMessage() aren't called for these frames, which belong to the section before.
    The handlers of entities (see ServerClasses()) are, since they may register the handlers of later frames.
  - Sections don't start after a frame or net-message that they can't catch up with (e.g. a new schema),
    or at a full packet that can't be decoded (it's skipped, see ParseToEnd()).
    If the warm-up fails (e.g. corrupt entity data in the full packet, which ParseToEnd() doesn't decode,
    also with WithIgnorePacketEntitiesPanic()), the section before parses the section's frames instead.
    The section then has no frames: it only dispatched the events of its signon and catch-up, and of entities in its warm-up.

Errors: if a section fails, the sections after it are stopped, and the error or panic of the earliest section
that failed is returned (like ParseToEnd() returns the one of the earliest frame).
The errors are those of ParseToEnd(), e.g. ErrUnexpectedEndOfDemo or a *DecodeError: if a demo is truncated,
the last section returns ErrUnexpectedEndOfDemo after handling everything up to there.
Sections that are stopped may have dispatched events of frames after the frame that failed.
The limits on decoding corrupt data apply per section, like for a demo that starts at the section.
If ctx is done, all sections stop and context.Cause(ctx) is returned.
If a handler panics, its section stops and ParseSections panics with its *PanicError on the calling goroutine
(after the earlier sections are done, if none of them fails).

r must contain a demo in the '.DEM' format, it's read concurrently by the sections (see io.ReaderAt).

Example, counting the kills of each section:

	f, err := os.Open("/path/to/demo.dem")
	if err != nil {
		return err
	}

	defer f.Close()

	var kills []*int // one per section

	err = demoinfocs.ParseSections(ctx, f, func(p *demoinfocs.Parser) error {
		n := new(int)
		kills = append(kills, n)

		p.On(func(events.Kill) { *n++ })

		return nil
	})
*/
func ParseSections(ctx context.Context, r io.ReaderAt, configure ParserCallback, opts ...Option) error {
	cfg := newConfig(opts)

	n := cfg.sections
	if n == 0 {
		n = max(1, runtime.GOMAXPROCS(0)/2)
	}

	sections := splitDemo(r, cfg, n)
	parsers := make([]*Parser, len(sections))

	for i, s := range sections {
		p := newParserFromConfig(s.stream(r), cfg)
		p.section = s
		p.currentFrame.Store(int64(s.from.frame))

		// A section can't know whom Player.Velocity() was called for in the frames before it, so where the velocity is
		// derived from positions (demos before AnimGraph 2) it records them for every player from its warm-up on.
		p.eagerVelocityTracking = p.eagerVelocityTracking || i > 0

		err := configure(p)
		if err != nil {
			return fmt.Errorf("failed to configure parser: %w", err)
		}

		parsers[i] = p
	}

	return parseConcurrently(ctx, parsers)
}

// parseConcurrently parses the sections of ParseSections(), see there for the errors and panics.
func parseConcurrently(ctx context.Context, parsers []*Parser) error {
	var (
		wg     sync.WaitGroup
		errs   = make([]error, len(parsers))
		panics = make([]any, len(parsers))
		stops  = make([]context.CancelFunc, len(parsers))
		ctxs   = make([]context.Context, len(parsers))
	)

	for i, p := range parsers {
		ctxs[i], stops[i] = context.WithCancel(ctx)
		defer stops[i]()

		p.section.stopped = ctxs[i].Done()
	}

	stopAfter := func(i int) {
		for _, stop := range stops[i+1:] {
			stop()
		}
	}

	for i, p := range parsers {
		wg.Go(func() {
			defer func() {
				panics[i] = recover()
				if panics[i] != nil {
					stopAfter(i)
				}

				p.section.warmedUp(false)
			}()

			errs[i] = p.ParseToEnd(ctxs[i])

			var decodeErr *DecodeError
			if errors.As(errs[i], &decodeErr) && p.section.warmedUp(true) {
				errs[i] = nil // the section before takes over
			}

			if errs[i] != nil {
				stopAfter(i)
			}
		})
	}

	wg.Wait()

	for i := range parsers {
		if panics[i] != nil {
			panic(panics[i])
		}

		if errs[i] != nil {
			return errs[i]
		}
	}

	return nil
}

// section is the part of the demo a Parser of ParseSections() parses, nil for the whole demo.
type section struct {
	signonEnd    int64 // offset of the first frame after the demo's signon, which the section parses first; 0 for the first section
	signonFrames int   // number of frames of the signon
	catchUp      []catchUpMsg
	from         framePosition // the frame it parses after the signon and catch-up: the full packet of its warm-up
	start        int           // number of its first frame, the frames from from.frame are its warm-up
	end          int           // number of the frame after its last one, 0 for the end of the demo
	next         *section

	// The state of parsing it, see parseConcurrently() and takeOver():
	stopped   <-chan struct{} // done when the section stops
	started   chan struct{}   // closed once it's warmed up, or failed to
	takenOver bool            // whether the section before parses its frames, set before started is closed
	caughtUp  bool            // whether it caught up, see catchUp()
	closeOnce sync.Once
}

// warmedUp records that the section's warm-up is done, or that it failed and the section before takes over.
// Only the first call has an effect, it returns true.
func (s *section) warmedUp(takeOver bool) (first bool) {
	s.closeOnce.Do(func() {
		s.takenOver = takeOver
		close(s.started)

		first = true
	})

	return first
}

// stream returns the bytes of r that the section parses.
func (s *section) stream(r io.ReaderAt) io.Reader {
	frames := io.NewSectionReader(r, s.from.offset, math.MaxInt64-s.from.offset)

	if s.signonEnd == 0 {
		return frames
	}

	return io.MultiReader(io.NewSectionReader(r, 0, s.signonEnd), frames)
}

// catchUpMsg is a message of the frames before a section's warm-up that sets state its frames depend on
// (e.g. a string table). A section handles these before its warm-up, see Parser.catchUp().
type catchUpMsg struct {
	tick     ingameTickNumber
	priority int           // of the net-message, see pendingMessage.priority()
	msg      proto.Message // shared by the sections, which handle copies
}

// sectionWarmingUp is queued when a section's warm-up starts (true) and when it ends (false), see Parser.warmingUp.
type sectionWarmingUp bool

func (p *Parser) handleSectionWarmingUp(w sectionWarmingUp) {
	p.warmingUp = bool(w)

	if !w {
		p.section.warmedUp(false)
	}
}

// parseNext parses the next frame of the Parser's section of the demo, see ParseSections().
func (p *Parser) parseNext() (more bool, err error) {
	s := p.section
	if s == nil {
		return p.parseFrame()
	}

	if !s.caughtUp && s.signonFrames > 0 && p.readerFrame == s.signonFrames {
		p.catchUp()
	}

	for s.end > 0 && p.readerFrame == s.end {
		if !s.takeOver() {
			return false, nil
		}
	}

	return p.parseFrame()
}

// catchUp queues the section's catch-up messages, after the signon. The frames after are those of its warm-up.
func (p *Parser) catchUp() {
	s := p.section

	for _, m := range s.catchUp {
		p.queueMsg(m.tick)
		p.queueMsg(proto.Clone(m.msg))
	}

	p.queueMsg(s.from.tick)
	p.queueMsg(sectionWarmingUp(true))

	p.readerFrame = s.from.frame
	s.caughtUp = true
}

// takeOver waits until the next section is warmed up and returns whether this one parses its frames instead,
// because its warm-up failed.
func (s *section) takeOver() bool {
	n := s.next

	select {
	case <-n.started:
	case <-s.stopped:
		return false
	}

	if !n.takenOver {
		return false
	}

	s.next, s.end = n.next, n.end

	return true
}

// splitDemo splits the demo into up to n sections, see ParseSections().
func splitDemo(r io.ReaderAt, cfg config, n int) []*section {
	idx := indexDemo(r)
	sections := []*section{{started: make(chan struct{})}}
	sections[0].warmedUp(false) // the first one has no warm-up

	bounds := idx.boundaries(n)
	if len(bounds) == 0 {
		return sections
	}

	// scans[i] is the range of frames before bounds[i], the last one is the one after the last bound.
	scans := make([]rangeScan, len(bounds)+1)

	var wg sync.WaitGroup

	for i := range scans {
		from, to := framePosition{offset: idx.signonEnd, frame: idx.signonFrames}, int64(0)
		if i > 0 {
			from = bounds[i-1]
		}

		if i < len(bounds) {
			to = bounds[i].offset
		}

		wg.Go(func() { scans[i] = scanRange(r, cfg, from, to) })
	}

	wg.Wait()

	var catchUp []catchUpMsg // of the frames before the range

	for i, bound := range bounds {
		scan := scans[i]
		if scan.barrier {
			break
		}

		if scans[i+1].startsSection {
			s := &section{
				signonEnd:    idx.signonEnd,
				signonFrames: idx.signonFrames,
				from:         bound, // without a full packet to warm up from, its own one is its warm-up
				start:        bound.frame + 1,
				started:      make(chan struct{}),
			}

			before := len(scan.catchUp)
			if scan.lastFullPacket != nil {
				s.from, s.start, before = *scan.lastFullPacket, bound.frame, scan.catchUpBeforeLastFullPacket
			}

			s.catchUp = append(slices.Clip(catchUp), scan.catchUp[:before]...)

			last := sections[len(sections)-1]
			last.end, last.next = s.start, s

			sections = append(sections, s)
		}

		catchUp = append(catchUp, scan.catchUp...)
	}

	return sections
}

// demoIndex is what indexDemo() found.
type demoIndex struct {
	signonEnd    int64 // offset of the first frame after the signon (the first DEM_Packet or DEM_FullPacket)
	signonFrames int
	fullPackets  []framePosition // after the signon, the frames a section can start at
	end          int64           // offset after the last frame
}

type framePosition struct {
	offset int64
	frame  int
	tick   ingameTickNumber
}

// indexDemo finds the full packets of the demo, which sections start at.
// It only reads the frame headers like Parser.parseFrame(), and stops at what a section can't start after:
// an invalid frame (it's the last section's), a new schema, or the end of the demo.
func indexDemo(r io.ReaderAt) (idx demoIndex) {
	br := bufio.NewReaderSize(io.NewSectionReader(r, 0, math.MaxInt64), 1<<16)

	var stamp [16]byte // the file header, see Parser.parseHeader()

	_, err := io.ReadFull(br, stamp[:])
	if err != nil || string(stamp[:len(filestampS2)+1]) != filestampS2+"\x00" {
		return demoIndex{}
	}

	idx.end = int64(len(stamp))

	for frame := 0; ; frame++ {
		h, ok := readFrameHeader(br)
		if !ok || h.cmd == msg.EDemoCommands_DEM_Stop || checkFramePayloadSize(h.cmd, h.size) != nil {
			return idx
		}

		switch h.cmd { //nolint:exhaustive // the frames that matter for the boundaries
		case msg.EDemoCommands_DEM_FileHeader, msg.EDemoCommands_DEM_SendTables, msg.EDemoCommands_DEM_ClassInfo:
			if idx.signonEnd > 0 {
				return idx
			}

		case msg.EDemoCommands_DEM_Packet, msg.EDemoCommands_DEM_FullPacket:
			if idx.signonEnd == 0 {
				idx.signonEnd, idx.signonFrames = idx.end, frame
			}

			if h.cmd == msg.EDemoCommands_DEM_FullPacket {
				idx.fullPackets = append(idx.fullPackets, framePosition{offset: idx.end, frame: frame, tick: h.tick})
			}
		}

		n, _ := br.Discard(int(h.size))
		if n < int(h.size) {
			return idx // truncated
		}

		idx.end += int64(h.headerSize) + int64(h.size)
	}
}

// boundaries returns the full packets at which n sections of about the same size would start, except the first one.
// It may return fewer, if the full packets aren't close enough to where the sections would start.
func (idx demoIndex) boundaries(n int) []framePosition {
	if idx.signonFrames == 0 {
		return nil // nothing to parse before a section
	}

	size := idx.end - idx.signonEnd
	maxDistance := size / int64(2*n)

	var bounds []framePosition

	for i := 1; i < n; i++ {
		target := idx.signonEnd + size*int64(i)/int64(n)

		j, _ := slices.BinarySearchFunc(idx.fullPackets, target, func(fp framePosition, target int64) int {
			return cmp.Compare(fp.offset, target)
		})

		// the closest one
		if j == len(idx.fullPackets) || j > 0 && target-idx.fullPackets[j-1].offset < idx.fullPackets[j].offset-target {
			j--
		}

		if j < 0 {
			continue
		}

		fp := idx.fullPackets[j]

		if fp.offset-target > maxDistance || target-fp.offset > maxDistance ||
			len(bounds) > 0 && fp.offset <= bounds[len(bounds)-1].offset {
			continue
		}

		bounds = append(bounds, fp)
	}

	return bounds
}

// frameHead is the header of a frame, see Parser.parseFrame().
type frameHead struct {
	cmd        msg.EDemoCommands // without DEM_IsCompressed
	compressed bool
	tick       ingameTickNumber
	size       uint32
	headerSize int
}

// readFrameHeader reads a frame header like Parser.parseFrame(), ok is false if the demo ends within it.
func readFrameHeader(br *bufio.Reader) (h frameHead, ok bool) {
	cmd, ok := readVarInt32(br, &h.headerSize)
	if !ok {
		return h, false
	}

	tick, ok := readVarInt32(br, &h.headerSize)
	if !ok {
		return h, false
	}

	h.cmd = msg.EDemoCommands(cmd) & ^msg.EDemoCommands_DEM_IsCompressed
	h.compressed = msg.EDemoCommands(cmd)&msg.EDemoCommands_DEM_IsCompressed != 0

	if tick != math.MaxUint32 {
		h.tick = ingameTickNumber(int32(tick))
	}

	if h.cmd == msg.EDemoCommands_DEM_Stop {
		return h, true
	}

	h.size, ok = readVarInt32(br, &h.headerSize)

	return h, ok
}

// readVarInt32 reads a varint like bitread.BitReader.ReadVarInt32() and adds the bytes it read to n.
func readVarInt32(br *bufio.Reader, n *int) (uint32, bool) {
	const maxBytes = 5

	var res uint32

	for i := range maxBytes {
		b, err := br.ReadByte()
		if err != nil {
			return 0, false
		}

		*n++
		res |= uint32(b&0x7f) << (7 * i)

		if b&0x80 == 0 {
			break
		}
	}

	return res, true
}

// rangeScan is what scanRange() found in a range of frames.
type rangeScan struct {
	startsSection bool         // whether its first frame is a full packet that a section can start at
	catchUp       []catchUpMsg // the messages that the sections after the range catch up with, see Parser.catchUp()
	barrier       bool         // whether it has a frame or message that a section can't catch up with, so none starts after it

	lastFullPacket              *framePosition // the last one that can be decoded, which the section after the range warms up from
	catchUpBeforeLastFullPacket int            // the number of catchUp messages before it
}

// scanRange scans the frames from the one at from up to offset to (0 for the end of the demo), see rangeScan.
// The last range is only scanned for whether a section can start at it.
func scanRange(r io.ReaderAt, cfg config, from framePosition, to int64) (scan rangeScan) {
	size := to - from.offset
	if to == 0 {
		size = math.MaxInt64 - from.offset
	}

	br := bufio.NewReaderSize(io.NewSectionReader(r, from.offset, size), 1<<16)
	sp := newParserFromConfig(nil, cfg) // for its net-message types and decryption

	var payload, decoded []byte

	for pos := from; ; pos.frame++ {
		h, ok := readFrameHeader(br)
		if !ok || h.cmd == msg.EDemoCommands_DEM_Stop {
			return scan
		}

		payload = slices.Grow(payload[:0], int(h.size))[:h.size]

		_, err := io.ReadFull(br, payload)
		if err != nil {
			scan.barrier = true // truncated, it's the last section's

			return scan
		}

		data := payload

		if h.compressed {
			decoded, err = decodeSnappy(decoded, payload, framePayloadLimit(h.cmd))
			data = decoded
		}

		msgs, broken := sp.catchUpMsgs(h, data, err)

		switch {
		case h.cmd == msg.EDemoCommands_DEM_FullPacket && !broken:
			fp := pos
			fp.tick = h.tick
			scan.lastFullPacket, scan.catchUpBeforeLastFullPacket = &fp, len(scan.catchUp)

		case broken && h.cmd != msg.EDemoCommands_DEM_FullPacket:
			scan.barrier = true // it can't be decoded, the error is the last section's

			return scan
		}

		if pos.frame == from.frame {
			scan.startsSection = h.cmd == msg.EDemoCommands_DEM_FullPacket && !broken

			if to == 0 {
				return scan
			}
		}

		scan.catchUp = append(scan.catchUp, msgs...)
		pos.offset += int64(h.headerSize) + int64(h.size)
	}
}

// catchUpMsgs returns the catch-up messages of a frame with the given (decompressed) payload,
// see catchUpMsg. err is the one of decompressing the payload.
// broken is set if the frame can't be decoded, like by Parser.decodeFrame(), or a section can't catch up with it.
func (p *Parser) catchUpMsgs(h frameHead, data []byte, err error) (msgs []catchUpMsg, broken bool) {
	if err != nil {
		return nil, true
	}

	switch h.cmd { //nolint:exhaustive // the frames with catch-up messages
	case msg.EDemoCommands_DEM_Packet, msg.EDemoCommands_DEM_SignonPacket:
		m := new(msg.CDemoPacket)
		if proto.Unmarshal(data, m) != nil {
			return nil, true
		}

		return p.netMessagesCatchUp(h.tick, m.GetData(), false)

	case msg.EDemoCommands_DEM_FullPacket:
		m := new(msg.CDemoFullPacket)
		if proto.Unmarshal(data, m) != nil {
			return nil, true
		}

		msgs, broken = p.netMessagesCatchUp(h.tick, m.GetPacket().GetData(), true)
		if broken || m.StringTable == nil {
			return msgs, broken
		}

		return append([]catchUpMsg{{tick: h.tick, msg: m.StringTable}}, msgs...), false

	case msg.EDemoCommands_DEM_StringTables:
		m := new(msg.CDemoStringTables)
		if proto.Unmarshal(data, m) != nil {
			return nil, true
		}

		return []catchUpMsg{{tick: h.tick, msg: m}}, false
	}

	return nil, false
}

// netMessagesCatchUp returns the catch-up messages of a packet's net-messages, in the order they're handled
// (see Parser.decodeDemoPacket()). broken is set if a section can't catch up with one (e.g. a new game-event list),
// or if one can't be decoded. Only the messages of a full packet are all checked for that, like by Parser.decodeDemoPacket().
func (p *Parser) netMessagesCatchUp(tick ingameTickNumber, data []byte, fullPacket bool) (msgs []catchUpMsg, broken bool) {
	defer func() {
		// The bit reader panics when reading past the end of its underlying reader.
		// Recovering everything is fine here: r only reads the in-memory packet and no user code is called.
		if recover() != nil {
			msgs, broken = nil, true
		}
	}()

	r := bitread.NewSmallBitReader(bytes.NewReader(data))

	defer poolBitReader(r)

	buf := getMsgBuf(len(data))
	defer putMsgBuf(buf)

	totalBits := uint64(len(data)) << 3

	for uint64(r.ActualPosition())+7 < totalBits {
		t, size, err := readNetMsgHeader(r, totalBits)
		if err != nil {
			return nil, true
		}

		*buf = (*buf)[:0]
		r.ReadBytesInto(buf, int(size))

		catchUp, barrier := catchUpType(t)
		encrypted := t == int32(msg.SVC_Messages_svc_EncryptedData) && p.decryptionKey != nil
		msgCreator := msgCreatorForType(t)

		switch {
		case barrier:
			return nil, true

		case msgCreator == nil || t == int32(msg.SVC_Messages_svc_UserCmds) || !catchUp && !encrypted && !fullPacket:
			continue
		}

		m := msgCreator()
		if proto.Unmarshal(*buf, m) != nil {
			return nil, true
		}

		if encrypted {
			if inner, _, ok := p.decryptedNetMessage(m.(*msg.CSVCMsg_EncryptedData)); ok { //nolint:forcetypeassert // see encrypted
				catchUp, barrier = catchUpType(inner)
			}

			if barrier {
				return nil, true
			}
		}

		if catchUp {
			msgs = append(msgs, catchUpMsg{tick: tick, priority: (&pendingMessage{t: t}).priority(), msg: m})
		}
	}

	slices.SortStableFunc(msgs, func(a, b catchUpMsg) int { return cmp.Compare(a.priority, b.priority) })

	return msgs, false
}

// catchUpType reports whether sections catch up with net-messages of type t (see catchUpMsg), or can't (barrier).
func catchUpType(t int32) (catchUp, barrier bool) {
	switch t {
	case int32(msg.SVC_Messages_svc_CreateStringTable), int32(msg.SVC_Messages_svc_UpdateStringTable),
		int32(msg.NET_Messages_net_SetConVar):
		return true, false

	case int32(msg.SVC_Messages_svc_ServerInfo), int32(msg.EBaseGameEvents_GE_Source1LegacyGameEventList):
		return false, true
	}

	return false, false
}
