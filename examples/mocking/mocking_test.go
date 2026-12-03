package mocking

import (
	"errors"
	"testing"
	"testing/iotest"

	assert "github.com/stretchr/testify/assert"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

func TestKillCollector(t *testing.T) {
	kill1 := kill(cs.EqAK47)
	kill2 := kill(cs.EqScout)
	kill3 := kill(cs.EqAUG)

	var c killCollector

	c.handleKill(kill1)
	c.handleKill(kill2)
	c.handleKill(kill3)

	assert.Equal(t, []events.Kill{kill1, kill2, kill3}, c.kills)
}

func kill(wep cs.EquipmentType) events.Kill {
	return events.Kill{
		Killer: new(cs.Player),
		Weapon: cstest.Equipment(wep),
		Victim: new(cs.Player),
	}
}

func TestCollectKillsError(t *testing.T) {
	expectedErr := errors.New("test error")
	p := demoinfocs.NewParser(iotest.ErrReader(expectedErr))

	kills, actualErr := collectKills(t.Context(), p)

	assert.Nil(t, kills)
	assert.ErrorIs(t, actualErr, expectedErr)
}
