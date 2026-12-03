package demoinfocs

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/broadcast"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

func TestNewConfig_Defaults(t *testing.T) {
	// same values as the former v5 DefaultParserConfig
	assert.Equal(t, config{
		MsgQueueBufferSize: -1,
		UserCmdParsing:     UserCmdParsingButtonsOnly,
	}, newConfig(nil))

	// the zero values are the defaults
	var zero config
	assert.Equal(t, UserCmdParsingButtonsOnly, zero.UserCmdParsing)
	assert.Equal(t, demoFormatFile, zero.Format)
}

func TestOptions(t *testing.T) {
	creators := map[int]NetMessageCreator{
		4: func() proto.Message { return new(msg.CNETMsg_Tick) },
	}

	cfg := newConfig([]Option{
		WithMsgQueueBufferSize(0),
		WithAdditionalNetMessageCreators(creators),
		WithIgnoreErrBombsiteIndexNotFound(true),
		WithNetMessageDecryptionKey([]byte("key")),
		WithDisableMimicSource1Events(true),
		WithSource2FallbackGameEventListBin([]byte("bin")),
		WithIgnorePacketEntitiesPanic(true),
		WithUserCmdParsing(UserCmdParsingFull),
		WithEagerVelocityTracking(true),
	})

	assert.Equal(t, 0, cfg.MsgQueueBufferSize)
	assert.Len(t, cfg.AdditionalNetMessageCreators, 1)
	assert.True(t, cfg.IgnoreErrBombsiteIndexNotFound)
	assert.Equal(t, []byte("key"), cfg.NetMessageDecryptionKey)
	assert.True(t, cfg.DisableMimicSource1Events)
	assert.Equal(t, []byte("bin"), cfg.Source2FallbackGameEventListBin)
	assert.True(t, cfg.IgnorePacketEntitiesPanic)
	assert.Equal(t, demoFormatFile, cfg.Format)
	assert.Equal(t, UserCmdParsingFull, cfg.UserCmdParsing)
	assert.True(t, cfg.EagerVelocityTracking)
}

func TestOptions_LastOneWins(t *testing.T) {
	cfg := newConfig([]Option{
		WithEagerVelocityTracking(true),
		WithEagerVelocityTracking(false),
		WithMsgQueueBufferSize(100),
	})

	assert.False(t, cfg.EagerVelocityTracking)
	assert.Equal(t, 100, cfg.MsgQueueBufferSize)
	assert.Equal(t, UserCmdParsingButtonsOnly, cfg.UserCmdParsing, "options that aren't passed keep their default")
}

func TestNewParser_AppliesOptions(t *testing.T) {
	p := NewParser(bytes.NewReader(make([]byte, 1024)),
		WithMsgQueueBufferSize(0),
		WithEagerVelocityTracking(true),
		WithNetMessageDecryptionKey([]byte("key")),
	)
	defer p.Close()

	assert.NotNil(t, p.msgQueue, "sequential parsing should init the queue right away")
	assert.True(t, p.eagerVelocityTracking)
	assert.Equal(t, []byte("key"), p.decryptionKey)
	assert.Equal(t, demoFormatFile, p.config.Format)
}

// newBroadcastReader returns a *broadcast.Reader for a broadcast whose start fragment only contains zero bytes.
// In the CSTV frame format that's a DEM_Stop frame (command 0, tick 0) followed by padding,
// in the .dem format it's an invalid filestamp.
func newBroadcastReader(t *testing.T) *broadcast.Reader {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sync":
			_, _ = io.WriteString(w, `{"fragment": 2, "signup_fragment": 1}`)
		case "/1/start":
			// enough data for the parser's reads so it doesn't wait for delta fragments
			_, _ = w.Write(make([]byte, 4096))
		case "/2/full":
			// empty: everything the parser needs is in the start fragment
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	r, err := broadcast.NewReader(t.Context(), srv.URL)
	require.NoError(t, err)

	return r
}

func TestNewParser_DetectsBroadcastReader(t *testing.T) {
	p := NewParser(newBroadcastReader(t))
	defer p.Close()

	assert.Equal(t, demoFormatCSTVBroadcast, p.config.Format)

	// the CSTV path doesn't read a PBDEMS2 filestamp and parses the DEM_Stop frame
	err := p.ParseToEnd(t.Context())
	require.NoError(t, err)
	assert.Equal(t, filestampS2, p.header.Filestamp)
}

func TestNewParser_WrappedBroadcastReaderIsNotDetected(t *testing.T) {
	// the same bytes through a wrapper are read as a .dem file
	p := NewParser(bufio.NewReader(newBroadcastReader(t)))
	defer p.Close()

	assert.Equal(t, demoFormatFile, p.config.Format)

	err := p.ParseToEnd(t.Context())
	assert.ErrorIs(t, err, ErrInvalidFileType)
}
