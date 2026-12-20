package cstest_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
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

func TestPlayer(t *testing.T) {
	tState, ctState := cstest.Teams()
	p := cstest.Player(cstest.Name("s1mple"), cstest.Team(ctState), cstest.Health(42), cstest.SteamID64(76561198034202275))

	assert.Equal(t, "s1mple", p.Name())
	assert.Equal(t, "s1mple", p.String())
	assert.Equal(t, cs.TeamCounterTerrorists, p.Team())
	assert.Same(t, ctState, p.TeamState())
	assert.Same(t, tState, p.TeamState().Opponent())
	assert.Equal(t, []*cs.Player{p}, ctState.Members())
	assert.Empty(t, tState.Members())
	assert.Equal(t, 42, p.Health())
	assert.True(t, p.IsAlive())
	assert.Equal(t, uint64(76561198034202275), p.SteamID64())
	assert.False(t, p.IsBot())
	assert.True(t, p.IsConnected())
	assert.NotNil(t, p.Entity())
	assert.Equal(t, p.Entity().ID(), p.EntityID())
	assert.NotNil(t, p.PlayerPawnEntity())
	assert.False(t, p.IsAirborne())
	assert.True(t, p.Flags().OnGround())

	// unmodelled state
	assert.Zero(t, p.UserID())
	assert.Zero(t, p.Armor())
	assert.Zero(t, p.Money())
	assert.Empty(t, p.Weapons())
	assert.Nil(t, p.ActiveWeapon())
	assert.Zero(t, p.Position())
	assert.False(t, p.IsBlinded())
	assertMethodsDontPanic(t, p)
}

// Entity IDs of the test doubles count up per process, past the 14 index bits of an entity handle.
func TestPlayer_PawnWithHighEntityID(t *testing.T) {
	for range 1 << 13 {
		cstest.Player()
	}

	p := cstest.Player(cstest.Health(42))

	assert.Greater(t, p.EntityID(), 1<<14)
	assert.Equal(t, 42, p.Health())
}

func TestPlayer_Defaults(t *testing.T) {
	p := cstest.Player()
	other := cstest.Player()

	assert.Empty(t, p.Name())
	assert.Equal(t, cs.TeamUnassigned, p.Team())
	assert.Nil(t, p.TeamState())
	assert.Equal(t, 100, p.Health())
	assert.True(t, p.IsAlive())
	assert.True(t, p.IsConnected())
	assert.False(t, p.IsBot())
	assert.NotEqual(t, p.SteamID64(), other.SteamID64())
	assert.NotEqual(t, p.EntityID(), other.EntityID())
}

func TestPlayer_Dead(t *testing.T) {
	p := cstest.Player(cstest.Health(0))

	assert.Zero(t, p.Health())
	assert.False(t, p.IsAlive())
}

func TestPlayer_Bot(t *testing.T) {
	assert.True(t, cstest.Player(cstest.SteamID64(0)).IsBot())
}

func TestPlayer_Teammates(t *testing.T) {
	tState, ctState := cstest.Teams()
	t1 := cstest.Player(cstest.Team(tState))
	ct := cstest.Player(cstest.Team(ctState))
	t2 := cstest.Player(cstest.Team(tState))

	assert.Same(t, t1.TeamState(), t2.TeamState())
	assert.Same(t, ct.TeamState(), t1.TeamState().Opponent())
	assert.Equal(t, []*cs.Player{t1, t2}, tState.Members())
	assert.Equal(t, []*cs.Player{ct}, ctState.Members())
}

func ExamplePlayer() {
	t, ct := cstest.Teams()
	kill := events.Kill{
		Killer: cstest.Player(cstest.Name("s1mple"), cstest.Team(ct)),
		Victim: cstest.Player(cstest.Name("ZywOo"), cstest.Team(t), cstest.Health(0)),
		Weapon: cstest.Equipment(cs.EqAWP),
	}

	fmt.Println(kill.Killer, kill.Killer.Team(), "killed", kill.Victim, kill.Victim.Team(), "with", kill.Weapon)
	fmt.Println("victim alive:", kill.Victim.IsAlive())
	// Output:
	// s1mple CounterTerrorists killed ZywOo Terrorists with AWP
	// victim alive: false
}

// Zero values work in handler tests, as long as the handler only reads state they model.
func TestZeroValues(t *testing.T) {
	assertMethodsDontPanic(t, &cs.Equipment{})
	assertMethodsDontPanic(t, &cs.TeamState{})
}

// assertMethodsDontPanic calls every exported method of x with zero-value arguments, x itself for arguments of
// x's type (e.g. Player.IsSpottedBy(other)).
func assertMethodsDontPanic(t *testing.T, x any) {
	t.Helper()

	v := reflect.ValueOf(x)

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

		assert.NotPanics(t, func() { method.Call(args) }, "%T.%s()", x, v.Type().Method(i).Name)
	}
}
