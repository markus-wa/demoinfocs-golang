package demoinfocs

import (
	"bytes"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func queueTestFrame(q *frameQueue, tick int) {
	b := q.begin()
	b.msgs = append(b.msgs, queuedMsg{msg: tick})
	b.endFrame(ingameTickNumber(tick), true)
	q.publish()
}

// The frames are handled in order, none are lost, and batches are reused.
func TestFrameQueue_Order(t *testing.T) {
	t.Parallel()

	const frames = 10000

	for _, bufferSize := range []int{0, 1, 100, 1 << 20} {
		var ticks, msgs []int

		batches := map[*frameBatch]struct{}{}

		q := newFrameQueue(bufferSize, func(b *frameBatch) {
			batches[b] = struct{}{}

			for _, f := range b.frames {
				ticks = append(ticks, int(f.tick))
			}

			for _, m := range b.msgs {
				msgs = append(msgs, m.msg.(int))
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

			q := newFrameQueue(tc.bufferSize, func(*frameBatch) { <-blocked })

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

	q := newFrameQueue(1000, func(b *frameBatch) { handled <- len(b.frames) })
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

		q := newFrameQueue(1000, func(b *frameBatch) {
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
