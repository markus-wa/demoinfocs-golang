package demoinfocs

import (
	"bytes"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func queueTestFrame(q *frameQueue, tick int) {
	b := q.begin()
	b.msgs = append(b.msgs, queuedMsg{msg: tick})
	b.endFrame(ingameTickNumber(tick), true)
	q.publish()
}

func startedFrameQueue(bufferSize int, handle func(*frameBatch)) *frameQueue {
	q := newFrameQueue(bufferSize, handle)
	q.start()

	return q
}

// Before start(), each published frame is handled right away, on the publishing goroutine, and its batch is reused.
func TestFrameQueue_NotStarted(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var ticks []int

		q := newFrameQueue(1000, func(b *frameBatch) {
			for _, f := range b.frames {
				ticks = append(ticks, int(f.tick))
			}
		})

		for tick := range 3 {
			queueTestFrame(q, tick)
			assert.Equal(t, tick+1, len(ticks), "handled before publish() returns")
		}

		assert.Len(t, q.free, 1, "one batch, reused")

		q.sync()
		q.close()
	})
}

// The frames are handled in order, none are lost, and batches are reused.
func TestFrameQueue_Order(t *testing.T) {
	t.Parallel()

	const frames = 10000

	for _, tc := range []struct {
		bufferSize int
		prepare    bool
	}{{0, false}, {1, false}, {100, false}, {1 << 20, false}, {2, true}, {100, true}, {1 << 20, true}} {
		var ticks, msgs, prepared []int

		batches := map[*frameBatch]struct{}{}

		q := startedFrameQueue(tc.bufferSize, func(b *frameBatch) {
			batches[b] = struct{}{}

			for _, f := range b.frames {
				ticks = append(ticks, int(f.tick))
			}

			for _, m := range b.msgs {
				msgs = append(msgs, m.msg.(int))
			}
		})

		if tc.prepare {
			q.startPreparing(func(b *frameBatch) bool {
				for _, m := range b.msgs {
					prepared = append(prepared, m.msg.(int))
				}

				return len(prepared)%3 != 0
			})
		}

		for tick := range frames {
			queueTestFrame(q, tick)
		}

		q.sync()

		require.Len(t, ticks, frames)

		for tick := range frames {
			require.Equal(t, tick, ticks[tick])
			require.Equal(t, tick, msgs[tick])
		}

		if tc.prepare {
			require.Equal(t, msgs, prepared)
		}

		if tc.bufferSize <= 100 {
			assert.LessOrEqual(t, len(batches), tc.bufferSize+2)
		}

		q.close()
		q.close()
	}
}

// The parsing goroutine waits once the buffer is full: there are never more objects than that in the queue
// and being handled (but for one frame each). With a size of 0 nothing is queued while a frame is being handled.
func TestFrameQueue_Bounded(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ bufferSize, want int }{
		{0, 1},
		{60, 2 * 11}, // a frame with one message has 3 objects
	} {
		synctest.Test(t, func(t *testing.T) {
			blocked := make(chan struct{})
			queued := 0

			q := startedFrameQueue(tc.bufferSize, func(*frameBatch) { <-blocked })

			go func() {
				for tick := range 1000 {
					queueTestFrame(q, tick)

					queued++
				}
			}()

			synctest.Wait()
			assert.LessOrEqual(t, queued, tc.want)

			close(blocked)
			synctest.Wait()
			assert.Equal(t, 1000, queued)

			q.close()
		})
	}
}

// A frame is handled as soon as it's queued if there's nothing else to do, e.g. for live broadcasts.
func TestFrameQueue_HandledRightAway(t *testing.T) {
	t.Parallel()

	handled := make(chan int)

	q := startedFrameQueue(1000, func(b *frameBatch) { handled <- len(b.frames) })
	defer q.close()

	for tick := range 10 {
		queueTestFrame(q, tick)
		assert.Equal(t, 1, <-handled)
	}
}

// The bytes of encoded messages count as well, and batches keep them apart until they're reset.
func TestFrameQueue_BoundedBytes(t *testing.T) {
	t.Parallel()

	const msgSize = 100 << 10

	synctest.Test(t, func(t *testing.T) {
		blocked := make(chan struct{})
		queued, handled := 0, 0

		q := startedFrameQueue(1000, func(b *frameBatch) {
			<-blocked

			for _, m := range b.msgs {
				assert.Equal(t, bytes.Repeat([]byte{byte(handled)}, msgSize), m.encoded)

				handled++
			}
		})

		go func() {
			for tick := range 200 {
				b := q.begin()

				encoded := b.alloc(msgSize)
				for i := range encoded {
					encoded[i] = byte(tick)
				}

				b.msgs = append(b.msgs, queuedMsg{encoded: encoded})
				b.endFrame(ingameTickNumber(tick), true)
				q.publish()

				queued++
			}
		}()

		synctest.Wait()
		assert.Less(t, queued, 20)

		close(blocked)
		synctest.Wait()
		assert.Equal(t, 200, handled)

		q.close()
	})
}

// All messages of a batch count, also if they don't fit into one arena.
func TestFrameBatch_SizeOfAllMessages(t *testing.T) {
	t.Parallel()

	const msgSize = 2 * maxArena

	b := new(frameBatch)

	for n := range 10 {
		assert.GreaterOrEqual(t, b.size(), n*msgSize>>10)

		b.alloc(msgSize)
		b.alloc(1) // in a new arena
		assert.True(t, b.full())
	}

	b.reset()
	assert.LessOrEqual(t, b.size(), maxArena>>10)
	assert.False(t, b.full())
}

// Only a few batches are prepared ahead of the handled one. After prepare returned false for a batch,
// the next one is prepared once that one was handled.
func TestFrameQueue_PrepareBounded(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		goOn bool
		want int // prepared batches while the first one is being handled
	}{
		{true, 1 + maxReadyBatches + 1},
		{false, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			var (
				blocked                   = make(chan struct{})
				prepared, handled, frames atomic.Int64
			)

			q := startedFrameQueue(1<<20, func(b *frameBatch) {
				<-blocked
				handled.Add(1)
				frames.Add(int64(len(b.frames)))
			})
			q.startPreparing(func(*frameBatch) bool {
				if !tc.goOn {
					assert.Equal(t, prepared.Load(), handled.Load())
				}

				prepared.Add(1)

				return tc.goOn
			})

			queueTestFrame(q, 0)
			synctest.Wait()

			for tick := range 10 * maxBatchFrames {
				queueTestFrame(q, tick)
			}

			synctest.Wait()
			assert.EqualValues(t, tc.want, prepared.Load())

			close(blocked)
			q.close() // also waits for the batches that weren't prepared yet
			assert.Equal(t, prepared.Load(), handled.Load())
			assert.EqualValues(t, 1+10*maxBatchFrames, frames.Load())
		})
	}
}

// With a buffer size of 0 the next frame is only read once the one before it was handled.
func TestFrameQueue_Sequential(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	q := newFrameQueue(0, func(*frameBatch) {
		entered <- struct{}{}
		<-release
	})
	q.start()

	q.begin().endFrame(0, false)
	q.publish()
	<-entered

	began := make(chan struct{})

	go func() {
		q.begin().endFrame(0, false)
		close(began)
	}()

	select {
	case <-began:
		t.Error("read ahead while a frame was being handled")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	<-began
	q.publish()
	q.close()
}
