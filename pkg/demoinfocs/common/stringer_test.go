package common

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnumStrings(t *testing.T) {
	tests := []struct {
		value fmt.Stringer
		want  string
	}{
		{TeamCounterTerrorists, "CounterTerrorists"},
		{Team(9), "Team(9)"},
		{EqClassGrenade, "Grenade"},
		{ZoomFull, "Full"},
		{HostageStateBeingCarried, "BeingCarried"},
		{ButtonNone, "None"},
		{ButtonAttack | ButtonJump | ButtonLookAtWeapon, "Attack|Jump|LookAtWeapon"},
		{ButtonDuck | 0x40, "Duck|0x40"},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.value.String())
	}
}
