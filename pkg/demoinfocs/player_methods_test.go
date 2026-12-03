package demoinfocs

import (
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// No Player method may panic, also not for players without a pawn (e.g. the GOTV client or disconnected players),
// without a controller (taken over in place by a different person), or on a demo that lacks a property a method reads:
// s2.dem (August 2023) predates the viewmodel props, which then read as zero with one ParserWarn per property.
func TestPlayer_MethodsDontPanic(t *testing.T) {
	f, err := os.Open("../../test/cs-demos/s2/s2.dem")
	require.NoError(t, err)

	defer f.Close()

	p := NewParser(f)
	connectedWithoutPawn := 0

	var missing []st.PropertyNotFoundError

	p.On(func(w events.ParserWarn) {
		var pnf *st.PropertyNotFoundError

		if w.Type == events.WarnTypeMissingProperty && assert.ErrorAs(t, w.Err, &pnf) {
			pnf.EntityID = 0 // depends on which player read it first
			missing = append(missing, *pnf)
		}
	})

	panicked := false

	p.On(func(events.FrameDone) {
		if panicked || p.CurrentFrame()%256 != 0 {
			return
		}

		for _, pl := range p.GameState().Participants().All() {
			if pl.PlayerPawnEntity() == nil && pl.IsConnected() {
				connectedWithoutPawn++
			}

			// report only the first panic; require's FailNow would deadlock the parser
			if !callAllMethods(t, pl) {
				panicked = true

				return
			}
		}
	})

	require.NoError(t, p.ParseToEnd(t.Context()))
	assert.Positive(t, connectedWithoutPawn, "the GOTV client")
	assert.ElementsMatch(t, []st.PropertyNotFoundError{
		{Name: "m_flViewmodelFOV", ServerClass: "CCSPlayerPawn"},
		{Name: "m_flViewmodelOffsetX", ServerClass: "CCSPlayerPawn"},
		{Name: "m_flViewmodelOffsetY", ServerClass: "CCSPlayerPawn"},
		{Name: "m_flViewmodelOffsetZ", ServerClass: "CCSPlayerPawn"},
	}, missing)

	assert.True(t, callAllMethods(t, commonbridge.NewPlayer(p.demoInfoProvider).(*common.Player)))
}

// callAllMethods calls every exported method of pl, passing pl for *common.Player arguments and zero values otherwise.
// Returns false at the first method that panics.
func callAllMethods(t *testing.T, pl *common.Player) bool {
	t.Helper()

	v := reflect.ValueOf(pl)

	for i := range v.NumMethod() {
		method := v.Method(i)
		args := make([]reflect.Value, method.Type().NumIn())

		for j := range args {
			if in := method.Type().In(j); in == v.Type() {
				args[j] = v
			} else {
				args[j] = reflect.Zero(in)
			}
		}

		if !assert.NotPanics(t, func() { method.Call(args) }, "%s.%s()", pl, v.Type().Method(i).Name) {
			return false
		}
	}

	return true
}
