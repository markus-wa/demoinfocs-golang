package common

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// Fails when a Button* constant is added to common.go without an entry in buttonNames.
func TestButtonBitMask_String_NamesEveryButton(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "common.go", nil, 0)
	require.NoError(t, err)

	checked := 0

	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 || !strings.HasPrefix(spec.Names[0].Name, "Button") {
			return true
		}

		lit, ok := spec.Values[0].(*ast.BasicLit)
		require.True(t, ok, spec.Names[0].Name)

		v, err := strconv.ParseUint(lit.Value, 0, 64)
		require.NoError(t, err)

		assert.Equal(t, strings.TrimPrefix(spec.Names[0].Name, "Button"), ButtonBitMask(v).String())

		checked++

		return true
	})

	assert.NotZero(t, checked)
}
