package demoinfocs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// PlayerPawnEntity() keeps the pawn it found. This follows a player through everything that changes its pawn, and
// compares with a new Player of the same controller, which has nothing kept.
func TestPlayerPawnEntity_Kept(t *testing.T) {
	const (
		controllerID            = 1
		ownID, botID, observer  = 5, 6, 7
		invalid                 = uint64(constants.InvalidEntityHandleSource2)
		controllerClass         = "CCSPlayerController"
		pawnClass, observeClass = "CCSPlayerPawn", "CCSObserverPawn"
	)

	p := newParser()
	stParser := stfake.NewParser(controllerClass, pawnClass, observeClass)
	stParser.OnEntity(p.onEntity)

	entity := func(class string, id, serial int, props ...stfake.Prop) *st.Entity {
		return stfake.New(stfake.Spec{Parser: stParser, Class: class, ID: id, Serial: serial, Props: props})
	}
	pawn := func(id, serial int) *st.Entity {
		return entity(pawnClass, id, serial, stfake.P("m_iHealth", int32(100)))
	}
	handle := func(id, serial int) uint64 { return uint64(serial<<constants.MaxEdictBitsSource2 | id) }
	handles := func(pawn, playerPawn uint64) []stfake.Prop {
		return []stfake.Prop{stfake.P("m_hPawn", pawn), stfake.P("m_hPlayerPawn", playerPawn)}
	}
	newController := func(pawn, playerPawn uint64) *st.Entity {
		return entity(controllerClass, controllerID, 1, append([]stfake.Prop{stfake.P("m_iFirst", int32(0))},
			append(handles(pawn, playerPawn), stfake.P("m_iLast", int32(0)))...)...)
	}

	controller := newController(invalid, invalid)
	stfake.Create(controller)

	pl := csNewPlayer(p.demoInfoProvider)
	csPlayer(pl).Entity = controller

	check := func(step string, own, acting *st.Entity) {
		t.Helper()

		fresh := csNewPlayer(p.demoInfoProvider)
		csPlayer(fresh).Entity = csPlayer(pl).Entity

		for range 2 { // the second call returns the kept pawn
			assert.Same(t, own, pl.PlayerPawnEntity(), step)
			assert.Same(t, own, fresh.PlayerPawnEntity(), step)
			assert.Same(t, acting, csbridge.ActingPawn(pl), step)
		}
	}

	check("connected without a pawn", nil, nil)

	stfake.Update(controller, handles(handle(ownID, 1), handle(ownID, 1))...)
	check("the pawn doesn't exist yet", nil, nil)

	own, bot := pawn(ownID, 1), pawn(botID, 1)
	stfake.Create(own)
	stfake.Create(bot)
	stfake.Create(entity(observeClass, observer, 1))
	check("spawned", own, own)

	stfake.Update(own, stfake.P("m_iHealth", int32(0)))
	stfake.Update(controller, stfake.P("m_hPawn", handle(observer, 1)))
	check("dead, observing", own, own)

	stfake.Update(controller, stfake.P("m_hPawn", handle(botID, 1)))
	check("took a bot over", own, bot)

	stfake.Update(controller, stfake.P("m_hPawn", handle(ownID, 1)))
	stfake.Update(own, stfake.P("m_iHealth", int32(100)))
	check("respawned with the same pawn", own, own)

	stfake.Leave(own)
	check("the pawn left the PVS", own, own)

	stfake.Update(own, stfake.P("m_iHealth", int32(90)))
	check("the pawn is back in the PVS", own, own)

	own.OnDestroy(func() { check("the pawn is being deleted, it's still listed", own, own) })
	stfake.Destroy(own)
	check("the pawn is deleted", nil, nil)

	stfake.Update(own, stfake.P("m_iHealth", int32(80)))
	check("an update of a deleted pawn doesn't list it again", nil, nil)

	own2 := pawn(ownID, 2)
	stfake.Create(own2)
	check("a new pawn at the index, the handles are of the old one", nil, nil)

	stfake.Update(controller, handles(handle(ownID, 2), handle(ownID, 2))...)
	check("respawned with a new pawn", own2, own2)

	stfake.Replace(own2)

	own3 := pawn(ownID, 2)
	stfake.Create(own3)
	check("the pawn is replaced, with the same handle", own3, own3)

	// the parser deletes nothing before it if only the class differs
	stfake.Create(entity(observeClass, ownID, 2))
	check("the handle's entity is re-created with another class", nil, nil)

	stfake.Update(controller, handles(handle(botID, 1), handle(botID, 1))...)
	check("the bot's pawn is the own one", bot, bot)

	var before, after *st.Entity

	controller.Property("m_iFirst").OnUpdate(func(st.PropertyValue) { before = pl.PlayerPawnEntity() })
	controller.Property("m_iLast").OnUpdate(func(st.PropertyValue) { after = pl.PlayerPawnEntity() })
	stfake.Create(pawn(ownID, 3))
	stfake.Update(controller, append(handles(handle(ownID, 3), handle(ownID, 3)),
		stfake.P("m_iFirst", int32(1)), stfake.P("m_iLast", int32(1)))...)
	assert.Same(t, bot, before, "in the middle of the controller's update, before the handles")
	assert.Same(t, p.gameState.entities[ownID], after, "after them")
	check("after the update", after, after)

	stfake.Update(controller, stfake.P("m_hPawn", invalid))
	check("no pawn at all", nil, nil)

	// the kept pawn is of another controller, both are at the same version
	csPlayer(pl).Entity = newController(handle(ownID, 3), handle(ownID, 3))
	check("reconnected", after, after)

	csPlayer(pl).Entity = newController(handle(botID, 1), handle(botID, 1))
	check("reconnected with another pawn", bot, bot)

	csPlayer(pl).Entity = nil
	check("the controller was taken over", nil, nil)
}
