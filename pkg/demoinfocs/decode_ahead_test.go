package demoinfocs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func readS2Demo(t *testing.T) []byte {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping test")
	}

	demo, err := os.ReadFile("../../test/cs-demos/s2/s2.dem")
	require.NoError(t, err)

	return demo
}

// However parsing ends, it leaves no goroutine behind: synctest.Test() fails if there's one.
func TestParseToEnd_LeavesNoGoroutine(t *testing.T) {
	t.Parallel()

	demo := readS2Demo(t)
	errStop := errors.New("stop")

	const lastFrame = 2000

	onLastFrame := func(p *Parser, f func()) {
		p.On(func(events.FrameDone) {
			if p.CurrentFrame() == lastFrame {
				f()
			}
		})
	}

	for name, parse := range map[string]func(t *testing.T, p *Parser){
		"cancel": func(t *testing.T, p *Parser) {
			ctx, cancel := context.WithCancelCause(t.Context())
			onLastFrame(p, func() { cancel(errStop) })

			assert.ErrorIs(t, p.ParseToEnd(ctx), errStop)
			assert.Equal(t, lastFrame, p.CurrentFrame())
		},
		"handler panic": func(t *testing.T, p *Parser) {
			onLastFrame(p, func() { panic(errStop) })

			assert.Panics(t, func() { _ = p.ParseToEnd(t.Context()) })
		},
		"truncated": func(t *testing.T, p *Parser) {
			assert.ErrorIs(t, p.ParseToEnd(t.Context()), ErrUnexpectedEndOfDemo)
		},
		"not parsed to the end": func(t *testing.T, p *Parser) {
			for range 100 {
				_, err := p.ParseNextFrame()
				assert.NoError(t, err)
			}
		},
		"ParseNextFrame, then cancel ParseToEnd": func(t *testing.T, p *Parser) {
			_, err := p.ParseNextFrame()
			assert.NoError(t, err)

			ctx, cancel := context.WithCancelCause(t.Context())
			onLastFrame(p, func() { cancel(errStop) })

			assert.ErrorIs(t, p.ParseToEnd(ctx), errStop)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				p := NewParser(bytes.NewReader(demo[:len(demo)/10]))

				parse(t, p)
			})
		})
	}
}

// Entities are only decoded on another goroutine by ParseToEnd(), with a queue. The result is the same,
// also with user handlers that change the messages: they get them after the parser has applied them.
func TestDecodeAhead_SameResult(t *testing.T) {
	t.Parallel()

	demo := readS2Demo(t)
	demo = demo[:len(demo)/4]

	type result struct {
		frames  int
		updates int
		states  map[int]string
	}

	parse := func(t *testing.T, wantAhead bool, opts []Option, before func(p *Parser), toEnd func(p *Parser) error) (res result) {
		t.Helper()

		p := NewParser(bytes.NewReader(demo), opts...)

		before(p)

		decodedAhead := false

		p.OnNetMessage(func(*msg.CNETMsg_Tick) {
			decodedAhead = decodedAhead || p.batch.decodedAhead > 0
		})
		p.On(func(events.FrameDone) { res.frames++ })
		p.On(func(events.DataTablesParsed) {
			for _, sc := range p.ServerClasses().All() {
				sc.OnEntityCreated(func(e *st.Entity) {
					e.OnUpdateFinished(func() { res.updates++ })
				})
			}
		})

		require.ErrorIs(t, toEnd(p), ErrUnexpectedEndOfDemo)
		assert.Equal(t, wantAhead, decodedAhead)

		res.states = map[int]string{}
		for id, e := range p.GameState().Entities() {
			res.states[id] = e.String()
		}

		return res
	}

	nothing := func(*Parser) {}
	parseToEnd := func(p *Parser) error { return p.ParseToEnd(t.Context()) }

	want := parse(t, true, nil, nothing, parseToEnd)
	require.Greater(t, want.frames, 1000)
	require.NotEmpty(t, want.states)

	for name, f := range map[string]func(t *testing.T) result{
		"sequential": func(t *testing.T) result {
			return parse(t, false, []Option{WithMsgQueueBufferSize(0)}, nothing, parseToEnd)
		},
		"ParseNextFrame": func(t *testing.T) result {
			return parse(t, false, nil, nothing, func(p *Parser) error {
				for {
					if more, err := p.ParseNextFrame(); err != nil || !more {
						return err
					}
				}
			})
		},
		"ParseNextFrame first": func(t *testing.T) result {
			return parse(t, true, nil, nothing, func(p *Parser) error {
				for range 100 {
					_, err := p.ParseNextFrame()
					require.NoError(t, err)
				}

				return parseToEnd(p)
			})
		},
		"handler that changes the message": func(t *testing.T) result {
			return parse(t, true, nil, func(p *Parser) {
				p.OnNetMessage(scramblePacketEntities())
			}, parseToEnd)
		},
		"handler of all messages, registered while parsing": func(t *testing.T) result {
			return parse(t, true, nil, func(p *Parser) {
				p.On(func(events.DataTablesParsed) {
					scramble := scramblePacketEntities()

					p.OnNetMessage(func(m proto.Message) {
						if m, ok := m.(*msg.CSVCMsg_PacketEntities); ok {
							scramble(m)
						}
					})
				})
			}, parseToEnd)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, f(t))
		})
	}
}

// scramblePacketEntities returns a handler that changes the messages in place, also the ones it got before,
// while the entities of later messages are being decoded.
func scramblePacketEntities() func(*msg.CSVCMsg_PacketEntities) {
	var previous *msg.CSVCMsg_PacketEntities

	return func(m *msg.CSVCMsg_PacketEntities) {
		for _, m := range []*msg.CSVCMsg_PacketEntities{previous, m} {
			for i := range m.GetEntityData() {
				m.EntityData[i] = 0xff
			}

			if m != nil {
				m.UpdatedEntries, m.LegacyIsDelta, m.HasPvsVisBitsDeprecated = proto.Int32(1000), proto.Bool(false), proto.Uint32(1)
			}
		}

		previous = m
	}
}

// decodeAhead stops at messages that change what decoding depends on, and before decoding a lot.
func TestDecodeAhead_Stops(t *testing.T) {
	t.Parallel()

	message := func(size int) *msg.CSVCMsg_PacketEntities {
		return &msg.CSVCMsg_PacketEntities{EntityData: make([]byte, size), LegacyIsDelta: proto.Bool(true)}
	}

	entities := func(size int) *packetEntities {
		e := new(packetEntities)
		e.msg.EntityData, e.msg.LegacyIsDelta = make([]byte, size), proto.Bool(true)

		return e
	}

	updateTable := func(id int32) *msg.CSVCMsg_UpdateStringTable {
		return &msg.CSVCMsg_UpdateStringTable{TableId: proto.Int32(id)}
	}

	for name, tc := range map[string]struct {
		msgs    []any
		opts    []Option
		stopped bool
		failed  bool // applying entities failed before
		decoded int
		goOn    bool
	}{
		"nothing to stop at": {msgs: []any{entities(1), &msg.CNETMsg_Tick{}, message(1)}, decoded: 2, goOn: true},
		"baselines":          {msgs: []any{entities(1), updateTable(0), entities(1)}, decoded: 1},
		"other string table": {msgs: []any{entities(1), updateTable(1), entities(1)}, decoded: 2, goOn: true},
		"unknown table":      {msgs: []any{entities(1), updateTable(2), entities(1)}, decoded: 2, goOn: true},
		"invalid table":      {msgs: []any{entities(1), updateTable(-1), entities(1)}, decoded: 2, goOn: true},
		"schema":             {msgs: []any{&msg.CDemoSendTables{}, entities(1)}},
		"size":               {msgs: []any{entities(maxDecodedAhead), entities(1), entities(1)}, decoded: 1},
		"parsing stopped":    {msgs: []any{entities(1)}, stopped: true, goOn: true},
		"applying failed":    {msgs: []any{entities(1)}, failed: true, goOn: true},
		"encrypted":          {msgs: []any{entities(1), &msg.CSVCMsg_EncryptedData{}, entities(1)}, decoded: 2, goOn: true},
		"encrypted with key": {
			msgs:    []any{entities(1), &msg.CSVCMsg_EncryptedData{}, entities(1)},
			opts:    []Option{WithNetMessageDecryptionKey(testDecryptionKey)},
			decoded: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := NewParser(bytes.NewReader(nil), tc.opts...)

			p.abort.stopped.Store(tc.stopped)
			p.decodeAheadStopped = tc.failed
			p.stringTables = []*msg.CSVCMsg_CreateStringTable{
				{Name: proto.String(stNameInstanceBaseline)},
				{Name: proto.String(stNameUserInfo)},
			}

			b := new(frameBatch)
			for _, m := range tc.msgs {
				b.msgs = append(b.msgs, queuedMsg{msg: m})
			}

			assert.Equal(t, tc.goOn, p.decodeAhead(b))
			assert.Equal(t, tc.decoded, b.decodedAhead)
		})
	}
}
