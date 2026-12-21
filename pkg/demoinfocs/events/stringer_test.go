package events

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
		{RoundEndReasonBombDefused, "BombDefused"},
		{MVPReasonBombPlanted, "BombPlanted"},
		{BombsiteA, "A"},
		{BombsiteUnknown, "Unknown"},
		{HitGroupHead, "Head"},
		{HitGroupGear, "Gear"},
		{HitGroup(9), "HitGroup(9)"},
		{WarnTypeUnknownGrenadeModel, "UnknownGrenadeModel"},
		{WarnTypeRankUpdateUnknownPlayer, "RankUpdateUnknownPlayer"},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.value.String())
	}
}
