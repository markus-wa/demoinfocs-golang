package demoinfocs

import (
	"google.golang.org/protobuf/proto"
)

// Option configures a Parser, see the With* functions.
//
// Options are applied in order on top of the defaults, so the last one wins if an option is passed more than once.
//
// CSTV broadcast settings (timeout, HTTP client) aren't parser options: pass them to broadcast.NewReader()
// and give the *broadcast.Reader to NewParser().
//
// Example:
//
//	p := demoinfocs.NewParser(f,
//		demoinfocs.WithMsgQueueBufferSize(0), // parse sequentially
//		demoinfocs.WithUserCmdParsing(demoinfocs.UserCmdParsingFull),
//		demoinfocs.WithNetMessageDecryptionKey(key),
//	)
//	defer p.Close()
//
//	err := p.ParseToEnd(ctx)
type Option func(*config)

// config is the configuration of a Parser, see the With* functions for the documentation of the fields.
type config struct {
	MsgQueueBufferSize              int
	AdditionalNetMessageCreators    map[int]NetMessageCreator
	IgnoreErrBombsiteIndexNotFound  bool
	NetMessageDecryptionKey         []byte
	DisableMimicSource1Events       bool
	Source2FallbackGameEventListBin []byte
	IgnorePacketEntitiesPanic       bool
	Format                          demoFormat
	UserCmdParsing                  UserCmdParsingMode
	EagerVelocityTracking           bool
}

// newConfig returns the default configuration with opts applied in order.
func newConfig(opts []Option) config {
	cfg := config{
		MsgQueueBufferSize: -1,
		UserCmdParsing:     UserCmdParsingButtonsOnly,
	}

	for _, opt := range opts {
		opt(&cfg)
	}

	return cfg
}

// demoFormat is the format of the demo stream (".dem" file or live CSTV broadcast).
// It's not configurable: NewParser() derives it from the reader type (*broadcast.Reader or not).
type demoFormat byte

const (
	demoFormatFile demoFormat = iota
	demoFormatCSTVBroadcast
)

// NetMessageCreator creates additional net-messages to be dispatched to net-message handlers.
//
// See also: WithAdditionalNetMessageCreators() & Parser.OnNetMessage()
type NetMessageCreator func() proto.Message

// UserCmdParsingMode controls how CSVCMsg_UserCommands messages are handled, see WithUserCmdParsing().
type UserCmdParsingMode uint8

const (
	// UserCmdParsingButtonsOnly tracks buttonstate1 for PlayerButtonsStateUpdate events.
	// It is the default.
	UserCmdParsingButtonsOnly UserCmdParsingMode = iota
	// UserCmdParsingFull reconstructs and dispatches complete UserCmd events.
	UserCmdParsingFull
	// UserCmdParsingDisabled skips user-command parsing and preserves legacy properties.
	// The CSVCMsg_UserCommands of demo packets aren't decoded, so OnNetMessage handlers don't receive them.
	UserCmdParsingDisabled
	// UserCmdParsingNetMessagesOnly is UserCmdParsingDisabled, except that the CSVCMsg_UserCommands of demo packets
	// are decoded and dispatched to OnNetMessage handlers.
	UserCmdParsingNetMessagesOnly
)

// reconstructsUserCmds reports whether the mode decodes the commands of CSVCMsg_UserCommands.
func (m UserCmdParsingMode) reconstructsUserCmds() bool {
	return m == UserCmdParsingButtonsOnly || m == UserCmdParsingFull
}

// WithMsgQueueBufferSize sets the size of the internal net-message queue.
// For large demos, fast i/o and slow CPUs higher numbers are suggested and vice versa.
// The buffer size can easily be in the hundred-thousands to low millions for the best performance.
// A negative value (the default) makes the Parser automatically decide the buffer size when parsing the header,
// based on the number of ticks in the demo (number of ticks = buffer size).
// Zero enforces sequential parsing.
func WithMsgQueueBufferSize(size int) Option {
	return func(c *config) {
		c.MsgQueueBufferSize = size
	}
}

// WithAdditionalNetMessageCreators maps net-message-IDs to creators (instantiators).
// The creators should return a new instance of the correct protobuf-message type (from the msg package).
// Interesting net-message-IDs can easily be discovered with the build-tag 'debugdemoinfocs'; when looking for 'UnhandledMessage'.
// Check out parsing.go of this package to see which net-messages are already being parsed by default.
// This is a beta feature and may be changed or replaced without notice.
func WithAdditionalNetMessageCreators(creators map[int]NetMessageCreator) Option {
	return func(c *config) {
		c.AdditionalNetMessageCreators = creators
	}
}

// WithIgnoreErrBombsiteIndexNotFound tells the parser to not return an error when a bombsite-index from a game-event is not found in the demo.
// See https://github.com/markus-wa/demoinfocs-golang/issues/314
func WithIgnoreErrBombsiteIndexNotFound(ignore bool) Option {
	return func(c *config) {
		c.IgnoreErrBombsiteIndexNotFound = ignore
	}
}

// WithNetMessageDecryptionKey tells the parser how to decrypt certain encrypted net-messages (e.g. chat messages in Valve matchmaking demos).
// See MatchInfoDecryptionKey() on how to retrieve the key from `match730_*.dem.info` files.
func WithNetMessageDecryptionKey(key []byte) Option {
	return func(c *config) {
		c.NetMessageDecryptionKey = key
	}
}

// WithDisableMimicSource1Events tells the parser to not mimic Source 1 game events for Source 2 demos.
// Unfortunately Source 2 demos *may* not contain Source 1 game events, that's why the parser will try to mimic them.
// Mimicking is enabled by default.
func WithDisableMimicSource1Events(disable bool) Option {
	return func(c *config) {
		c.DisableMimicSource1Events = disable
	}
}

// WithSource2FallbackGameEventListBin sets a fallback game event list protobuf message for Source 2 demos.
// It's used when the game event list is not found in the demo file.
// This can happen due to a CS2 bug with sv_hibernate_when_empty.
func WithSource2FallbackGameEventListBin(bin []byte) Option {
	return func(c *config) {
		c.Source2FallbackGameEventListBin = bin
	}
}

// WithIgnorePacketEntitiesPanic tells the parser to skip PacketEntities net-messages that can't be decoded
// instead of failing with a DecodeError.
// This is required as a workaround for some POV demos that seem to contain rare PacketEntities parsing issues.
// The skipped messages are reported as ParserWarn events (WarnTypePacketEntitiesPanic) with the DecodeError in Err.
// Panics of handlers (e.g. entity callbacks) aren't ignored, see PanicError.
func WithIgnorePacketEntitiesPanic(ignore bool) Option {
	return func(c *config) {
		c.IgnorePacketEntitiesPanic = ignore
	}
}

// WithUserCmdParsing controls CSVCMsg_UserCommands parsing.
// It defaults to UserCmdParsingButtonsOnly.
func WithUserCmdParsing(mode UserCmdParsingMode) Option {
	return func(c *config) {
		c.UserCmdParsing = mode
	}
}

// WithEagerVelocityTracking makes the parser record every player's position from the start on demos that
// don't network the player velocity (recorded before the CS2 "AnimGraph 2" update, network protocol
// < 14089).
//
// On those demos Player.Velocity() derives the velocity from position deltas for everybody but the
// recording player of POV demos, whose velocity is networked. Without this option, positions are only
// recorded for players Player.Velocity() has been called for, starting with that call (calls return a
// zero vector until the entity snapshot after it has been applied), and a ParserWarn
// (WarnTypeVelocityTrackingStartedLazily) is dispatched once. With it, the velocity is available for every
// player once their second entity snapshot has been applied, at the cost of recording positions for all
// players.
// It has no effect (and no cost) on newer demos, where the velocity is networked. Disabled by default.
func WithEagerVelocityTracking(eager bool) Option {
	return func(c *config) {
		c.EagerVelocityTracking = eager
	}
}
