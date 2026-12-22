package demoinfocs_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// frameRecorder records the events a parser dispatches per frame, so a sequential parse can be compared with the sections.
type frameRecorder struct {
	events map[int][]string // by frame: CurrentFrame() while it's handled, see ParseSections()
	done   map[int]bool     // the frames that ended with FrameDone
}

func newFrameRecorder(p *demoinfocs.Parser) *frameRecorder {
	rec := &frameRecorder{events: make(map[int][]string), done: make(map[int]bool)}

	p.On(func(e any) {
		frame := p.CurrentFrame()

		s := describe(reflect.ValueOf(e))

		if _, ok := e.(events.FrameDone); ok {
			frame-- // FrameDone comes after CurrentFrame() was counted up
			rec.done[frame] = true
			s += fmt.Sprintf(" tick %d%s", p.GameState().IngameTick(), describePlayers(p.GameState()))
		}

		rec.events[frame] = append(rec.events[frame], s)
	})

	return rec
}

func describePlayers(gs *demoinfocs.GameState) (s string) {
	players := gs.Participants().Playing()
	slices.SortFunc(players, func(a, b *cs.Player) int { return cmp.Compare(a.SteamID64(), b.SteamID64()) })

	for _, pl := range players {
		s += fmt.Sprintf("\n%d %q %v %v velocity=%v hp=%d armor=%d money=%d alive=%v flash=%v buttons=%v", pl.SteamID64(), pl.Name(),
			pl.Team(), pl.Position(), pl.Velocity(), pl.Health(), pl.Armor(), pl.Money(), pl.IsAlive(), pl.FlashDuration(), pl.ButtonsPressedState())

		if w := pl.ActiveWeapon(); w != nil {
			s += " " + w.Type().String()
		}
	}

	return s
}

// describe describes an event without what differs between parsers, e.g. pointers and unique IDs.
func describe(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case *cs.Player:
		if x == nil {
			return "<nil>"
		}

		return fmt.Sprintf("player(%d)", x.SteamID64())

	case *cs.Equipment:
		if x == nil {
			return "<nil>"
		}

		return fmt.Sprintf("equipment(%v of %s)", x.Type(), describe(reflect.ValueOf(x.Owner())))

	case *cs.GrenadeProjectile:
		if x == nil {
			return "<nil>"
		}

		return fmt.Sprintf("grenade(%s by %s)", describe(reflect.ValueOf(x.WeaponInstance())), describe(reflect.ValueOf(x.Thrower())))

	case *cs.Inferno:
		if x == nil {
			return "<nil>"
		}

		return fmt.Sprintf("inferno(by %s)", describe(reflect.ValueOf(x.Thrower())))
	}

	switch v.Kind() { //nolint:exhaustive // the rest is described by its type
	case reflect.Struct:
		s := v.Type().Name() + "{"

		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				s += fmt.Sprintf("%s: %s, ", v.Type().Field(i).Name, describe(v.Field(i)))
			}
		}

		return s + "}"

	case reflect.Slice, reflect.Array:
		s := "["

		for i := range v.Len() {
			s += describe(v.Index(i)) + " "
		}

		return s + "]"

	case reflect.Interface:
		if v.IsNil() {
			return "<nil>"
		}

		return describe(v.Elem())

	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return v.Type().String()
	}

	return fmt.Sprint(v.Interface())
}

// merge merges the records of the sections: the events of a frame are those of the section that ended it,
// see ParseSections(). It fails if more than one did.
func merge(t *testing.T, sections []*frameRecorder) *frameRecorder {
	t.Helper()

	all := &frameRecorder{events: make(map[int][]string), done: make(map[int]bool)}

	for i, s := range sections {
		for frame := range s.done {
			require.False(t, all.done[frame], "frame %d is in section %d and an earlier one", frame, i)

			all.done[frame] = true
			all.events[frame] = s.events[frame]
		}
	}

	// the events after the last frame
	last := sections[len(sections)-1]
	for frame, events := range last.events {
		if !all.done[frame] {
			all.events[frame] = events
		}
	}

	return all
}

func parseSequentially(t *testing.T, r io.Reader, opts ...demoinfocs.Option) (*frameRecorder, error) {
	t.Helper()

	p := demoinfocs.NewParser(r, opts...)
	rec := newFrameRecorder(p)

	return rec, p.ParseToEnd(t.Context())
}

// testSections is the most sections the tests parse, independent of the cores of the machine.
const testSections = 8

func parseSections(ctx context.Context, r io.ReaderAt, configure ...func(i int, p *demoinfocs.Parser)) ([]*frameRecorder, error) {
	return parseSectionsWith(ctx, r, []demoinfocs.Option{demoinfocs.WithSections(testSections)}, configure...)
}

func parseSectionsWith(ctx context.Context, r io.ReaderAt, opts []demoinfocs.Option,
	configure ...func(i int, p *demoinfocs.Parser),
) ([]*frameRecorder, error) {
	var recs []*frameRecorder

	err := demoinfocs.ParseSections(ctx, r, func(p *demoinfocs.Parser) error {
		for _, c := range configure {
			c(len(recs), p)
		}

		recs = append(recs, newFrameRecorder(p))

		return nil
	}, opts...)

	return recs, err
}

func readDemo(t *testing.T, path string) []byte {
	t.Helper()

	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("test data %q not available, is the cs-demos submodule initialized?", path)
	}

	require.NoError(t, err)

	return b
}

// assertSameAsSequential asserts that the sections dispatched the same events as a sequential parse,
// up to its last frame (the sections after one that failed are stopped at some frame).
func assertSameAsSequential(t *testing.T, want *frameRecorder, sections []*frameRecorder) {
	t.Helper()

	got := merge(t, sections)
	last := slices.Max(slices.Collect(maps.Keys(want.events)))

	maps.DeleteFunc(got.events, func(frame int, _ []string) bool { return frame > last })

	assert.Len(t, got.events, len(want.events))

	for _, frame := range slices.Sorted(maps.Keys(want.events)) {
		if !assert.Equal(t, want.events[frame], got.events[frame], "frame %d", frame) {
			break
		}
	}
}

// countEvents returns the number of events of type E.
func countEvents[E any](rec *frameRecorder) (n int) {
	name := reflect.TypeFor[E]().Name() + "{"

	for _, events := range rec.events {
		for _, e := range events {
			if strings.HasPrefix(e, name) {
				n++
			}
		}
	}

	return n
}

func TestParseSections_SameAsParseToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	tests := []struct {
		path     string
		sections int
	}{
		{path: s2DemPath, sections: testSections},
		{path: s2DMDemPath, sections: 1}, // its only full packet is the first frame
	}

	for _, tt := range tests {
		t.Run(filepath.Base(tt.path), func(t *testing.T) {
			t.Parallel()

			demo := readDemo(t, tt.path)

			want, err := parseSequentially(t, bytes.NewReader(demo))
			require.NoError(t, err)

			sections, err := parseSections(t.Context(), bytes.NewReader(demo))
			require.NoError(t, err)
			assert.Len(t, sections, tt.sections)

			assertSameAsSequential(t, want, sections)

			if tt.sections > 1 {
				assert.Positive(t, countEvents[events.Kill](want))
				assert.Positive(t, countEvents[events.PlayerButtonsStateUpdate](want))
				assert.Positive(t, countEvents[events.GrenadeProjectileDestroy](want))
				assert.Positive(t, countEvents[events.PlayerFlashed](want))
				assert.Positive(t, countEvents[events.InfernoExpired](want))
				assert.Positive(t, countEvents[events.BombPlanted](want))
				assert.Positive(t, countEvents[events.RoundEnd](want))
			}
		})
	}
}

// Not parallel: GOMAXPROCS sets the number of sections by default.
func TestParseSections_OneCore(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))

	demo := readDemo(t, s2DemPath)

	sections, err := parseSectionsWith(t.Context(), bytes.NewReader(demo), nil)
	require.NoError(t, err)
	assert.Len(t, sections, 1)
}

func TestParseSections_Truncated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	demo = demo[:offsets[5]+12345]

	want, wantErr := parseSequentially(t, bytes.NewReader(demo))
	require.ErrorIs(t, wantErr, demoinfocs.ErrUnexpectedEndOfDemo)

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.ErrorIs(t, err, demoinfocs.ErrUnexpectedEndOfDemo)
	assert.Equal(t, wantErr.Error(), err.Error())
	assert.Greater(t, len(sections), 1)

	assertSameAsSequential(t, want, sections)
}

// A full packet that can't be decoded can't start a section: the section before skips it like ParseToEnd().
func TestParseSections_BrokenFullPacket(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	for i := range 100 {
		demo[offsets[3]+20+int64(i)] ^= 0xff
	}

	want, err := parseSequentially(t, bytes.NewReader(demo))
	require.NoError(t, err)
	assert.Equal(t, 1, countWarnings(want, "skipped broken DEM_FullPacket"))

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.NoError(t, err)
	assert.Len(t, sections, testSections-1)

	assertSameAsSequential(t, want, sections)
}

func countWarnings(rec *frameRecorder, msg string) (n int) {
	for _, events := range rec.events {
		for _, e := range events {
			if strings.HasPrefix(e, "ParserWarn{") && strings.Contains(e, msg) {
				n++
			}
		}
	}

	return n
}

// fullPacketBefore returns the offset of the last full packet before offset, which a section starting there warms up from.
func fullPacketBefore(t *testing.T, demo []byte, offset int64) int64 {
	t.Helper()

	offsets, fullPackets := demoinfocs.FrameOffsets(bytes.NewReader(demo))

	i := slices.Index(offsets, offset)
	require.Positive(t, i)

	i--
	for !fullPackets[i] {
		i--
	}

	return offsets[i]
}

// ParseToEnd() doesn't decode the entities of the full packets after the first, a section's warm-up does:
// if they're corrupt, the section before parses the section's frames, also if PacketEntities panics are ignored.
func TestParseSections_CorruptWarmUp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	demo = demoinfocs.CorruptEntityData(demo, fullPacketBefore(t, demo, offsets[3]))

	for _, ignore := range []bool{false, true} {
		t.Run(fmt.Sprintf("IgnorePacketEntitiesPanic=%v", ignore), func(t *testing.T) {
			t.Parallel()

			opt := demoinfocs.WithIgnorePacketEntitiesPanic(ignore)

			want, err := parseSequentially(t, bytes.NewReader(demo), opt)
			require.NoError(t, err)

			sections, err := parseSectionsWith(t.Context(), bytes.NewReader(demo),
				[]demoinfocs.Option{opt, demoinfocs.WithSections(testSections)})
			require.NoError(t, err)
			assert.Len(t, sections, testSections)
			assert.Empty(t, sections[4].done, "the section of the corrupt warm-up")

			assertSameAsSequential(t, want, sections)
		})
	}
}

// A frame that can't be decoded ends the sections, like ParseToEnd().
func TestParseSections_CorruptFrame(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	frames, _ := demoinfocs.FrameOffsets(bytes.NewReader(demo))
	corrupt := frames[slices.Index(frames, offsets[3])+100]

	for i := range 100 {
		demo[corrupt+10+int64(i)] ^= 0xff
	}

	want, wantErr := parseSequentially(t, bytes.NewReader(demo))
	require.ErrorIs(t, wantErr, demoinfocs.ErrDecodeFailed)

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.ErrorIs(t, err, demoinfocs.ErrDecodeFailed)
	assert.Equal(t, wantErr.Error(), err.Error())
	assert.Len(t, sections, 5, "no section starts after a frame that can't be decoded")

	assertSameAsSequential(t, want, sections)
}

// The limits of decoding entities (#907, #908) apply to each section like to a demo that starts at its full packet:
// corrupt entity data fails the same way as with ParseToEnd().
func TestParseSections_CorruptEntityData(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	frames, fullPackets := demoinfocs.FrameOffsets(bytes.NewReader(demo))

	i := slices.Index(frames, offsets[3]) + 100
	require.False(t, fullPackets[i])

	demo = demoinfocs.CorruptEntityData(demo, frames[i])

	want, wantErr := parseSequentially(t, bytes.NewReader(demo))
	require.ErrorIs(t, wantErr, demoinfocs.ErrDecodeFailed)

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.ErrorIs(t, err, demoinfocs.ErrDecodeFailed)
	assert.Equal(t, wantErr.Error(), err.Error())
	assert.Len(t, sections, testSections, "the frame can be decoded, only its entities can't")

	assertSameAsSequential(t, want, sections)
}

func TestParseSections_Cancel(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	cause := errors.New("cancelled")
	ctx, cancel := context.WithCancelCause(t.Context())

	defer cancel(nil)

	_, err := parseSections(ctx, bytes.NewReader(demo), func(i int, p *demoinfocs.Parser) {
		if i == 1 {
			p.On(func(events.Kill) { cancel(cause) })
		}
	})
	require.ErrorIs(t, err, cause)
}

func TestParseSections_Panic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)

	defer func() {
		var panicErr *demoinfocs.PanicError

		require.ErrorAs(t, recover().(error), &panicErr) //nolint:forcetypeassert // fails the test if it isn't
		assert.Equal(t, "boom", panicErr.Value)
	}()

	_, _ = parseSections(t.Context(), bytes.NewReader(demo), func(i int, p *demoinfocs.Parser) {
		if i == 1 {
			p.On(func(events.Kill) { panic("boom") })
		}
	})

	t.Fatal("ParseSections didn't panic")
}

// The error of a section takes precedence over the panic of a later one, which ParseToEnd() wouldn't get to.
func TestParseSections_ErrorBeforePanic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, testSections-1)

	frames, _ := demoinfocs.FrameOffsets(bytes.NewReader(demo))
	demo = demoinfocs.CorruptEntityData(demo, frames[slices.Index(frames, offsets[1])+100])

	_, err := parseSections(t.Context(), bytes.NewReader(demo), func(i int, p *demoinfocs.Parser) {
		if i == 5 {
			p.On(func(events.FrameDone) { panic("boom") })
		}
	})
	require.ErrorIs(t, err, demoinfocs.ErrDecodeFailed)
}

func TestParseSections_ConfigureError(t *testing.T) {
	t.Parallel()

	errConfigure := errors.New("configure")

	err := demoinfocs.ParseSections(t.Context(), bytes.NewReader(nil), func(*demoinfocs.Parser) error {
		return errConfigure
	})
	require.ErrorIs(t, err, errConfigure)
}
