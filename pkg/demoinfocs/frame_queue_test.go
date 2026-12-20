package demoinfocs

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func queueTestFrame(q *frameQueue, tick int) {
	b := q.begin()
	b.msgs = append(b.msgs, tick)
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

	for _, bufferSize := range []int{0, 1, 100, 1 << 20} {
		var ticks, msgs []int

		batches := map[*frameBatch]struct{}{}

		q := startedFrameQueue(bufferSize, func(b *frameBatch) {
			batches[b] = struct{}{}

			for _, f := range b.frames {
				ticks = append(ticks, int(f.tick))
			}

			for _, m := range b.msgs {
				msgs = append(msgs, m.(int))
			}
		})

		for tick := range frames {
			queueTestFrame(q, tick)
		}

		q.sync()

		require.Len(t, ticks, frames)

		for tick := range frames {
			require.Equal(t, tick, ticks[tick])
			require.Equal(t, tick, msgs[tick])
		}

		if bufferSize <= 100 {
			assert.LessOrEqual(t, len(batches), bufferSize+2)
		}

		q.close()
		q.close()
	}
}

// The parsing goroutine waits once the buffer is full: there are never more objects than that in the queue
// and being handled (but for one frame each). With a size of 0 only the frame after the handled one is queued.
func TestFrameQueue_Bounded(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ bufferSize, want int }{
		{0, 2},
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
