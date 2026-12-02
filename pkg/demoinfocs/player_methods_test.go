package demoinfocs

import (
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// No Player method may panic for players without a pawn, e.g. the GOTV client or disconnected players,
// nor for players without a controller (taken over in place by a different person).
func TestPlayer_MethodsWithoutPawnDontPanic(t *testing.T) {
	f, err := os.Open("../../test/cs-demos/s2/s2.dem")
	require.NoError(t, err)

	defer f.Close()

	p := NewParser(f)
	connectedWithoutPawn := 0

	p.On(func(events.FrameDone) {
		if p.CurrentFrame()%256 != 0 {
			return
		}

		for _, pl := range p.GameState().Participants().All() {
			if pl.PlayerPawnEntity() != nil {
				continue
			}

			if pl.IsConnected() {
				connectedWithoutPawn++
			}

			callAllMethods(t, pl)
		}
	})

	require.NoError(t, p.ParseToEnd(t.Context()))
	assert.Positive(t, connectedWithoutPawn, "the GOTV client")

	callAllMethods(t, common.NewPlayer(p.demoInfoProvider))
}

// callAllMethods calls every exported method of pl, passing pl for *common.Player arguments and zero values otherwise.
func callAllMethods(t *testing.T, pl *common.Player) {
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

		require.NotPanics(t, func() { method.Call(args) }, "%s.%s()", pl, v.Type().Method(i).Name)
	}
}
