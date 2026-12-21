package demoinfocs

import (
	"bufio"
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
If it returns an error, ParseSections returns it without parsing.

Each frame of the demo belongs to exactly one section, so their events (e.g. events.Kill and events.FrameDone)
are dispatched once. Within a section, all handlers run sequentially and in the order of the demo, like with ParseToEnd(),
but the handlers of different sections run concurrently. CurrentFrame() and GameState().IngameTick() are those of the demo,
so the results of the sections can be merged by frame or tick. The first frame of a section is a full packet, which has
the tick of the frame before it, the previous section's last frame: for that tick, the full packet's state is the last one.

The first section starts at the start of the demo. Each other one starts like a demo whose recording started at its full packet:
  - Before its first frame, it handles the demo's signon frames and the net-messages that set what the frames before it
    depend on: their string tables and ConVars. So in each section, the events and net-messages of these are dispatched
    again, e.g. events.DataTablesParsed, events.PlayerInfo and events.ConVarsUpdated (without events.FrameDone).
  - Its first frame creates all entities that the full packet contains, with the events the Parser dispatches for them
    and the handlers of their creation. These events only build the section's state, they repeat earlier ones
    (e.g. events.PlayerConnect, or events.GrenadeProjectileThrow for a grenade in the air):
    the events of a section's first frame aren't in the demo, except events.FrameDone.
  - GameState() is the section's. What the Parser derives from the events and entities of earlier frames,
    not from the current entities, starts empty: e.g. who is planting or defusing the bomb, and grenades thrown before.
  - Sections don't start after a frame or net-message that they can't catch up with (e.g. a new schema),
    or at a full packet that can't be decoded (it's skipped by the section before, see ParseToEnd()).

Errors: if a section fails, the sections after it are stopped, and the error of the earliest section that failed
is returned (like ParseToEnd() returns the one of the earliest frame). The errors are those of ParseToEnd(), e.g. ErrUnexpectedEndOfDemo or a *DecodeError: if a demo is truncated,
the last section returns ErrUnexpectedEndOfDemo after handling everything up to there.
The limits on decoding corrupt data apply per section, like for a demo that starts at the section.
If ctx is done, all sections stop and context.Cause(ctx) is returned.
If a handler panics, all sections stop and ParseSections panics with its *PanicError on the calling goroutine.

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
		p.currentFrame.Store(int64(s.start))

		err := configure(p)
		if err != nil {
			return fmt.Errorf("failed to configure parser: %w", err)
		}

		parsers[i] = p
	}

	return parseConcurrently(ctx, parsers)
}

// errSectionStopped stops the sections after one that failed, see parseConcurrently().
var errSectionStopped = errors.New("an earlier section failed")

// parseConcurrently parses the sections of ParseSections(), see there for the errors and panics.
func parseConcurrently(ctx context.Context, parsers []*Parser) error {
	var (
		wg     sync.WaitGroup
		errs   = make([]error, len(parsers))
		panics = make([]any, len(parsers))
		stops  = make([]context.CancelCauseFunc, len(parsers))
		ctxs   = make([]context.Context, len(parsers))
	)

	for i := range parsers {
		ctxs[i], stops[i] = context.WithCancelCause(ctx)
		defer stops[i](nil)
	}

	stopFrom := func(first int) {
		for _, stop := range stops[first:] {
			stop(errSectionStopped)
		}
	}

	for i, p := range parsers {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					panics[i] = r

					stopFrom(0)
				}
			}()

			errs[i] = p.ParseToEnd(ctxs[i])
			if errs[i] != nil {
				stopFrom(i + 1)
			}
		})
	}

	wg.Wait()

	for _, r := range panics {
		if r != nil {
			panic(r)
		}
	}

	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}

// section is the part of the demo a Parser of ParseSections() parses. The zero value is the whole demo.
type section struct {
	signon       int64 // bytes of the demo's signon that the section parses first, 0 for the first section
	signonFrames int
	offset       int64 // of its first frame after the signon
	start        int   // number of that frame, see Parser.endFrame()
	endOffset    int64 // offset after its last frame, 0 for the end of the demo
	end          int   // number of the frame after its last one, 0 for the end of the demo
	catchUp      []catchUpMsg
}

// stream returns the bytes of r that the section parses.
func (s section) stream(r io.ReaderAt) io.Reader {
	end := s.endOffset
	if end == 0 {
		end = math.MaxInt64
	}

	frames := io.NewSectionReader(r, s.offset, end-s.offset)

	if s.signon == 0 {
		return frames
	}

	return io.MultiReader(io.NewSectionReader(r, 0, s.signon), frames)
}

// catchUpMsg is a message of the frames before a section that sets state the section depends on (e.g. a string table).
// A section handles these before its first frame, see Parser.catchUp().
type catchUpMsg struct {
	tick     ingameTickNumber
	priority int           // of the net-message, see messagePriority()
	msg      proto.Message // shared by the sections, which handle copies
}

// parseNext parses the next frame of the Parser's section of the demo, see ParseSections().
func (p *Parser) parseNext() (more bool, err error) {
	s := &p.section

	if s.end > 0 && p.readerFrame == s.end {
		return false, nil
	}

	if s.signonFrames > 0 && p.readerFrame == s.signonFrames {
		p.catchUp()
	}

	return p.parseFrame()
}

// catchUp queues the section's catch-up messages, after the signon. The frames after are those of the section.
func (p *Parser) catchUp() {
	for _, m := range p.section.catchUp {
		p.queueFrame(m.tick, false, proto.Clone(m.msg))
	}

	p.readerFrame = p.section.start
}

// splitDemo splits the demo into up to n sections, see ParseSections().
func splitDemo(r io.ReaderAt, cfg config, n int) []section {
	idx := indexDemo(r)

	bounds := idx.boundaries(n)
	if len(bounds) == 0 {
		return []section{{}}
	}

	// scans[i] is the range of frames before bounds[i], the last one is the one after the last bound.
	scans := make([]rangeScan, len(bounds)+1)

	var wg sync.WaitGroup

	for i := range scans {
		from, to := idx.signon, int64(0)
		if i > 0 {
			from = bounds[i-1].offset
		}

		if i < len(bounds) {
			to = bounds[i].offset
		}

		wg.Go(func() { scans[i] = scanRange(r, cfg, from, to) })
	}

	wg.Wait()

	sections := []section{{}}

	var catchUp []catchUpMsg

	for i, bound := range bounds {
		if scans[i].barrier {
			break
		}

		catchUp = append(catchUp[:len(catchUp):len(catchUp)], scans[i].catchUp...) // the sections before keep theirs

		if !scans[i+1].startsSection {
			continue // the frames are the previous section's
		}

		last := &sections[len(sections)-1]
		last.endOffset, last.end = bound.offset, bound.frame

		sections = append(sections, section{
			signon:       idx.signon,
			signonFrames: idx.signonFrames,
			offset:       bound.offset,
			start:        bound.frame,
			catchUp:      catchUp,
		})
	}

	return sections
}

// demoIndex is what indexDemo() found.
type demoIndex struct {
	signon       int64 // offset of the first frame after the signon (the first DEM_Packet or DEM_FullPacket)
	signonFrames int
	fullPackets  []framePosition // after the signon, the frames a section can start at
	end          int64           // offset after the last frame
}

type framePosition struct {
	offset int64
	frame  int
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
			if idx.signon > 0 {
				return idx
			}

		case msg.EDemoCommands_DEM_Packet, msg.EDemoCommands_DEM_FullPacket:
			if idx.signon == 0 {
				idx.signon, idx.signonFrames = idx.end, frame
			}

			if h.cmd == msg.EDemoCommands_DEM_FullPacket {
				idx.fullPackets = append(idx.fullPackets, framePosition{offset: idx.end, frame: frame})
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

	size := idx.end - idx.signon
	maxDistance := size / int64(2*n)

	var bounds []framePosition

	for i := 1; i < n; i++ {
		target := idx.signon + size*int64(i)/int64(n)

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

		if abs(fp.offset-target) > maxDistance || len(bounds) > 0 && fp.offset <= bounds[len(bounds)-1].offset {
			continue
		}

		bounds = append(bounds, fp)
	}

	return bounds
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}

	return n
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
}

// scanRange scans the frames from offset from up to offset to (0 for the end of the demo), see rangeScan.
// The last range is only scanned for whether a section can start at it.
func scanRange(r io.ReaderAt, cfg config, from, to int64) (scan rangeScan) {
	size := to - from
	if to == 0 {
		size = math.MaxInt64 - from
	}

	br := bufio.NewReaderSize(io.NewSectionReader(r, from, size), 1<<16)
	sp := newParserFromConfig(nil, cfg) // for its net-message types and decryption

	var payload, decoded []byte

	for frame := 0; ; frame++ {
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
		case frame == 0 && h.cmd == msg.EDemoCommands_DEM_FullPacket:
			scan.startsSection = !broken

			if to == 0 {
				return scan
			}

		case broken && h.cmd != msg.EDemoCommands_DEM_FullPacket:
			scan.barrier = true // it can't be decoded, the error is the last section's

			return scan
		}

		scan.catchUp = append(scan.catchUp, msgs...)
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
		data, err = demoPacketData(data)
		if err != nil {
			return nil, true
		}

		return p.netMessagesCatchUp(h.tick, data, false)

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
// (see Parser.queueNetMessages()). broken is set if a section can't catch up with one (e.g. a new game-event list),
// or if one can't be decoded. Only the messages of a full packet are all checked for that, like by Parser.queueNetMessage().
func (p *Parser) netMessagesCatchUp(tick ingameTickNumber, data []byte, fullPacket bool) (msgs []catchUpMsg, broken bool) {
	for r := (netMsgReader{data: data}); r.more(); {
		t, size, err := r.readHeader()
		if err != nil {
			return nil, true
		}

		catchUp, barrier := catchUpType(t)
		encrypted := t == int32(msg.SVC_Messages_svc_EncryptedData) && p.decryptionKey != nil
		typ := p.netMsgType(t)

		switch {
		case barrier:
			return nil, true

		case typ == nil || t == int32(msg.SVC_Messages_svc_UserCmds) || !catchUp && !encrypted && !fullPacket:
			r.skip(size)

			continue
		}

		buf := make([]byte, size)
		r.read(buf)

		if !catchUp && !encrypted && validMessage(buf, typ.descriptor) {
			continue
		}

		m, err := typ.decode(buf)
		if err != nil {
			return nil, true
		}

		if encrypted {
			catchUp, barrier = p.encryptedCatchUpType(m.(*msg.CSVCMsg_EncryptedData)) //nolint:forcetypeassert // see encrypted
			if barrier {
				return nil, true
			}
		}

		if catchUp {
			msgs = append(msgs, catchUpMsg{tick: tick, priority: messagePriority(t), msg: m})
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

// encryptedCatchUpType is catchUpType() for the net-message that m contains, see Parser.handleEncryptedData().
func (p *Parser) encryptedCatchUpType(m *msg.CSVCMsg_EncryptedData) (catchUp, barrier bool) {
	t, _, ok := p.decryptedNetMessage(m)
	if !ok {
		return false, false
	}

	return catchUpType(t)
}
