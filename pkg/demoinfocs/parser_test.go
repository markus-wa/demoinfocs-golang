package demoinfocs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	dp "github.com/markus-wa/godispatch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/dispatch"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
)

func TestParser_CurrentFrame(t *testing.T) {
	var p Parser
	p.currentFrame.Store(1)

	assert.Equal(t, 1, p.CurrentFrame())
}

func TestParser_ServerClasses_BeforeParsing(t *testing.T) {
	p := NewParser(bytes.NewReader(make([]byte, 1024)))

	assert.NotPanics(t, func() {
		assert.Nil(t, p.ServerClasses().All())
		assert.Nil(t, p.ServerClasses().FindByName("x"))
	})
}

func TestParser_GameState(t *testing.T) {
	gs := new(GameState)
	assert.Equal(t, gs, (&Parser{gameState: gs}).GameState())
}

func TestParser_CurrentTime(t *testing.T) {
	p := &Parser{
		tickInterval: 2,
		gameState:    &GameState{ingameTick: 3},
	}

	assert.Equal(t, 6*time.Second, p.CurrentTime())
}

func TestParser_CurrentTime_Exact(t *testing.T) {
	p := &Parser{
		tickInterval: 0.015625,
		gameState:    &GameState{ingameTick: 64*60*60 + 1},
	}

	assert.Equal(t, time.Hour+15625*time.Microsecond, p.CurrentTime())
}

func TestParser_TickRate(t *testing.T) {
	assert.Equal(t, float64(5), math.Round((&Parser{tickInterval: 0.2}).TickRate()))
}

func TestParser_TickRate_FallbackToHeader(t *testing.T) {
	p := &Parser{
		header: &header{
			PlaybackTime:  time.Second,
			PlaybackTicks: 5,
		},
	}

	assert.Equal(t, float64(5), p.TickRate())
}

func TestParser_TickTime(t *testing.T) {
	assert.Equal(t, 15625*time.Microsecond, (&Parser{tickInterval: 0.015625}).TickTime())
	// the float32 closest to 0.2 is 0.20000000298
	assert.Equal(t, 200*time.Millisecond+2*time.Nanosecond, (&Parser{tickInterval: 0.2}).TickTime())
}

func TestParser_TickTime_FallbackToHeader(t *testing.T) {
	p := &Parser{
		header: &header{
			PlaybackTime:  time.Second,
			PlaybackTicks: 5,
		},
	}

	assert.Equal(t, time.Duration(200)*time.Millisecond, p.TickTime())
}

func TestParser_Progress_NoHeader(t *testing.T) {
	assert.Zero(t, new(Parser).Progress())
	assert.Zero(t, (&Parser{header: &header{}}).Progress())
}

func finishParsingWith(t *testing.T, r any) (err error) {
	t.Helper()

	p := NewParser(bytes.NewReader(nil))

	return p.finishParsing(r, nil, true, func() {})
}

func TestFinishParsing_EndOfDemo(t *testing.T) {
	assert.NoError(t, finishParsingWith(t, nil))

	for _, r := range []any{io.EOF, io.ErrUnexpectedEOF} {
		err := finishParsingWith(t, r)
		assert.ErrorIs(t, err, ErrUnexpectedEndOfDemo)
		assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
		assert.EqualError(t, err, "unexpected EOF: "+ErrUnexpectedEndOfDemo.Error())
	}
}

func TestFinishParsing_DecodeError(t *testing.T) {
	cause := errors.New("test")

	err := finishParsingWith(t, cause)
	assert.ErrorIs(t, err, ErrDecodeFailed)
	assert.ErrorIs(t, err, cause)
	assert.NotErrorIs(t, err, ErrUnexpectedEndOfDemo)

	var de *DecodeError
	assert.ErrorAs(t, err, &de)
	assert.Zero(t, de.Frame)
	assert.Nil(t, de.Stack)

	// a wrapped EOF (e.g. of a nested reader) isn't the end of the demo
	assert.ErrorIs(t, finishParsingWith(t, fmt.Errorf("nested: %w", io.EOF)), ErrDecodeFailed)
}

func TestFinishParsing_ReadError(t *testing.T) {
	err := finishParsingWith(t, &panics.ReadError{Err: io.ErrClosedPipe})
	assert.ErrorIs(t, err, io.ErrClosedPipe)
	assert.NotErrorIs(t, err, ErrDecodeFailed)
	assert.EqualError(t, err, "reading demo: "+io.ErrClosedPipe.Error())
}

type consumerCodePanicMock struct {
	value any
}

func (ucp consumerCodePanicMock) String() string {
	return fmt.Sprint(ucp.value)
}

func (ucp consumerCodePanicMock) Value() any {
	return ucp.value
}

func TestFinishParsing_ConsumerCodePanic(t *testing.T) {
	defer func() {
		pe, ok := recover().(*PanicError)
		if assert.True(t, ok, "expected *PanicError") {
			assert.Equal(t, 1, pe.Value)
		}
	}()

	_ = finishParsingWith(t, consumerCodePanicMock{value: 1})

	assert.Fail(t, "expected panic")
}

func TestParser_SetError(t *testing.T) {
	err := errors.New("test")

	p := new(Parser)
	p.setError(err)

	assert.Same(t, err, errorOf(&p.abort))
}

func TestParser_SetError_Multiple(t *testing.T) {
	err := errors.New("test")

	p := new(Parser)
	p.setError(err)
	p.setError(errors.New("second error"))

	assert.Same(t, err, errorOf(&p.abort))
}

// queueGoroutines counts the goroutines of p's message queue (other tests' parsers may run concurrently).
func queueGoroutines(p *Parser) int {
	buf := make([]byte, 1<<22)
	buf = buf[:runtime.Stack(buf, true)]

	return bytes.Count(buf, fmt.Appendf(nil, "(*Dispatcher).dispatchQueue(%p", p.msgDispatcher))
}

// ParseNextFrame() handles its frame on the calling goroutine, so a caller can stop calling it at any frame (no Close()).
func TestParseNextFrame_NoGoroutine(t *testing.T) {
	t.Parallel()

	if _, err := os.Stat(s2DemPathInternal); err != nil {
		t.Skip("demo not available")
	}

	f, err := os.Open(s2DemPathInternal)
	require.NoError(t, err)

	defer f.Close()

	p := NewParser(f)

	for range 100 {
		more, err := p.ParseNextFrame()
		require.NoError(t, err)
		require.True(t, more)
		require.Zero(t, queueGoroutines(p))
	}
}

// ParseToEnd() ends its goroutines before it returns, also when it's cancelled.
func TestParseToEnd_NoGoroutineAfterwards(t *testing.T) {
	t.Parallel()

	p := NewParser(bytes.NewReader(handmadeDemo(fileHeaderFrame(t), stopFrame())))

	require.NoError(t, p.ParseToEnd(t.Context()))
	assert.Zero(t, queueGoroutines(p))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	p = NewParser(bytes.NewReader(handmadeDemo(fileHeaderFrame(t), stopFrame())))

	more, err := p.ParseNextFrame()
	require.NoError(t, err)
	require.True(t, more)

	require.ErrorIs(t, p.ParseToEnd(ctx), context.Canceled)
	assert.Zero(t, queueGoroutines(p))
}

// TestParser_SetError_UnregistersHandlers ensures that recording a fatal error
// stops further handler work, so queued backlog messages are not delivered to
// user-registered handlers anymore.
func TestParser_SetError_UnregistersHandlers(t *testing.T) {
	p := new(Parser)

	p.msgDispatcher = new(dp.Dispatcher)
	p.eventDispatcher = new(dispatch.Dispatcher)
	p.abort.onStop = p.unregisterAllHandlers

	var msgCalls int32
	p.msgDispatcher.RegisterHandler(func(any) {
		atomic.AddInt32(&msgCalls, 1)
	})

	var eventCalls int32
	p.eventDispatcher.RegisterHandler(func(any) {
		atomic.AddInt32(&eventCalls, 1)
	})

	p.setError(errors.New("fatal"))

	q := make(chan any, 1)
	p.msgDispatcher.AddQueues(q)
	p.msgDispatcher.Dispatch("msg backlog")
	p.msgDispatcher.SyncAllQueues()

	p.eventDispatcher.Dispatch("event backlog")

	assert.Zero(t, atomic.LoadInt32(&msgCalls))
	assert.Zero(t, atomic.LoadInt32(&eventCalls))
}

type DevNullReader struct {
}

func (DevNullReader) Read(p []byte) (n int, err error) {
	return len(p), nil
}

func newParser() *Parser {
	p := NewParser(new(DevNullReader))
	p.header = &header{}

	return p
}
