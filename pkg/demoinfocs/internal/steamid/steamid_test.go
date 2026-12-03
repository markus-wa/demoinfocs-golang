package steamid

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse32(t *testing.T) {
	for _, s := range []string{"STEAM_0:1:26343269", "STEAM_1:1:26343269", "STEAM_5:1:26343269", "[U:1:52686539]"} {
		t.Run(s, func(t *testing.T) {
			id, err := Parse32(s)

			require.NoError(t, err)
			assert.Equal(t, uint32(52686539), id)
		})
	}
}

func TestParse32_Error(t *testing.T) {
	for _, s := range []string{
		"",
		"STEAM_0:1:a",
		"STEAM_0:b:21643603",
		"STEAM_0:2:21643603",
		"STEAM_0:b",
		"STEAM_0:1:2:3",
		"STEAM_foo:1:5",
		"STEAM_6:1:5",
		"STEAM_:1:5",
		"[U:1:a]",
		"[U:1:52686539",
		"U:1:52686539]",
		"[G:1:52686539]",
		"[U:1:4294967296]",
		"52686539",
	} {
		t.Run(s, func(t *testing.T) {
			id, err := Parse32(s)

			assert.Error(t, err)
			assert.Equal(t, uint32(0), id)
		})
	}
}

func TestTo64(t *testing.T) {
	assert.Equal(t, uint64(76561198012952267), To64(52686539))
}

func TestTo32(t *testing.T) {
	assert.Equal(t, uint32(52686539), To32(76561198012952267))
}
