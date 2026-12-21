package demoinfocs_test

import (
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/sendtables"
)

// Entities without a CBodyComponent (controllers, team entities, ...) have no position properties.
// See https://github.com/markus-wa/demoinfocs-golang/issues/879
func TestEntityPosition_WithoutBodyComponent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test due to -short flag")
	}

	t.Parallel()

	f := openFile(t, s2DemPath)
	defer mustClose(t, f)

	p := demoinfocs.NewParser(f)

	var withoutBody int

	p.RegisterEventHandler(func(events.DataTablesParsed) {
		for _, sc := range p.ServerClasses().All() {
			sc.OnEntityCreated(func(e st.Entity) {
				pos := e.Position()

				if e.Property("CBodyComponent.m_cellX") != nil {
					e.OnPositionUpdate(func(r3.Vector) {})

					return
				}

				withoutBody++

				assert.Equal(t, r3.Vector{}, pos, e.ServerClass().Name())
				e.OnPositionUpdate(func(r3.Vector) { t.Errorf("position update on %s", e.ServerClass().Name()) })
			})
		}
	})

	require.NoError(t, p.ParseToEnd())
	assert.Positive(t, withoutBody, "the demo needs entities without a CBodyComponent")
}
