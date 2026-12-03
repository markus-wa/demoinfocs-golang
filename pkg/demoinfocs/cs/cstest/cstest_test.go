package cstest_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
)

func TestTeams(t *testing.T) {
	tState, ctState := cstest.Teams()

	assert.Equal(t, cs.TeamTerrorists, tState.Team())
	assert.Equal(t, cs.TeamCounterTerrorists, ctState.Team())
	assert.Same(t, ctState, tState.Opponent())
	assert.Same(t, tState, ctState.Opponent())

	// unmodelled state
	assert.Nil(t, tState.Entity())
	assert.Empty(t, tState.ClanName())
	assert.Zero(t, tState.Score())
	assert.Empty(t, tState.Members())
	assertMethodsDontPanic(t, tState)
}

func TestEquipment(t *testing.T) {
	ak := cstest.Equipment(cs.EqAK47)
	other := cstest.Equipment(cs.EqAK47)

	assert.Equal(t, cs.EqAK47, ak.Type())
	assert.NotEqual(t, ak.UniqueID(), other.UniqueID())

	// unmodelled state
	assert.Nil(t, ak.Entity())
	assert.Nil(t, ak.Owner())
	assert.Empty(t, ak.OriginalString())
	assertMethodsDontPanic(t, ak)
}

// Zero values work in handler tests, as long as the handler only reads state they model.
func TestZeroValues(t *testing.T) {
	assertMethodsDontPanic(t, &cs.Equipment{})
	assertMethodsDontPanic(t, &cs.TeamState{})
}

// assertMethodsDontPanic calls every exported method of x with zero-value arguments.
func assertMethodsDontPanic(t *testing.T, x any) {
	t.Helper()

	v := reflect.ValueOf(x)

	for i := range v.NumMethod() {
		method := v.Method(i)
		args := make([]reflect.Value, method.Type().NumIn())

		for j := range args {
			args[j] = reflect.Zero(method.Type().In(j))
		}

		assert.NotPanics(t, func() { method.Call(args) }, "%T.%s()", x, v.Type().Method(i).Name)
	}
}
