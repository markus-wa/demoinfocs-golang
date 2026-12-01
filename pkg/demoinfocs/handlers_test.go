package demoinfocs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

func TestOn_DeliversUntilUnregistered(t *testing.T) {
	p := newParser()

	var got []events.Kill

	unregister := On(p, func(e events.Kill) {
		got = append(got, e)
	})

	p.eventDispatcher.Dispatch(events.Kill{PenetratedObjects: 1})
	unregister()
	p.eventDispatcher.Dispatch(events.Kill{PenetratedObjects: 2})

	assert.Equal(t, []events.Kill{{PenetratedObjects: 1}}, got)
}

func TestOn_InterfaceAndAny(t *testing.T) {
	p := newParser()

	var (
		bombEvents []events.BombEventIf
		all        []any
	)

	On(p, func(e events.BombEventIf) { bombEvents = append(bombEvents, e) })
	On(p, func(e any) { all = append(all, e) })

	p.eventDispatcher.Dispatch(events.BombPlanted{})
	p.eventDispatcher.Dispatch(events.Kill{})

	assert.Equal(t, []events.BombEventIf{events.BombPlanted{}}, bombEvents)
	assert.Equal(t, []any{events.BombPlanted{}, events.Kill{}}, all)
}

func TestOnNetMessage_DeliversUntilUnregistered(t *testing.T) {
	p := newParser()

	first := &msg.CNETMsg_Tick{}

	var got []*msg.CNETMsg_Tick

	unregister := OnNetMessage(p, func(m *msg.CNETMsg_Tick) {
		got = append(got, m)
	})

	p.msgDispatcher.Dispatch(first)
	unregister()
	p.msgDispatcher.Dispatch(&msg.CNETMsg_Tick{})

	require.Len(t, got, 1)
	assert.Same(t, first, got[0])
}

func TestOn_PointerEventPanics(t *testing.T) {
	p := newParser()

	assert.PanicsWithValue(t,
		"demoinfocs.On: events are delivered by value, use func(events.Kill) instead of func(*events.Kill)",
		func() { On(p, func(*events.Kill) {}) })
}
