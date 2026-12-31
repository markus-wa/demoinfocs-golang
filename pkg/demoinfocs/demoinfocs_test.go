package demoinfocs_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

const (
	testDataPath = "../../test"
	csDemosPath  = testDataPath + "/cs-demos"
	demSetPathS2 = csDemosPath + "/s2"
	s2DemPath    = demSetPathS2 + "/s2.dem"
	s2POVDemPath = demSetPathS2 + "/pov.dem"

	// s2DMDemPath is a CS2 deathmatch demo. Unlike the rest of the s2 set,
	// its game rules use the CCSGameModeRules_Deathmatch polymorphic pointer
	// type, which has fields of its own — the only way to exercise the
	// polymorphic type's sub-fields end to end.
	s2DMDemPath = demSetPathS2 + "/deathmatch_sv.dem"

	// s2BotTakeOverDemPath is a CS2 demo with 14 bot take-overs (5eplay, nuke), from bot_takeover.7z.
	s2BotTakeOverDemPath = demSetPathS2 + "/bot_takeover.dem"
)

var concurrentDemos = flag.Int("concurrentdemos", 2, "The `number` of current demos")

var update = flag.Bool("update", false, "update .golden files")

//nolint:cyclop
func TestDemoInfoCs(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	f, err := os.Open(s2DemPath)
	assertions := assert.New(t)
	assertions.NoError(err, "error opening demo %q", s2DemPath)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f, demoinfocs.WithMsgQueueBufferSize(1000))

	var actual bytes.Buffer
	p.On(func(e any) {
		fmt.Fprintln(&actual, describeEvent(e))
	})

	t.Log("Registering handlers")
	gs := p.GameState()
	p.On(func(e events.RoundEnd) {
		var (
			winner, loser *cs.TeamState
			winnerSide    string
		)

		switch e.Winner { //nolint:exhaustive
		case cs.TeamTerrorists:
			winner = gs.TeamTerrorists()
			loser = gs.TeamCounterTerrorists()
			winnerSide = "T"
		case cs.TeamCounterTerrorists:
			winner = gs.TeamCounterTerrorists()
			loser = gs.TeamTerrorists()
			winnerSide = "CT"
		default:
			// Probably match medic or something similar
			t.Log("Round finished: No winner (tie)")

			return
		}

		winnerClan := winner.ClanName()
		winnerID := winner.ID()
		winnerFlag := winner.Flag()
		ingameTime := p.CurrentTime()
		progressPercent := p.Progress() * 100
		ingameTick := gs.IngameTick()
		currentFrame := p.CurrentFrame()

		// Score + 1 for winner because it hasn't actually been updated yet
		t.Logf("Round finished: score=%d:%d ; winnerSide=%s ; clanName=%q ; teamId=%d ; teamFlag=%s ; ingameTime=%s ; progress=%.1f%% ; tick=%d ; frame=%d\n", winner.Score()+1, loser.Score(), winnerSide, winnerClan, winnerID, winnerFlag, ingameTime, progressPercent, ingameTick, currentFrame)
		if winnerID == 0 || ingameTime == 0 || ingameTick == 0 || currentFrame == 0 {
			t.Error("Unexprected default value, check output of last round")
		}
	})

	// bomb planting checks
	p.On(func(begin events.BombPlantBegin) {
		assertions.True(begin.Player.IsPlanting(), "Player started planting but IsPlanting is false")
	})
	p.On(func(abort events.BombPlantAborted) {
		assertions.False(abort.Player.IsPlanting(), "Player aborted planting but IsPlanting is true")
	})
	// the C4 is only removed after the planted C4 is created (BombPlanted), checked at the end of the frame
	var planter *cs.Player

	p.On(func(planted events.BombPlanted) {
		planter = planted.Player
	})
	p.On(func(events.FrameDone) {
		if planter != nil {
			assertions.False(planter.IsPlanting(), "Player finished planting but IsPlanting is true")

			planter = nil
		}
	})

	// airborne checks
	// we don't check RoundStart or RoundFreezetimeEnd since players may spawn airborne
	p.On(func(plantBegin events.BombPlantBegin) {
		assertions.False(plantBegin.Player.IsAirborne(), "Player can't be airborne during plant")
	})

	// reload checks - IsReloading() is only set a tick after WeaponReload (which this demo doesn't have anyway)
	reloadingSamples := 0

	p.On(func(events.FrameDone) {
		for _, pl := range gs.Participants().Playing() {
			if pl.IsReloading() {
				reloadingSamples++
			}
		}
	})

	p.On(func(start events.RoundFreezetimeEnd) {
		for _, pl := range p.GameState().Participants().All() {
			assertions.False(pl.IsReloading(), "Player can't be reloading at the start of the round")
		}
	})

	// PlayerFlashed checks
	p.On(func(flashed events.PlayerFlashed) {
		if flashed.Projectile.Thrower() != flashed.Attacker {
			t.Errorf("PlayerFlashed projectile.Thrower() != Attacker. tick=%d, owner=%s, attacker=%s\n", p.GameState().IngameTick(), flashed.Projectile.Thrower(), flashed.Attacker)
		}
	})

	// Check some things at match start
	p.On(func(events.MatchStart) {
		participants := gs.Participants()
		all := participants.All()
		players := participants.Playing()

		// We know the default demo has spectators
		assertions.False(len(all) <= len(players), "expected more participants than players (spectators)")

		// the default demo has 10 players (5 Ts + 5 CTs) at match start (this doesn't have to be the case for all demos)
		assertions.Len(players, 10, "expected 10 players")
		assertions.Len(participants.TeamMembers(cs.TeamTerrorists), 5, "expected 5 terrorists")
		assertions.Len(participants.TeamMembers(cs.TeamCounterTerrorists), 5, "expected 5 CTs")
	})

	// Regression test for grenade projectiles not being deleted at the end of the round (issue #42)
	p.On(func(start events.RoundStart) {
		assertions.Len(p.GameState().GrenadeProjectiles(), 0, "expected 0 GrenadeProjectiles at the start of the round")
		assertions.Len(p.GameState().Infernos(), 0, "expected 0 Infernos at the start of the round")

		roundTime, err := p.GameState().Rules().RoundTime()
		assertions.NoError(err, "GameRules.RoundTime() returned an error")
		assertions.Equal(time.Duration(start.TimeLimit)*time.Second, roundTime, "GameRules.RoundTime() doesn't match RoundStart.TimeLimit")
	})

	// Net-message stuff
	var unregisterNetTick func()
	unregisterNetTick = p.OnNetMessage(func(tick *msg.CNETMsg_Tick) {
		t.Log("Net-message tick handled, unregistering - tick:", tick.Tick)
		unregisterNetTick()
	})

	ts := time.Now()

	frameByFrameCount := 1000
	t.Logf("Parsing frame by frame (%d frames)\n", frameByFrameCount)

	for i := 0; i < frameByFrameCount; i++ {
		ok, err := p.ParseNextFrame()
		assertions.NoError(err, "error occurred in ParseNextFrame()")
		assertions.True(ok, "parser reported end of demo after less than %d frames", frameByFrameCount)
	}

	t.Log("Parsing to end")
	err = p.ParseToEnd(t.Context())
	assertions.NoError(err, "error occurred in ParseToEnd()")

	t.Logf("Took %s\n", time.Since(ts))

	assertions.Positive(reloadingSamples, "no player was ever reloading")

	assertGolden(t, assertions, "default", actual.Bytes())
}

func TestS2(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	f, err := os.Open(s2DemPath)
	assertions := assert.New(t)
	assertions.NoError(err, "error opening demo %q", s2DemPath)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f, demoinfocs.WithMsgQueueBufferSize(0))

	// Handlers get the message as it was sent, StringData still compressed if DataCompressed is set (#877).
	compressedTables := 0

	p.OnNetMessage(func(tab *msg.CSVCMsg_CreateStringTable) {
		if !tab.GetDataCompressed() {
			return
		}

		compressedTables++

		_, err := snappy.Decode(nil, tab.GetStringData())
		assertions.NoError(err, "table %q", tab.GetName())
	})

	if *update {
		p.OnNetMessage(func(gel *msg.CMsgSource1LegacyGameEventList) {
			lo.Must0(os.WriteFile("event-list-dump/s2_CMsgSource1LegacyGameEventList.pb.bin", lo.Must(proto.Marshal(gel)), 0600))
		})
	}

	t.Log("Parsing to end")
	err = p.ParseToEnd(t.Context())
	assertions.NoError(err, "error occurred in ParseToEnd()")
	assertions.Positive(compressedTables, "no compressed string table seen")
}

func TestS2POV(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	f, err := os.Open(s2POVDemPath)
	assertions := assert.New(t)
	assertions.NoError(err, "error opening demo %q", s2POVDemPath)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	t.Log("Parsing to end")
	err = p.ParseToEnd(t.Context())
	assertions.NoError(err, "error occurred in ParseToEnd()")
}

func TestParseToEnd_Cancel(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var (
		tix      = 0
		maxTicks = 100
	)

	// no unregister(): cancelling must stop the FrameDone events by itself
	p.On(func(events.FrameDone) {
		tix++
		if tix == maxTicks {
			cancel()
		}
	})

	err := p.ParseToEnd(ctx)
	assert.ErrorIs(t, err, context.Canceled, "parsing cancelled but error was not context.Canceled")
	assert.Equal(t, maxTicks, tix, "FrameDone handler was not triggered the correct amount of times")
}

// See https://github.com/markus-wa/demoinfocs-golang/issues/276
func TestParseToEnd_MultiCancel(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	tix := 0

	p.On(func(events.FrameDone) {
		tix++

		cancel()
		cancel()
		cancel()
		cancel()
		cancel()
	})

	err := p.ParseToEnd(ctx)
	assert.ErrorIs(t, err, context.Canceled, "parsing cancelled but error was not context.Canceled")
	assert.Equal(t, 1, tix, "FrameDone handler was not triggered the correct amount of times")
}

func TestParseToEnd_ContextAlreadyDone(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelExpired()

	for name, tc := range map[string]struct {
		ctx context.Context
		err error
	}{
		"cancelled": {ctx: cancelled, err: context.Canceled},
		"expired":   {ctx: expired, err: context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := openFile(t, s2DemPath)
			defer mustClose(t, f)

			p := demoinfocs.NewParser(f)

			var (
				nEvents int
				nMsgs   int
			)

			p.On(func(any) { nEvents++ })
			p.OnNetMessage(func(proto.Message) { nMsgs++ })

			err := p.ParseToEnd(tc.ctx)
			assert.ErrorIs(t, err, tc.err)
			assert.Zero(t, nEvents, "events were dispatched")
			assert.Zero(t, nMsgs, "net-messages were dispatched")
		})
	}
}

func TestParseToEnd_CancelCause(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)

	errStop := errors.New("stop")

	p.On(func(events.FrameDone) {
		cancel(errStop)
	})

	err := p.ParseToEnd(ctx)
	assert.ErrorIs(t, err, errStop, "ParseToEnd didn't return the cancel cause")
}

func TestParseToEnd_CancelFromOtherGoroutine(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	// default config, i.e. with the asynchronous message queue
	p := demoinfocs.NewParser(f)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var (
		nEvents     atomic.Int64
		startCancel = make(chan struct{})
		once        sync.Once
	)

	p.On(func(any) {
		nEvents.Add(1)
	})
	p.On(func(events.FrameDone) {
		once.Do(func() { close(startCancel) })
	})

	go func() {
		<-startCancel
		cancel()
	}()

	err := p.ParseToEnd(ctx)
	assert.ErrorIs(t, err, context.Canceled, "parsing cancelled but error was not context.Canceled")

	n := nEvents.Load()

	time.Sleep(100 * time.Millisecond)

	assert.Equal(t, n, nEvents.Load(), "events were dispatched after ParseToEnd returned")
}

// readSignaler closes done once all of data has been read.
type readSignaler struct {
	r    *bytes.Reader
	done chan struct{}
	once sync.Once
}

func (rs *readSignaler) Read(p []byte) (int, error) {
	n, err := rs.r.Read(p)
	if rs.r.Len() == 0 {
		rs.once.Do(func() { close(rs.done) })
	}

	return n, err
}

// A cancellation while the message queue is still being drained (after the frame loop has finished)
// must be returned, since handlers skip the remaining messages once ctx is done.
func TestParseToEnd_CancelDuringQueueDrain(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	data, err := os.ReadFile(s2DemPath)
	assert.NoError(t, err, "failed to read demo")

	rs := &readSignaler{r: bytes.NewReader(data), done: make(chan struct{})}

	// large enough for the frame loop to finish while the first handler still blocks
	p := demoinfocs.NewParser(rs, demoinfocs.WithMsgQueueBufferSize(1<<21))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var once sync.Once

	p.On(func(events.FrameDone) {
		once.Do(func() {
			select {
			case <-rs.done:
				// give the frame loop time to return
				time.Sleep(500 * time.Millisecond)
			case <-time.After(10 * time.Second):
			}

			cancel()
		})
	})

	err = p.ParseToEnd(ctx)
	assert.ErrorIs(t, err, context.Canceled, "cancellation during the queue drain was not returned")
}

func TestInvalidFileType(t *testing.T) {
	t.Parallel()

	invalidDemoData := make([]byte, 2048)
	_, err := rand.Read(invalidDemoData)
	assert.NoError(t, err, "failed to create/read random data")

	msgWrongError := "invalid demo but error was not ErrInvalidFileType"

	p := demoinfocs.NewParser(bytes.NewBuffer(invalidDemoData))
	_, err = p.ParseNextFrame()
	assert.ErrorIs(t, err, demoinfocs.ErrInvalidFileType, msgWrongError)

	p = demoinfocs.NewParser(bytes.NewBuffer(invalidDemoData))
	err = p.ParseToEnd(t.Context())
	assert.ErrorIs(t, err, demoinfocs.ErrInvalidFileType, msgWrongError)
}

func TestConcurrent(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test")
	}

	t.Logf("Running concurrency test with %d demos\n", *concurrentDemos)

	var i int64
	runner := func() {
		n := atomic.AddInt64(&i, 1)
		t.Logf("Starting concurrent runner %d\n", n)

		ts := time.Now()

		parseDefaultDemo(t)

		t.Logf("Runner %d took %s\n", n, time.Since(ts))
	}

	runConcurrently(runner)
}

func parseDefaultDemo(tb testing.TB) {
	tb.Helper()

	f := openFile(tb, s2DemPath)
	defer mustClose(tb, f)

	p := demoinfocs.NewParser(f)

	err := p.ParseToEnd(tb.Context())
	assert.NoError(tb, err, "ParseToEnd() returned an error")
}

func runConcurrently(runner func()) {
	var wg sync.WaitGroup

	for i := 0; i < *concurrentDemos; i++ {
		wg.Add(1)

		go func() { runner(); wg.Done() }()
	}

	wg.Wait()
}

func testDemoSet(t *testing.T, path string) {
	dems, err := os.ReadDir(path)
	assert.NoError(t, err, "failed to list directory %q", path)

	for _, d := range dems {
		name := d.Name()
		if strings.HasSuffix(name, ".dem") {
			t.Logf("Parsing '%s/%s'\n", path, name)
			func() {
				f := openFile(t, fmt.Sprintf("%s/%s", path, name))
				defer mustClose(t, f)

				defer func() {
					assert.Nil(t, recover(), "parsing of '%s/%s' panicked", path, name)
				}()

				p := demoinfocs.NewParser(f)

				p.On(func(warn events.ParserWarn) {
					switch warn.Type { //nolint:exhaustive // other warnings fail the test (default)
					case events.WarnTypeTeamSwapPlayerNil:
						t.Log("expected known issue with team swaps occurred:", warn.Message)
						return

					case events.WarnTypeMissingItemDefinitionIndex:
						t.Log("expected known issue with missing item definition index occurred:", warn.Message)
						return

					case events.WarnTypeStringTableParsingFailure:
						t.Log("expected known issue with stringtables parsing occurred:", warn.Message)
						return

					case events.WarnTypeUnknownProtobufMessage:
						t.Log("expected net-message without a protobuf definition occurred:", warn.Message)
						return

					case events.WarnTypeGameEventBeforeDescriptors:
						if strings.Contains(name, "POV-orbit-skytten-vs-cloud9-gfinity15sm1-nuke.dem") {
							t.Log("expected known issue for POV demos occurred:", warn.Message)

							return
						}

					default:
						t.Error("unexpected parser warning occurred:", warn.Message)
					}
				})

				err = p.ParseToEnd(t.Context())
				assert.NoError(t, err, "parsing of '%s/%s' failed", path, name)
			}()
		}
	}
}

func TestDemoSetS2(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	testDemoSet(t, demSetPathS2)
}

// TestRoundEndDestroyOrder_Deterministic parses a demo three times and asserts that the GrenadeProjectileDestroy
// and InfernoExpired events come out in the same order: the ones left over at round_officially_ended are
// dispatched from map snapshots (see clearGrenadeProjectiles), which must not depend on map iteration order.
//
// The 2v2 demo has leftover projectiles and infernos at several round ends.
func TestRoundEndDestroyOrder_Deterministic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	const demPath = demSetPathS2 + "/1_2v2_6thAug23_64cf951f9b4ce6b86c73b089.dem"

	parse := func() []string {
		f, err := os.Open(demPath)
		require.NoError(t, err, "error opening demo %q", demPath)

		defer mustClose(t, f)

		p := demoinfocs.NewParser(f)

		var order []string

		p.On(func(e events.GrenadeProjectileDestroy) {
			order = append(order, fmt.Sprintf("%d destroy %d", p.GameState().IngameTick(), e.Projectile.Entity().ID()))
		})
		p.On(func(e events.InfernoExpired) {
			order = append(order, fmt.Sprintf("%d expired %d", p.GameState().IngameTick(), e.Inferno.Entity().ID()))
		})

		require.NoError(t, p.ParseToEnd(t.Context()))

		return order
	}

	first := parse()
	require.NotEmpty(t, first)

	// map iteration order happens to match between two parses about a third of the time
	for range 2 {
		assert.Equal(t, first, parse(), "event order differs between parses of the same demo")
	}
}

// TestItemRefund_MoneyReset asserts that only refunds dispatch ItemRefund: in this demo the match start raises a
// player's money and destroys their knife on the same tick, and 26 weapons are refunded later.
// See https://github.com/markus-wa/demoinfocs-golang/issues/950
func TestItemRefund_MoneyReset(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	p := openBrokenDem(t)

	refunds := 0

	p.On(func(e events.ItemRefund) {
		refunds++

		assert.NotEqual(t, cs.EqKnife, e.Weapon.Type(), "tick %d: a knife can't be refunded", p.GameState().IngameTick())
	})

	require.NoError(t, p.ParseToEnd(t.Context()))

	assert.Equal(t, 26, refunds)
}

// TestGrenadeProjectileWeaponInstance asserts that the WeaponInstance of thrown grenades
// resolves to a weapon with an entity and the thrower as owner.
//
// CS2 may remove the grenade from the thrower's inventory, and destroy its entity, before
// the projectile entity is created - usually when the last grenade of the type is thrown -
// so a plain inventory lookup returns a weapon without an entity and owner.
// See https://github.com/markus-wa/demoinfocs-golang/issues/580
//
// pov.dem triggers the issue regularly (~13% of grenade throws resolved to a weapon without
// an entity before the fix) and re-creates projectile entities; s2.dem advances 3 ticks per frame.
func TestGrenadeProjectileWeaponInstance(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	for _, demPath := range []string{s2POVDemPath, s2DemPath} {
		t.Run(filepath.Base(demPath), func(t *testing.T) {
			t.Parallel()

			f, err := os.Open(demPath)
			assert.NoError(t, err, "error opening demo %q", demPath)

			defer mustClose(t, f)

			p := demoinfocs.NewParser(f)

			throwsChecked := 0

			p.On(func(e events.GrenadeProjectileThrow) {
				throwsChecked++

				wep := e.Projectile.WeaponInstance()
				if assert.NotNil(t, wep, "WeaponInstance is nil for a thrown grenade") {
					assert.NotNil(t, wep.Entity(), "WeaponInstance.Entity is nil for a thrown grenade")
					assert.NotNil(t, wep.Owner(), "WeaponInstance.Owner is nil for a thrown grenade")
					assert.Same(t, e.Projectile.Thrower(), wep.Owner(), "WeaponInstance.Owner is not the thrower")
					assert.Equal(t, cs.EqClassGrenade, wep.Class(), "WeaponInstance is not a grenade")
				}
			})

			assert.NoError(t, p.ParseToEnd(t.Context()))
			assert.Positive(t, throwsChecked, "no grenade throws found in %q, the test needs a demo with grenade throws", demPath)
		})
	}
}

// TestPolymorphicGameModeRules asserts that the polymorphic m_pGameModeRules
// pointer on the game-rules entity is tracked per entity and that its
// activation state is readable through the poly-aware name resolution.
// See https://github.com/markus-wa/demoinfocs-golang/pull/654
//
// Note: all demos in the test set run game mode CCSGameModeRules_Noop, which
// has no fields of its own, so the active type's sub-fields can't be asserted
// here — the activation bool is what's observable with this data.
func TestPolymorphicGameModeRules(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	f, err := os.Open(s2DemPath)
	assert.NoError(t, err, "error opening demo %q", s2DemPath)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	var activated bool

	p.On(func(e events.RoundStart) {
		entity := p.GameState().Rules().Entity()
		if entity == nil {
			return
		}

		val, ok := entity.PropertyValue("m_pGameRules.m_pGameModeRules")
		if ok {
			activated = activated || val.Bool()
		}
	})

	assert.NoError(t, p.ParseToEnd(t.Context()))
	assert.True(t, activated, "expected the m_pGameModeRules polymorphic pointer to be activated and readable on the game-rules entity")
}

// TestPolymorphicGameModeRulesDeathmatch asserts that a polymorphic pointer
// whose active type has its own sub-fields works end to end: the
// CCSGameModeRules_Deathmatch sub-fields of m_pGameRules.m_pGameModeRules must
// resolve by name and be enumerated by Properties() (regression for the
// getFieldPaths nested-table traversal fix), while fields of other game modes
// must not resolve.
//
// See https://github.com/markus-wa/demoinfocs-golang/pull/654
func TestPolymorphicGameModeRulesDeathmatch(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	f, err := os.Open(s2DMDemPath)
	assert.NoError(t, err, "error opening demo %q", s2DMDemPath)

	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	const prefix = "m_pGameRules.m_pGameModeRules."

	wantProps := map[string]any{
		prefix + "m_flDMBonusStartTime":  float32(44.67882),
		prefix + "m_flDMBonusTimeLength": float32(0),
		prefix + "m_sDMBonusWeapon":      "",
	}

	var checked bool

	p.On(func(e events.RoundStart) {
		if checked {
			return
		}
		checked = true

		entity := p.GameState().Rules().Entity()
		if !assert.NotNil(t, entity, "rules entity not found") {
			return
		}

		// The active type's sub-fields must resolve by name.
		for name, want := range wantProps {
			prop := entity.Property(name)
			if !assert.NotNil(t, prop, "property %q should exist under the active deathmatch type", name) {
				continue
			}

			got := prop.Value().Any
			switch want.(type) {
			case float32:
				assert.InDelta(t, want, got, 0.001, "property %q", name)
			default:
				assert.Equal(t, want, got, "property %q", name)
			}
		}

		// The active type's sub-fields must be enumerated by Properties(),
		// not just resolvable by name.
		var gotProps []string
		for _, prop := range entity.Properties() {
			if strings.HasPrefix(prop.Name(), prefix) {
				gotProps = append(gotProps, prop.Name())
			}
		}
		assert.ElementsMatch(t, sortedKeys(wantProps), gotProps, "Properties() should enumerate the active deathmatch type's sub-fields")

		// Fields of other game modes must not resolve under the deathmatch type.
		assert.Nil(t, entity.Property(prefix+"m_nHalvesPlayed"), "competitive-only field must not resolve under the deathmatch type")
	})

	assert.NoError(t, p.ParseToEnd(t.Context()))
	assert.True(t, checked, "expected a RoundStart event to be parsed")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	return keys
}

func BenchmarkDemoInfoCs(b *testing.B) {
	for i := 0; i < b.N; i++ {
		parseDefaultDemo(b)
	}
}

func BenchmarkInMemory(b *testing.B) {
	f := openFile(b, s2DemPath)
	defer mustClose(b, f)

	inf, err := f.Stat()
	assert.NoError(b, err, "failed to stat file %q", s2DemPath)

	d := make([]byte, inf.Size())
	n, err := f.Read(d)
	assert.NoError(b, err, "failed to read file %q", s2DemPath)
	assert.Equal(b, int64(n), inf.Size(), "byte count not as expected")

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		p := demoinfocs.NewParser(bytes.NewReader(d))

		err = p.ParseToEnd(b.Context())
		assert.NoError(b, err, "ParseToEnd() returned an error")
	}
}

func BenchmarkConcurrent(b *testing.B) {
	b.Logf("Running concurrency benchmark with %d demos\n", *concurrentDemos)

	for i := 0; i < b.N; i++ {
		runConcurrently(func() { parseDefaultDemo(b) })
	}
}

func openFile(tb testing.TB, file string) *os.File {
	tb.Helper()

	f, err := os.Open(file)
	assert.NoError(tb, err, "failed to open file %q", file)

	return f
}

func assertGolden(tb testing.TB, assertions *assert.Assertions, testCase string, actual []byte) {
	tb.Helper()

	const goldenVerificationGoVersionMin = "go1.12"
	if ver := runtime.Version(); strings.Compare(ver, goldenVerificationGoVersionMin) < 0 {
		tb.Logf("old go version %q detected, skipping golden file verification", ver)
		tb.Logf("need at least version %q to compare against golden file", goldenVerificationGoVersionMin)

		return
	}

	// fmt adds pointer addresses when printing with %v, we need to remove them for the comparison
	actual = removePointers(actual)

	goldenFile := fmt.Sprintf("%s/%s.golden", testDataPath, testCase)

	if *update {
		f, err := os.OpenFile(goldenFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
		assertions.NoError(err, "error creating/opening %q", goldenFile)

		w := gzip.NewWriter(f)

		_, err = w.Write(actual)
		assertions.NoError(err, "error writing gzip data to %q", goldenFile)

		mustCloseAssert(assertions, w, f)
		assertions.NoError(err, "error closing gzip writer for %q", goldenFile)
	} else {
		f, err := os.Open(goldenFile)
		assertions.NoError(err, "error opening %q", goldenFile)

		gzipReader, err := gzip.NewReader(f)
		assertions.NoError(err, "error creating gzip reader for %q", goldenFile)

		expected, err := io.ReadAll(gzipReader)
		assertions.NoError(err, "error reading gzipped data from %q", goldenFile)

		mustCloseAssert(assertions, gzipReader, f)

		if !assert.ObjectsAreEqual(expected, actual) {
			expectedFile := fmt.Sprintf("%s/%s.expected", testDataPath, testCase)
			actualFile := fmt.Sprintf("%s/%s.actual", testDataPath, testCase)
			writeFile(assertions, expectedFile, expected)
			writeFile(assertions, actualFile, actual)
			assertions.Fail("mismatch between golden and actual", "data did not match contents of %q; please check the diff between %q and %q", goldenFile, expectedFile, actualFile)
		}
	}
}

// describeEvent formats e with %#v, but prints what cs pointers refer to instead of their address,
// so the golden file catches regressions in who or what an event refers to.
func describeEvent(e any) string {
	return strings.NewReplacer(csPointerReplacements(reflect.ValueOf(e))...).Replace(fmt.Sprintf("%#v", e))
}

// csPointerReplacements returns strings.Replacer old/new pairs that swap each cs pointer's %#v address for a summary.
// shortcut: only walks (nested) struct fields, extend to slices/maps once an event holds cs pointers in one.
// shortcut: msg protobuf pointers (GenericGameEvent.Data, UserCmd) still print as (non-nil),
// summarise their fields by hand if needed: protobuf String() output is deliberately unstable.
func csPointerReplacements(v reflect.Value) []string {
	if v.Kind() == reflect.Struct {
		pairs := make([]string, 0, 2*v.NumField())

		for i := range v.NumField() {
			pairs = append(pairs, csPointerReplacements(v.Field(i))...)
		}

		return pairs
	}

	if v.Kind() != reflect.Pointer || v.IsNil() || !v.CanInterface() {
		return nil
	}

	var summary string

	switch x := v.Interface().(type) {
	case *cs.Player:
		summary = fmt.Sprintf("{Name:%q SteamID64:%d Team:%s}", x.Name(), x.SteamID64(), x.Team())
	case *cs.Equipment:
		summary = fmt.Sprintf("{UniqueID:%d Type:%s}", x.UniqueID(), x.Type())
	case *cs.GrenadeProjectile:
		summary = fmt.Sprintf("{UniqueID:%d Weapon:%v Thrower:%q}", x.UniqueID(), x.WeaponInstance(), x.Thrower())
	case *cs.Inferno:
		summary = fmt.Sprintf("{UniqueID:%d Thrower:%q}", x.UniqueID(), x.Thrower())
	case *cs.Hostage:
		summary = fmt.Sprintf("{EntityID:%d State:%v}", x.Entity().ID(), x.State())
	case *cs.TeamState:
		summary = fmt.Sprintf("{Team:%s Score:%d ClanName:%q}", x.Team(), x.Score(), x.ClanName())
	default:
		return nil
	}

	ptr := v.Interface()

	return []string{fmt.Sprintf("(%T)(%p)", ptr, ptr), fmt.Sprintf("(%T)%s", ptr, summary)}
}

func removePointers(s []byte) []byte {
	r := regexp.MustCompile(`\(0x[\da-f]+\)`)

	return r.ReplaceAll(s, []byte("(non-nil)"))
}

func writeFile(assertions *assert.Assertions, file string, data []byte) {
	err := os.WriteFile(file, data, 0600)
	assertions.NoError(err, "failed to write to file %q", file)
}

func mustClose(tb testing.TB, closables ...io.Closer) {
	tb.Helper()

	mustCloseAssert(assert.New(tb), closables...)
}

func mustCloseAssert(assertions *assert.Assertions, closables ...io.Closer) {
	for _, c := range closables {
		assertions.NoError(c.Close(), "failed to close file, reader or writer")
	}
}
