package demoinfocs

import (
	"slices"
	"sync"
)

// queuedFrame is a frame of the demo whose net-messages are in frameBatch.msgs.
type queuedFrame struct {
	tick    ingameTickNumber
	endMsg  int  // index after its last message, the first one is the endMsg of the frame before
	counted bool // whether the frame ends with FrameDone, see Parser.queueFrame()
}

// frameBatch holds consecutive frames.
type frameBatch struct {
	frames []queuedFrame
	msgs   []queuedMsg // net-messages and the parser's own messages, e.g. queuedParserWarn

	// Memory of the encoded messages, reused once all frames were handled.
	arena       []byte
	fullArenas  int // bytes of the previous arenas, which messages still use
	entities    []*packetEntities
	numEntities int // how many of entities are in use
	userCmds    []*queuedUserCmds
	numUserCmds int // how many of userCmds are in use

	decoded      any // the decoded CSVCMsg_PacketEntities, see stbridge.Parser.DecodePacketEntities()
	decodedAhead int // number of the next CSVCMsg_PacketEntities to handle that are decoded already
}

const (
	minArena = 64 << 10

	// maxArena is the largest arena that's reused. Batches with a larger one aren't added to.
	maxArena = 1 << 20
)

// maxBatchFrames is the number of frames after which the parsing goroutine starts a new batch.
const maxBatchFrames = 64

// size is the number of objects in the batch: the messages, and the tick and end of each frame.
// Each KB of the arenas counts as one more, as the queue's size is meant to limit its memory.
func (b *frameBatch) size() int {
	return len(b.msgs) + 2*len(b.frames) + (b.fullArenas+cap(b.arena))>>10
}

// endFrame adds a frame with the messages added since the last one.
func (b *frameBatch) endFrame(tick ingameTickNumber, counted bool) {
	b.frames = append(b.frames, queuedFrame{tick: tick, endMsg: len(b.msgs), counted: counted})
}

// dropFrame removes the messages added since the last frame.
func (b *frameBatch) dropFrame() {
	end := 0
	if len(b.frames) > 0 {
		end = b.frames[len(b.frames)-1].endMsg
	}

	clear(b.msgs[end:])
	b.msgs = b.msgs[:end]
}

// full reports whether later frames should be added to another batch.
func (b *frameBatch) full() bool {
	return len(b.frames) >= maxBatchFrames || b.fullArenas+len(b.arena) >= maxArena/2
}

// alloc returns n bytes that can be used until the batch was handled.
func (b *frameBatch) alloc(n int) []byte {
	if cap(b.arena)-len(b.arena) < n {
		b.fullArenas += cap(b.arena)
		b.arena = make([]byte, 0, max(n, minArena, min(2*cap(b.arena), maxArena)))
	}

	start := len(b.arena)
	b.arena = b.arena[:start+n]

	return b.arena[start : start+n : start+n]
}

// allocEntities returns a packetEntities that can be used until the batch was handled.
func (b *frameBatch) allocEntities() *packetEntities {
	if b.numEntities == len(b.entities) {
		b.entities = append(b.entities, new(packetEntities))
	}

	b.numEntities++

	return b.entities[b.numEntities-1]
}

// allocUserCmds returns empty queuedUserCmds that can be used until the batch was handled.
func (b *frameBatch) allocUserCmds() *queuedUserCmds {
	if b.numUserCmds == len(b.userCmds) {
		b.userCmds = append(b.userCmds, new(queuedUserCmds))
	}

	b.numUserCmds++

	return b.userCmds[b.numUserCmds-1]
}

func (b *frameBatch) reset() {
	clear(b.msgs)

	b.msgs = b.msgs[:0]
	b.frames = b.frames[:0]
	b.numEntities = 0

	for i, queued := range b.userCmds[:b.numUserCmds] {
		if cap(queued.buttons) > maxPooledUserCmds {
			b.userCmds[i] = new(queuedUserCmds)

			continue
		}

		clear(queued.encoded) // the arenas
		clear(queued.errs)
		queued.buttons, queued.encoded, queued.errs = queued.buttons[:0], queued.encoded[:0], queued.errs[:0]
	}

	b.numUserCmds = 0

	if cap(b.arena) > maxArena {
		b.arena = nil
	}

	b.arena = b.arena[:0]
	b.fullArenas = 0

	b.decoded = nil
	b.decodedAhead = 0
}

// maxReadyBatches is the number of prepared batches that may wait for the message-handling goroutine,
// it bounds the memory for what prepare adds to them.
const maxReadyBatches = 2

// frameQueue hands frames from the parsing goroutine to the message-handling goroutine, once start() started it.
// Until then (in ParseNextFrame()), publish() handles each batch on the parsing goroutine, which is then
// the message-handling goroutine too, as the rest of the package calls the goroutine that runs the handlers.
//
// The message-handling goroutine takes everything that's queued at once, so the goroutines rarely wait for each other
// and a frame that's queued while it has nothing to do is handled right away. Handled batches are reused.
//
// After startPreparing(), the batches pass through the preparing goroutine in between.
type frameQueue struct {
	limit  int // size at which the parsing goroutine waits: half of the buffer size, the other half is being handled
	handle func(*frameBatch)
	done   chan struct{} // closed when the message-handling goroutine ends

	mu sync.Mutex
	// Signaled when the goroutine can go on, not for other changes: waking one up costs more than handling a small frame.
	wakeParsing, wakePreparing, wakeHandling sync.Cond

	queued   []*frameBatch
	ready    []*frameBatch // the prepared ones
	size     int           // of the batches that the message-handling goroutine hasn't taken yet
	current  *frameBatch   // written by the parsing goroutine between begin() and publish()
	free     []*frameBatch
	handling bool
	started  bool // whether the message-handling goroutine exists, see start()
	closed   bool

	prepares  bool // whether the preparing goroutine exists
	preparing bool // whether it has a batch
	stopped   bool // whether the last call of prepare returned false
}

// newFrameQueue returns a queue that calls handle for each batch.
func newFrameQueue(bufferSize int, handle func(*frameBatch)) *frameQueue {
	q := &frameQueue{
		limit:  bufferSize / 2,
		handle: handle,
		done:   make(chan struct{}),
	}
	q.wakeParsing.L, q.wakePreparing.L, q.wakeHandling.L = &q.mu, &q.mu, &q.mu

	return q
}

// start starts the message-handling goroutine, which handles the published batches until close() is called.
func (q *frameQueue) start() {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.started = true

	go q.run()
}

// begin returns the batch to add frames to, they're queued by publish().
// It waits while the queue is full, with a limit of 0 also while a frame is being handled.
func (q *frameQueue) begin() *frameBatch {
	q.mu.Lock()
	defer q.mu.Unlock()

	for (q.size > q.limit || q.limit == 0 && q.handling) && !q.closed {
		q.wakeParsing.Wait()
	}

	last := len(q.queued) - 1

	switch {
	case last >= 0 && !q.queued[last].full():
		// No other goroutine has taken it yet.
		q.current = q.queued[last]
		q.queued = q.queued[:last]
		q.size -= q.current.size()

	case len(q.free) > 0:
		q.current = q.free[len(q.free)-1]
		q.free = q.free[:len(q.free)-1]

	default:
		q.current = new(frameBatch)
	}

	return q.current
}

// publish queues the frames added to the batch returned by begin(), or handles them before start().
func (q *frameQueue) publish() {
	if !q.started {
		b := q.current
		q.current = nil

		q.handle(b)
		b.reset()

		q.free = append(q.free, b)

		return
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.queued = append(q.queued, q.current)
	q.size += q.current.size()
	q.current = nil

	if q.prepares {
		q.signalPreparing()
	} else {
		q.wakeHandling.Signal()
	}
}

// startPreparing starts the preparing goroutine, which calls prepare for each batch before it's handled.
// If prepare returns false, it isn't called for the next batch before this one was handled.
//
// All queued frames must have been handled, see sync().
func (q *frameQueue) startPreparing(prepare func(*frameBatch) (goOn bool)) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.prepares = true

	go q.runPreparing(prepare)
}

func (q *frameQueue) runPreparing(prepare func(*frameBatch) (goOn bool)) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for {
		for !q.canPrepare() {
			if q.closed && len(q.queued) == 0 {
				q.prepares = false
				q.wakeHandling.Signal()

				return
			}

			q.wakePreparing.Wait()
		}

		b := q.queued[0]
		q.queued = slices.Delete(q.queued, 0, 1)
		q.preparing = true

		q.mu.Unlock()

		goOn := prepare(b)

		q.mu.Lock()

		q.preparing = false
		q.stopped = !goOn
		q.ready = append(q.ready, b)
		q.wakeHandling.Signal()
	}
}

// canPrepare reports whether there's a batch for the preparing goroutine,
// and it doesn't have to wait for the message-handling goroutine.
func (q *frameQueue) canPrepare() bool {
	if q.stopped && (len(q.ready) > 0 || q.handling) {
		return false
	}

	return len(q.queued) > 0 && len(q.ready) <= maxReadyBatches
}

func (q *frameQueue) signalPreparing() {
	if q.canPrepare() {
		q.wakePreparing.Signal()
	}
}

// run handles the queued batches in order.
func (q *frameQueue) run() {
	defer close(q.done)

	var taken []*frameBatch

	for {
		taken = q.next(taken)
		if len(taken) == 0 {
			return
		}

		for _, b := range taken {
			q.handle(b)
		}
	}
}

// next takes back the handled batches and returns the ones that can be handled.
// It waits until there are some, none are returned once the queue is closed.
func (q *frameQueue) next(handled []*frameBatch) []*frameBatch {
	for _, b := range handled {
		b.reset()
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.free = append(q.free, handled...)
	q.handling = false

	clear(handled)

	for {
		from := &q.ready
		if len(q.ready) == 0 && !q.prepares {
			from = &q.queued
		}

		taken := *from
		if len(taken) == 0 && (!q.closed || q.prepares) {
			q.wakeParsing.Signal() // for sync()
			q.signalPreparing()
			q.wakeHandling.Wait()

			continue
		}

		*from = handled[:0]
		q.handling = len(taken) > 0

		for _, b := range taken {
			q.size -= b.size()
		}

		// Not as soon as the size is below the limit, so the parsing goroutine can add several batches until it waits again.
		if q.size <= q.limit/2 {
			q.wakeParsing.Signal()
		}

		q.signalPreparing()

		return taken
	}
}

// sync waits until all queued frames are handled.
func (q *frameQueue) sync() {
	if q == nil {
		return
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	for (len(q.queued) > 0 || q.preparing || len(q.ready) > 0 || q.handling) && !q.closed {
		q.wakeParsing.Wait()
	}
}

// close ends the goroutines once all queued frames are handled, and waits for that.
func (q *frameQueue) close() {
	if q == nil {
		return
	}

	q.mu.Lock()
	q.closed = true
	started := q.started
	q.wakeParsing.Signal()
	q.wakePreparing.Signal()
	q.wakeHandling.Signal()
	q.mu.Unlock()

	if started {
		<-q.done
	}
}
