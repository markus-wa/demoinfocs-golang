package demoinfocs

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// parseS2To returns a parser of s2.dem that parsed frames frames.
func parseS2To(t *testing.T, frames int) *Parser {
	t.Helper()

	f, err := os.Open("../../test/cs-demos/s2/s2.dem")
	require.NoError(t, err)

	t.Cleanup(func() { f.Close() })

	p := NewParser(f)

	for p.CurrentFrame() < frames {
		more, err := p.ParseNextFrame()
		require.NoError(t, err)
		require.True(t, more)
	}

	return p
}

// leakedType returns the type of the first value in v, at any depth, that's declared in the sendtables package.
func leakedType(v any) (reflect.Type, bool) {
	if v == nil {
		return nil, false
	}

	typ := reflect.TypeOf(v)

	named := typ
	if named.Kind() == reflect.Pointer {
		named = named.Elem()
	}

	if strings.HasSuffix(named.PkgPath(), "/sendtables") {
		return typ, true
	}

	if arr, ok := v.([]any); ok {
		for _, el := range arr {
			if leaked, ok := leakedType(el); ok {
				return leaked, true
			}
		}
	}

	return nil, false
}

// pathsOf returns names and every prefix of them: the struct and array roots next to the leaf properties.
func pathsOf(names []string) []string {
	seen := map[string]bool{}

	var out []string

	for _, name := range names {
		parts := strings.Split(name, ".")
		for i := 1; i <= len(parts); i++ {
			if prefix := strings.Join(parts[:i], "."); !seen[prefix] {
				seen[prefix] = true
				out = append(out, prefix)
			}
		}
	}

	return out
}

// Consumers can't name the parser's internal field state, so no property may hand it out, at any depth.
func TestProperty_ValueHasNoParserInternals(t *testing.T) {
	p := parseS2To(t, 20000)
	checked, arrays := 0, 0
	reported := map[string]bool{}

	for _, e := range p.GameState().Entities() {
		names := e.ServerClass().PropertyNames()
		for _, prop := range e.Properties() {
			names = append(names, prop.Name())
		}

		for _, name := range pathsOf(names) {
			v, ok := e.PropertyValue(name)
			if !ok {
				continue
			}

			checked++

			if _, isArray := v.Any.([]any); isArray {
				arrays++
			}

			if typ, leaked := leakedType(v.Any); leaked && !reported[e.ServerClass().Name()+name] {
				reported[e.ServerClass().Name()+name] = true

				t.Errorf("%s.%s: value contains %v", e.ServerClass().Name(), name, typ)
			}
		}
	}

	assert.Positive(t, checked)
	assert.Positive(t, arrays)
}

// An array property's value is the consumer's: writing to it doesn't change the parser's state.
func TestProperty_ArrayIsACopy(t *testing.T) {
	p := parseS2To(t, 20000)

	var (
		pl     = findPlayerWithWeapons(t, p)
		pawn   = pl.PlayerPawnEntity()
		before = len(pl.Weapons())
	)

	for _, name := range []string{"m_pWeaponServices.m_hMyWeapons", "m_pWeaponServices"} {
		arr := pawn.MustPropertyValue(name).Array()
		first := arr[0]

		for i := range arr {
			arr[i] = "x"
		}

		assert.Equal(t, first, pawn.MustPropertyValue(name).Array()[0], name)
		assert.Len(t, pl.Weapons(), before, name)
	}
}

// A slice a consumer keeps doesn't change when the parser parses on.
func TestProperty_ArrayKeptByConsumerIsStable(t *testing.T) {
	p := parseS2To(t, 3001)
	pl := findPlayerWithWeapons(t, p)
	kept := pl.PlayerPawnEntity().MustPropertyValue("m_pWeaponServices.m_hMyWeapons").Array()
	snapshot := append([]any(nil), kept...)

	for p.CurrentFrame() < 3325 {
		_, err := p.ParseNextFrame()
		require.NoError(t, err)
	}

	assert.Equal(t, snapshot, kept)
}

// The value an update handler gets is the handler's own, too.
func TestProperty_OnUpdateArrayIsACopy(t *testing.T) {
	p := parseS2To(t, 3000)

	var got [][]any

	for _, pl := range p.GameState().Participants().Playing() {
		pl.PlayerPawnEntity().Property("m_pWeaponServices.m_hMyWeapons").OnUpdate(func(v st.PropertyValue) {
			arr := v.Array()
			got = append(got, append([]any(nil), arr...))

			for i := range arr {
				arr[i] = "x"
			}
		})
	}

	for more := true; more; {
		var err error

		more, err = p.ParseNextFrame()
		require.NoError(t, err)
	}

	require.Greater(t, len(got), 1)

	for _, arr := range got {
		assert.NotContains(t, arr, "x")
	}
}

func findPlayerWithWeapons(t *testing.T, p *Parser) *cs.Player {
	t.Helper()

	for _, pl := range p.GameState().Participants().Playing() {
		if len(pl.Weapons()) > 0 {
			return pl
		}
	}

	t.Fatal("no player with weapons")

	return nil
}
