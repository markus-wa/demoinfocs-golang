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

// frameRecorder records what a parser dispatches per frame, so a sequential parse can be compared with the sections.
type frameRecorder struct {
	frames map[int]string // by CurrentFrame() at FrameDone: tick and the state of the players
	kills  map[int][]string
	warns  []string

	warnFrames []int // of warns
}

func newFrameRecorder(p *demoinfocs.Parser) *frameRecorder {
	rec := &frameRecorder{frames: make(map[int]string), kills: make(map[int][]string)}

	p.On(func(events.FrameDone) {
		gs := p.GameState()
		players := gs.Participants().Playing()
		slices.SortFunc(players, func(a, b *cs.Player) int { return cmp.Compare(a.SteamID64(), b.SteamID64()) })

		s := fmt.Sprintf("tick %d", gs.IngameTick())

		for _, pl := range players {
			s += fmt.Sprintf("\n%d %q %v %v hp=%d armor=%d money=%d alive=%v", pl.SteamID64(), pl.Name(), pl.Team(),
				pl.Position(), pl.Health(), pl.Armor(), pl.Money(), pl.IsAlive())

			if w := pl.ActiveWeapon(); w != nil {
				s += " " + w.Type().String()
			}
		}

		rec.frames[p.CurrentFrame()] = s
	})

	p.On(func(e events.Kill) {
		rec.kills[p.CurrentFrame()] = append(rec.kills[p.CurrentFrame()],
			fmt.Sprintf("%v killed %v with %v hs=%v", e.Killer, e.Victim, e.Weapon, e.IsHeadshot))
	})

	p.On(func(e events.ParserWarn) {
		rec.warns = append(rec.warns, fmt.Sprintf("frame %d: %v", p.CurrentFrame(), e.Message))
		rec.warnFrames = append(rec.warnFrames, p.CurrentFrame())
	})

	return rec
}

// merge merges the records of the sections, failing if a frame is in more than one, see ParseSections().
func merge(t *testing.T, sections []*frameRecorder) *frameRecorder {
	t.Helper()

	all := &frameRecorder{frames: make(map[int]string), kills: make(map[int][]string)}

	for i, s := range sections {
		for frame, rec := range s.frames {
			_, dup := all.frames[frame]
			require.False(t, dup, "frame %d is in section %d and an earlier one", frame, i)

			all.frames[frame] = rec
		}

		for frame, kills := range s.kills {
			all.kills[frame] = append(all.kills[frame], kills...)
		}

		first := slices.Min(slices.Collect(maps.Keys(s.frames))) - 1 // CurrentFrame() is counted up after the frame's events

		for j, w := range s.warns {
			if i == 0 || s.warnFrames[j] != first { // the events of a section's first frame aren't in the demo
				all.warns = append(all.warns, w)
			}
		}
	}

	return all
}

func parseSequentially(t *testing.T, r io.Reader) (*frameRecorder, error) {
	t.Helper()

	p := demoinfocs.NewParser(r)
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

// assertSameAsSequential asserts that the sections dispatched the same as a sequential parse,
// up to the frames of the first section that failed (the sections after it are stopped at some frame).
func assertSameAsSequential(t *testing.T, want *frameRecorder, sections []*frameRecorder, failed bool) {
	t.Helper()

	if failed {
		last := slices.Max(slices.Collect(maps.Keys(want.frames)))

		i := slices.IndexFunc(sections, func(s *frameRecorder) bool { return s.frames[last] != "" })
		require.NotEqual(t, -1, i, "no section has the last frame %d", last)

		sections = sections[:i+1]
	}

	got := merge(t, sections)

	assert.Len(t, got.frames, len(want.frames))

	for frame, rec := range want.frames {
		if !assert.Equal(t, rec, got.frames[frame], "frame %d", frame) {
			break
		}
	}

	assert.Equal(t, want.kills, got.kills)
	assert.Equal(t, want.warns, got.warns)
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

			assertSameAsSequential(t, want, sections, false)
			assert.NotEmpty(t, want.frames)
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
	require.Len(t, offsets, 7)

	demo = demo[:offsets[5]+12345]

	want, wantErr := parseSequentially(t, bytes.NewReader(demo))
	require.ErrorIs(t, wantErr, demoinfocs.ErrUnexpectedEndOfDemo)

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.ErrorIs(t, err, demoinfocs.ErrUnexpectedEndOfDemo)
	assert.Equal(t, wantErr.Error(), err.Error())
	assert.Greater(t, len(sections), 1)

	assertSameAsSequential(t, want, sections, false)
}

// A broken full packet can't start a section: the section before skips it like a sequential parse.
func TestParseSections_BrokenFullPacket(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	demo := readDemo(t, s2DemPath)
	offsets := demoinfocs.SectionOffsets(bytes.NewReader(demo), testSections)
	require.Len(t, offsets, 7)

	for i := range 100 {
		demo[offsets[3]+20+int64(i)] ^= 0xff
	}

	want, err := parseSequentially(t, bytes.NewReader(demo))
	require.NoError(t, err)
	assert.True(t, slices.ContainsFunc(want.warns, func(w string) bool {
		return strings.Contains(w, "skipped broken DEM_FullPacket")
	}))

	sections, err := parseSections(t.Context(), bytes.NewReader(demo))
	require.NoError(t, err)
	assert.Len(t, sections, 7)

	assertSameAsSequential(t, want, sections, false)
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

func TestParseSections_ConfigureError(t *testing.T) {
	t.Parallel()

	errConfigure := errors.New("configure")

	err := demoinfocs.ParseSections(t.Context(), bytes.NewReader(nil), func(*demoinfocs.Parser) error {
		return errConfigure
	})
	require.ErrorIs(t, err, errConfigure)
}
