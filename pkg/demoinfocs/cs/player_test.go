package cs

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/csbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestPlayerActiveWeapon(t *testing.T) {
	pl := playerWithPawnProperty("m_pWeaponServices.m_hActiveWeapon", st.PropertyValue{Any: uint64(3)})
	knife := newEquipment(nil, nil, EqKnife, UniqueID(1))
	glock := newEquipment(nil, nil, EqGlock, UniqueID(2))
	ak47 := newEquipment(nil, nil, EqAK47, UniqueID(3))
	provider := pl.demoInfoProvider.(demoInfoProviderMock)
	provider.weapons = map[int]*Equipment{1: knife, 2: glock, 3: ak47}
	pl.demoInfoProvider = provider

	assert.Equal(t, 3, pl.activeWeaponID(), "Should return active weapon entity ID")
	assert.Equal(t, ak47, pl.ActiveWeapon(), "Should have AK-47 equipped")
}

func TestPlayerActiveWeapon_NilPawn(t *testing.T) {
	pl := playerAtTick(0)

	assert.Equal(t, 0, pl.activeWeaponID())
	assert.Nil(t, pl.ActiveWeapon())
}

func TestPlayerActiveWeapon_MissingProperty(t *testing.T) {
	pl := playerWithPawnProperties(nil)

	assert.NotPanics(t, func() {
		assert.Equal(t, 0, pl.activeWeaponID())
		assert.Nil(t, pl.ActiveWeapon())
	})
}

func TestPlayerActiveWeapon_NilPropertyValue(t *testing.T) {
	pl := playerWithPawnProperty("m_pWeaponServices.m_hActiveWeapon", st.PropertyValue{Any: nil})

	assert.NotPanics(t, func() {
		assert.Equal(t, 0, pl.activeWeaponID())
		assert.Nil(t, pl.ActiveWeapon())
	})
}

func TestPlayerActiveWeapon_InvalidHandle(t *testing.T) {
	pl := playerWithPawnProperty("m_pWeaponServices.m_hActiveWeapon",
		st.PropertyValue{Any: uint64(constants.InvalidEntityHandleSource2)})

	assert.Equal(t, 0, pl.activeWeaponID())
	assert.Nil(t, pl.ActiveWeapon())
}

func TestPlayerWeapons(t *testing.T) {
	knife := newEquipment(nil, nil, EqKnife, UniqueID(1))
	glock := newEquipment(nil, nil, EqGlock, UniqueID(2))
	ak47 := newEquipment(nil, nil, EqAK47, UniqueID(3))

	pl := playerWithPawnProperties([]fakeProp{
		{propName: constants.PlayerWeaponsProp, value: st.PropertyValue{Any: make([]any, 5)}},
		{propName: constants.PlayerWeaponsProp + ".0000", value: st.PropertyValue{Any: uint64(30)}},
		{propName: constants.PlayerWeaponsProp + ".0001", value: st.PropertyValue{Any: uint64(1)}},
		{propName: constants.PlayerWeaponsProp + ".0002", value: st.PropertyValue{Any: uint64(constants.InvalidEntityHandleSource2)}},
		{propName: constants.PlayerWeaponsProp + ".0003", value: st.PropertyValue{Any: uint64(2)}},
		{propName: constants.PlayerWeaponsProp + ".0004", value: st.PropertyValue{Any: uint64(4)}}, // no weapon known
	})
	provider := pl.demoInfoProvider.(demoInfoProviderMock)
	provider.weapons = map[int]*Equipment{1: knife, 2: glock, 30: ak47}
	pl.demoInfoProvider = provider

	assert.Equal(t, []*Equipment{knife, glock, ak47}, pl.Weapons(), "sorted by entity-ID")
	assert.Nil(t, playerAtTick(0).Weapons(), "no pawn")
}

// Reading the weapons of all players every frame is common, so Weapons() only allocates its result.
//
//nolint:paralleltest // AllocsPerRun
func TestPlayerWeapons_AllocatesResultOnly(t *testing.T) {
	pl := playerWithPawnProperty(constants.PlayerWeaponsProp, st.PropertyValue{Any: []any{uint64(2), uint64(1)}})
	provider := pl.demoInfoProvider.(demoInfoProviderMock)
	provider.weapons = map[int]*Equipment{1: newEquipment(nil, nil, EqKnife, 1), 2: newEquipment(nil, nil, EqGlock, 2)}
	pl.demoInfoProvider = provider

	require.Len(t, pl.Weapons(), 2)
	assert.InDelta(t, 1, testing.AllocsPerRun(100, func() { pl.Weapons() }), 0)
}

func TestPlayer_Team(t *testing.T) {
	ct := newTeamState(TeamCounterTerrorists, nil, demoInfoProviderMock{}, nil)
	pl := playerWithProperty("m_iTeamNum", st.PropertyValue{Any: uint64(TeamCounterTerrorists)})
	pl.demoInfoProvider = demoInfoProviderMock{teamStates: map[Team]*TeamState{TeamCounterTerrorists: &ct}}

	assert.Equal(t, TeamCounterTerrorists, pl.Team())
	assert.Same(t, &ct, pl.TeamState())

	noController := newPlayer(demoInfoProviderMock{})
	assert.Equal(t, TeamUnassigned, noController.Team())
	assert.Nil(t, noController.TeamState())
}

func TestPlayer_IsBot(t *testing.T) {
	assert.True(t, new(Player).IsBot())
	assert.False(t, (&Player{state: csbridge.PlayerState{SteamID64: 76561198012952267}}).IsBot())
}

func TestPlayer_IsConnected(t *testing.T) {
	const id = 2

	connected := func(state any) *Player {
		ctl := stfake.NewEntity(id, stfake.P("m_iConnected", state))

		return &Player{
			state:            csbridge.PlayerState{Entity: ctl, EntityID: id},
			demoInfoProvider: demoInfoProviderMock{entitiesByHandle: map[uint64]*st.Entity{id: ctl}},
		}
	}

	assert.True(t, connected(uint32(0)).IsConnected())
	assert.False(t, connected(uint32(8)).IsConnected(), "disconnected")
	assert.False(t, connected(nil).IsConnected(), "no value yet")

	destroyed := connected(uint32(0))
	destroyed.demoInfoProvider = demoInfoProviderMock{}
	assert.False(t, destroyed.IsConnected(), "controller destroyed")

	assert.False(t, newPlayer(demoInfoProviderMock{}).IsConnected(), "no controller")

	noProp := stfake.NewEntity(id)
	assert.False(t, (&Player{
		state:            csbridge.PlayerState{Entity: noProp, EntityID: id},
		demoInfoProvider: demoInfoProviderMock{entitiesByHandle: map[uint64]*st.Entity{id: noProp}},
	}).IsConnected(), "controller without m_iConnected")
}

func TestPlayer_IsDefusing(t *testing.T) {
	assert.True(t, playerWithPawnProperty("m_bIsDefusing", st.PropertyValue{Any: true}).IsDefusing())
	assert.False(t, playerAtTick(0).IsDefusing(), "no pawn")
}

// playerWithActiveWeapon returns a player whose active weapon has the given properties.
func playerWithActiveWeapon(props ...stfake.Prop) *Player {
	const weaponHandle = 5

	pl := playerWithPawnProperty("m_pWeaponServices.m_hActiveWeapon", st.PropertyValue{Any: uint64(weaponHandle)})
	pl.demoInfoProvider.(demoInfoProviderMock).entitiesByHandle[weaponHandle] = stfake.NewEntity(weaponHandle, props...)

	return pl
}

func TestPlayer_IsPlanting(t *testing.T) {
	assert.True(t, playerWithActiveWeapon(stfake.P("m_bStartedArming", true)).IsPlanting())
	assert.False(t, playerWithActiveWeapon(stfake.P("m_bStartedArming", false)).IsPlanting())
	assert.False(t, playerWithActiveWeapon(stfake.P("m_bInReload", true)).IsPlanting(), "not the C4")
	assert.False(t, playerAtTick(0).IsPlanting(), "no pawn")
}

func TestPlayer_IsReloading(t *testing.T) {
	assert.True(t, playerWithActiveWeapon(stfake.P("m_bInReload", true)).IsReloading())
	assert.False(t, playerWithActiveWeapon(stfake.P("m_bInReload", false)).IsReloading())
	assert.False(t, playerWithActiveWeapon().IsReloading(), "weapon without the property")
	assert.False(t, playerWithPawnProperty("m_pWeaponServices.m_hActiveWeapon", st.PropertyValue{Any: uint64(7)}).IsReloading(),
		"active weapon entity unknown")
	assert.False(t, playerAtTick(0).IsReloading(), "no pawn")
}

func TestPlayerAlive(t *testing.T) {
	pl := playerWithPawnProperty("m_iHealth", st.PropertyValue{Any: int32(100)})

	assert.Equal(t, true, pl.IsAlive(), "Should be alive")

	pl = playerWithPawnProperty("m_iHealth", st.PropertyValue{Any: int32(1)})
	assert.Equal(t, true, pl.IsAlive(), "Should be alive")

	pl = playerWithPawnProperties([]fakeProp{
		{propName: "m_iHealth", value: st.PropertyValue{Any: int32(0)}},
		{propName: "m_lifeState", value: st.PropertyValue{Any: uint64(2)}},
	})
	assert.Equal(t, false, pl.IsAlive(), "Should be dead")

	pl = playerWithPawnProperties([]fakeProp{
		{propName: "m_iHealth", value: st.PropertyValue{Any: int32(-10)}},
		{propName: "m_lifeState", value: st.PropertyValue{Any: uint64(2)}},
	})
	assert.Equal(t, false, pl.IsAlive(), "Should be dead")
}

// m_hPlayerPawn may resolve to an entity that isn't a pawn (#781). EntityByHandle checks the serial number.
func TestPlayer_PlayerPawnEntity_NotAPawn(t *testing.T) {
	const handle = uint64(1)

	pl := &Player{
		state: csbridge.PlayerState{Entity: stfake.NewEntity(2,
			stfake.P("m_hPawn", handle),
			stfake.P("m_hPlayerPawn", handle),
			stfake.P("m_bPawnIsAlive", false),
		)},
		demoInfoProvider: demoInfoProviderMock{entitiesByHandle: map[uint64]*st.Entity{
			handle: stfake.New(stfake.Spec{Class: "CBaseModelEntity", ID: 1}),
		}},
	}

	assert.Nil(t, pl.PlayerPawnEntity())
	assert.NotPanics(t, func() { assert.False(t, pl.IsAlive()) })
}

// The controller may have the handles, but no value for one of them yet.
func TestPlayer_PlayerPawnEntity_HandleWithoutValue(t *testing.T) {
	const handle = uint64(1)

	for _, missing := range []string{"m_hPawn", "m_hPlayerPawn"} {
		t.Run(missing, func(t *testing.T) {
			pawn := stfake.NewPawn(1)
			controller := stfake.NewEntity(2, stfake.P("m_hPawn", handle), stfake.P("m_hPlayerPawn", handle))
			pl := &Player{
				state:            csbridge.PlayerState{Entity: controller},
				demoInfoProvider: demoInfoProviderMock{entitiesByHandle: map[uint64]*st.Entity{handle: pawn}},
			}

			stfake.Set(controller, stfake.P(missing, nil))
			assert.Nil(t, pl.PlayerPawnEntity())

			stfake.Set(controller, stfake.P(missing, handle))
			assert.Same(t, pawn, pl.PlayerPawnEntity())
		})
	}
}

// flashedPlayer returns a player at the given in-game tick whose pawn's m_flFlashDuration is duration,
// flashed at flashTick.
func flashedPlayer(tickRate float64, tick int, duration float32, flashTick int) *Player {
	pl := playerWithPawnProperty("m_flFlashDuration", st.PropertyValue{Any: duration})
	provider := pl.demoInfoProvider.(demoInfoProviderMock)
	provider.tickRate, provider.ingameTick = tickRate, tick
	pl.demoInfoProvider = provider
	pl.state.FlashTick = flashTick

	return pl
}

func TestPlayerFlashed(t *testing.T) {
	assert.False(t, playerAtTick(128).IsBlinded(), "Should not be flashed")
	assert.True(t, flashedPlayer(128, 128, 2.3, 50).IsBlinded(), "Should be flashed")
}

func TestPlayer_IsBlinded_Over(t *testing.T) {
	assert.False(t, flashedPlayer(128, 128*3, 1.9, 128).IsBlinded(), "Should not be flashed")
}

func TestPlayer_BlindDuration(t *testing.T) {
	// m_flFlashDuration is a float32, the nearest one to 2.3 is 2.2999999523162841796875
	assert.Equal(t, 2299999952*time.Nanosecond, flashedPlayer(128, 0, 2.3, 0).BlindDuration())
	assert.Zero(t, flashedPlayer(128, 128*3, 2.3, 0).BlindDuration(), "flash is over")
	assert.Zero(t, playerAtTick(0).BlindDuration(), "no pawn")
}

// After death m_hPawn is the CCSObserverPawn, but the own pawn (m_hPlayerPawn) still carries the flash.
func TestPlayer_BlindDuration_Dead(t *testing.T) {
	const ownPawn, observerPawn = 1, 3

	pl := &Player{
		state: csbridge.PlayerState{Entity: stfake.NewEntity(2,
			stfake.P("m_hPawn", uint64(observerPawn)),
			stfake.P("m_hPlayerPawn", uint64(ownPawn)),
		), FlashTick: 50},
		demoInfoProvider: demoInfoProviderMock{tickRate: 128, ingameTick: 128, entitiesByHandle: map[uint64]*st.Entity{
			ownPawn:      stfake.NewPawn(ownPawn, stfake.P("m_flFlashDuration", float32(2.3))),
			observerPawn: stfake.New(stfake.Spec{Class: "CCSObserverPawn", ID: observerPawn}),
		}},
	}

	assert.Equal(t, 2299999952*time.Nanosecond, pl.BlindDuration())
	assert.True(t, pl.IsBlinded())
}

// During a bot take-over the human (m_hPawn = the bot's pawn, m_hPlayerPawn = its own, dead pawn) and the bot
// (m_hPawn = an observer pawn, m_hPlayerPawn = its own pawn, the one being driven) both have the weapons and weapon
// state of the driven pawn: CS2 credits the human for its hits and kills.
func TestPlayer_BotTakeOver(t *testing.T) {
	const humanPawn, botPawn, observerPawn, humanWeapon, botWeapon = 1, 3, 4, 5, 6

	pawn := func(id int, flashDuration float32, defusing bool, weapon uint64, flashbangs uint64) *st.Entity {
		props := []stfake.Prop{
			stfake.P("m_flFlashDuration", flashDuration),
			stfake.P("m_bIsDefusing", defusing),
			stfake.P("m_pWeaponServices.m_hActiveWeapon", weapon),
			stfake.P("m_pWeaponServices.m_iAmmo.0014", flashbangs),
			stfake.P(constants.PlayerWeaponsProp, make([]any, 1)),
			stfake.P(constants.PlayerWeaponSlotProps[0], weapon),
		}

		return stfake.NewPawn(id, props...)
	}
	weaponEntity := func(id int, active bool) *st.Entity {
		return stfake.NewEntity(id, stfake.P("m_bStartedArming", active), stfake.P("m_bInReload", active))
	}
	ak47 := newEquipment(nil, nil, EqAK47, UniqueID(1))
	provider := demoInfoProviderMock{
		entitiesByHandle: map[uint64]*st.Entity{
			humanPawn:    pawn(humanPawn, 0, false, humanWeapon, 0),
			botPawn:      pawn(botPawn, 4.5, true, botWeapon, 2),
			observerPawn: stfake.New(stfake.Spec{Class: "CCSObserverPawn", ID: observerPawn}),
			humanWeapon:  weaponEntity(humanWeapon, false),
			botWeapon:    weaponEntity(botWeapon, true),
		},
		weapons: map[int]*Equipment{humanWeapon: newEquipment(nil, nil, EqKnife, UniqueID(2)), botWeapon: ak47},
	}
	player := func(id int, pawnHandle, playerPawnHandle uint64) *Player {
		return &Player{
			state: csbridge.PlayerState{Entity: stfake.NewEntity(id,
				stfake.P("m_hPawn", pawnHandle),
				stfake.P("m_hPlayerPawn", playerPawnHandle),
			)},
			demoInfoProvider: provider,
		}
	}

	for name, pl := range map[string]*Player{
		"human": player(10, botPawn, humanPawn),
		"bot":   player(11, observerPawn, botPawn),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, []*Equipment{ak47}, pl.Weapons())
			assert.Same(t, ak47, pl.ActiveWeapon())
			assert.Equal(t, 2, pl.FlashbangCount())
			assert.Equal(t, 4500*time.Millisecond, pl.BlindDuration())
			assert.True(t, pl.IsDefusing())
			assert.True(t, pl.IsPlanting())
			assert.True(t, pl.IsReloading())
		})
	}
}

func TestPlayer_BlindDurationRemaining_Default(t *testing.T) {
	pl := newPlayer(mockDemoInfoProvider(0, 128))

	assert.Equal(t, time.Duration(0), pl.BlindDurationRemaining())
}

func TestPlayer_BlindDurationRemaining(t *testing.T) {
	pl := flashedPlayer(128, 32*5, 3, 128)

	assert.Equal(t, 2750*time.Millisecond, pl.BlindDurationRemaining())
}

func TestPlayer_BlindDurationRemaining_Zero(t *testing.T) {
	pl := flashedPlayer(128, 128*4, 3, 128)

	assert.Equal(t, time.Duration(0), pl.BlindDurationRemaining())
}

func TestPlayer_BlindDurationRemaining_Over(t *testing.T) {
	pl := flashedPlayer(128, 128*4, 1, 128)

	assert.Equal(t, time.Duration(0), pl.BlindDurationRemaining())
}

func TestPlayer_BlindDurationRemaining_Fallback(t *testing.T) {
	pl := flashedPlayer(0, 128, 2.7, 128*3)

	// the nearest float32 to 2.7 is 2.7000000476837158203125
	assert.Equal(t, 2700000047*time.Nanosecond, pl.BlindDurationRemaining())
}

func TestPlayer_IsSpottedBy_HasSpotted_True(t *testing.T) {
	pl := playerWithPawnProperties([]fakeProp{
		{propName: "m_bSpottedByMask.0000", value: st.PropertyValue{Any: uint64(2)}},
	})
	pl.state.EntityID = 1

	other := playerAtTick(0)
	other.state.EntityID = 2

	assert.True(t, pl.IsSpottedBy(other))
	assert.True(t, other.HasSpotted(pl))
}

func TestPlayer_IsSpottedBy_HasSpotted_False(t *testing.T) {
	pl := playerWithPawnProperties([]fakeProp{
		{propName: "m_bSpottedByMask.0000", value: st.PropertyValue{Any: uint64(0)}},
	})
	pl.state.EntityID = 1

	other := playerAtTick(0)
	other.state.EntityID = 2

	assert.False(t, pl.IsSpottedBy(other))
	assert.False(t, other.HasSpotted(pl))
}

func TestPlayer_IsSpottedBy_HasSpotted_BitOver32(t *testing.T) {
	pl := playerWithPawnProperties([]fakeProp{
		{propName: "m_bSpottedByMask.0001", value: st.PropertyValue{Any: uint64(1)}},
	})
	pl.state.EntityID = 1

	other := playerAtTick(0)
	other.state.EntityID = 33

	assert.True(t, pl.IsSpottedBy(other))
	assert.True(t, other.HasSpotted(pl))
}

// The parser warns about missing properties, not about ones without a value.
func TestPlayer_NoValueOrMissing(t *testing.T) {
	assertReadsZero := func(pawnProps []fakeProp, weaponProps []stfake.Prop, wantMissing ...string) {
		t.Helper()

		const weaponHandle = 5

		var missing []string

		pl := playerWithPawnProperties(append(pawnProps,
			fakeProp{propName: constants.ActiveWeaponProp, value: st.PropertyValue{Any: uint64(weaponHandle)}}))
		provider := pl.demoInfoProvider.(demoInfoProviderMock)
		provider.entitiesByHandle[weaponHandle] = stfake.NewEntity(weaponHandle, weaponProps...)
		provider.missingProps = &missing
		pl.demoInfoProvider = provider

		assert.Zero(t, pl.FlashbangCount())
		assert.False(t, pl.IsSpottedBy(&Player{state: csbridge.PlayerState{EntityID: 32}}))
		assert.False(t, pl.IsSpottedBy(&Player{state: csbridge.PlayerState{EntityID: 33}}))
		assert.False(t, pl.IsPlanting())
		assert.False(t, pl.IsReloading())
		assert.Equal(t, wantMissing, missing)
	}

	assertReadsZero(
		[]fakeProp{{propName: "m_pWeaponServices.m_iAmmo.0014"}, {propName: "m_bSpottedByMask.0000"}, {propName: "m_bSpottedByMask.0001"}},
		[]stfake.Prop{stfake.P("m_bStartedArming", nil), stfake.P("m_bInReload", nil)},
	)
	assertReadsZero(nil, nil, // only the C4 has m_bStartedArming, so it isn't reported
		"m_pWeaponServices.m_iAmmo.0014", "m_bSpottedByMask.0000", "m_bSpottedByMask.0001", "m_bInReload")
}

// Events can have nil players.
func TestPlayer_NilPlayer(t *testing.T) {
	var pl *Player

	assert.Zero(t, pl.FlashbangCount())
	assert.False(t, pl.IsPlanting())
	assert.False(t, pl.IsReloading())
	assert.False(t, new(Player).IsSpottedBy(nil))
}

func TestPlayer_IsSpottedBy_EntityNull(t *testing.T) {
	pl := new(Player)
	pl.state.EntityID = 1
	other := new(Player)
	other.state.EntityID = 2

	assert.False(t, pl.IsSpottedBy(other))
	assert.False(t, other.HasSpotted(pl))
}

func TestPlayer_IsInBombZone(t *testing.T) {
	pl := playerWithPawnProperty("m_bInBombZone", st.PropertyValue{Any: true})

	assert.True(t, pl.IsInBombZone())
}

func TestPlayer_IsInBuyZone(t *testing.T) {
	pl := playerWithPawnProperty("m_bInBuyZone", st.PropertyValue{Any: true})

	assert.True(t, pl.IsInBuyZone())
}

func TestPlayer_IsWalking(t *testing.T) {
	pl := playerWithPawnProperty("m_bIsWalking", st.PropertyValue{Any: true})

	assert.True(t, pl.IsWalking())
}

func TestPlayer_IsScoped(t *testing.T) {
	pl := playerWithPawnProperty("m_bIsScoped", st.PropertyValue{Any: true})

	assert.True(t, pl.IsScoped())
}

func TestPlayer_IsAirborne_NilEntity(t *testing.T) {
	pl := playerWithProperty("m_hPawn", st.PropertyValue{Any: uint64(constants.InvalidEntityHandleSource2)})

	assert.False(t, pl.IsAirborne())
}

func TestPlayer_IsAirborne(t *testing.T) {
	pl := playerWithPawnProperty("m_hGroundEntity", st.PropertyValue{Any: uint64(0)})

	assert.False(t, pl.IsAirborne())

	pl = playerWithPawnProperty("m_hGroundEntity", st.PropertyValue{Any: uint64(constants.InvalidEntityHandleSource2)})

	assert.True(t, pl.IsAirborne())
}

func TestPlayer_IsDucking(t *testing.T) {
	pl := playerWithPawnProperties([]fakeProp{
		{propName: "m_fFlags", value: st.PropertyValue{Any: uint64(0)}},
		{propName: "m_pMovementServices.m_flDuckAmount", value: st.PropertyValue{Any: float32(0)}},
		{propName: "m_pMovementServices.m_bDesiresDuck", value: st.PropertyValue{Any: false}},
	})

	assert.False(t, pl.IsDucking())
	assert.True(t, pl.IsStanding())
	assert.False(t, pl.IsDuckingInProgress())
	assert.False(t, pl.IsUnDuckingInProgress())

	pl = playerWithPawnProperties([]fakeProp{
		{propName: "m_fFlags", value: st.PropertyValue{Any: uint64(4)}},
		{propName: "m_pMovementServices.m_flDuckAmount", value: st.PropertyValue{Any: float32(0.5)}},
		{propName: "m_pMovementServices.m_bDesiresDuck", value: st.PropertyValue{Any: false}},
	})

	assert.False(t, pl.IsDucking())
	assert.False(t, pl.IsStanding())
	assert.False(t, pl.IsDuckingInProgress())
	assert.True(t, pl.IsUnDuckingInProgress())

	pl = playerWithPawnProperties([]fakeProp{
		{propName: "m_fFlags", value: st.PropertyValue{Any: uint64(4)}},
		{propName: "m_pMovementServices.m_flDuckAmount", value: st.PropertyValue{Any: float32(0.5)}},
		{propName: "m_pMovementServices.m_bDesiresDuck", value: st.PropertyValue{Any: true}},
	})

	assert.False(t, pl.IsDucking())
	assert.False(t, pl.IsStanding())
	assert.True(t, pl.IsDuckingInProgress())
	assert.False(t, pl.IsUnDuckingInProgress())

	pl = playerWithPawnProperties([]fakeProp{
		{propName: "m_fFlags", value: st.PropertyValue{Any: uint64(2)}},
		{propName: "m_pMovementServices.m_flDuckAmount", value: st.PropertyValue{Any: float32(1)}},
		{propName: "m_pMovementServices.m_bDesiresDuck", value: st.PropertyValue{Any: true}},
	})

	assert.True(t, pl.IsDucking())
	assert.False(t, pl.IsStanding())
	assert.False(t, pl.IsDuckingInProgress())
	assert.False(t, pl.IsUnDuckingInProgress())
}

func TestPlayer_PositionEyes(t *testing.T) {
	basePosition := r3.Vector{X: 120.5, Y: -33.25, Z: 14}
	pl := playerWithPawnPositionAndProperties(basePosition, []fakeProp{
		{propName: "m_vecViewOffset.m_vecX", value: st.PropertyValue{Any: float32(1.5)}},
		{propName: "m_vecViewOffset.m_vecY", value: st.PropertyValue{Any: float32(-2.25)}},
		{propName: "m_vecViewOffset.m_vecZ", value: st.PropertyValue{Any: float32(64)}},
	})

	pos, ok := pl.PositionEyes()
	assert.True(t, ok)
	assert.Equal(t, r3.Vector{X: 122, Y: -35.5, Z: 78}, pos)
}

// Demos where the pawn does not also declare velocity components keep the
// un-prefixed view-offset names.
func TestPlayer_PositionEyes_BareComponentNames(t *testing.T) {
	basePosition := r3.Vector{X: 120.5, Y: -33.25, Z: 14}
	pl := playerWithPawnPositionAndProperties(basePosition, []fakeProp{
		{propName: "m_vecX", value: st.PropertyValue{Any: float32(1.5)}},
		{propName: "m_vecY", value: st.PropertyValue{Any: float32(-2.25)}},
		{propName: "m_vecZ", value: st.PropertyValue{Any: float32(64)}},
	})

	pos, ok := pl.PositionEyes()
	assert.True(t, ok)
	assert.Equal(t, r3.Vector{X: 122, Y: -35.5, Z: 78}, pos)
}

func TestPlayer_PositionEyes_FallsBackToPositionWhenOffsetUnavailable(t *testing.T) {
	basePosition := r3.Vector{X: -10, Y: 5, Z: 42}
	pl := playerWithPawnPositionAndProperties(basePosition, []fakeProp{
		{propName: "m_vecX", value: st.PropertyValue{Any: float32(0)}},
		{propName: "m_vecY", value: st.PropertyValue{Any: float32(0)}},
		{propName: "m_vecZ", value: st.PropertyValue{Any: nil}},
	})

	assert.NotPanics(t, func() {
		pos, ok := pl.PositionEyes()
		assert.False(t, ok)
		assert.Equal(t, basePosition, pos)
	})
}

func TestPlayer_PositionEyes_WithNilPawn_ReturnsZeroVector(t *testing.T) {
	pl := &Player{}

	assert.NotPanics(t, func() {
		pos, ok := pl.PositionEyes()
		assert.False(t, ok)
		assert.Equal(t, r3.Vector{}, pos)
	})
}

func TestPlayer_Velocity(t *testing.T) {
	pl := playerWithPawnPositionAndProperties(r3.Vector{}, []fakeProp{
		{propName: "m_vecVelocity.m_vecX", value: st.PropertyValue{Any: float32(250)}},
		{propName: "m_vecVelocity.m_vecY", value: st.PropertyValue{Any: float32(-130.5)}},
		{propName: "m_vecVelocity.m_vecZ", value: st.PropertyValue{Any: float32(0)}},
	})
	pl.demoInfoProvider = demoInfoProviderMock{
		entitiesByHandle: pl.demoInfoProvider.(demoInfoProviderMock).entitiesByHandle,
		networkProtocol:  constants.NetworkProtocolAnimGraph2,
	}

	assert.Equal(t, r3.Vector{X: 250, Y: -130.5, Z: 0}, pl.Velocity())
}

// velocityFixture is a player whose pawn position / tick can be changed between frames,
// to test the position delta fallback of Player.Velocity().
type velocityFixture struct {
	pl       *Player
	provider *demoInfoProviderMock
	pawnID   int
	pawn     *st.Entity // re-used across frames while pawnID doesn't change, set to nil to re-create the pawn
	pawnOfID int        // pawnID the pawn entity was created for
	pos      r3.Vector
	interp   uint64
	health   int32
	velocity *r3.Vector // networked m_vecVelocity, nil = declared but not populated (pre AnimGraph 2)
}

const velocityFixtureControllerID = 2 // pawn handle is 1

func newVelocityFixture(networkProtocol int) *velocityFixture {
	h := uint64(1)
	f := &velocityFixture{
		provider: &demoInfoProviderMock{
			tickRate:         64,
			networkProtocol:  networkProtocol,
			tracked:          &[]trackedRecorder{},
			entitiesByHandle: map[uint64]*st.Entity{},
		},
		pawnID: 1,
		health: 100,
	}

	controller := stfake.NewEntity(velocityFixtureControllerID,
		stfake.P("m_hPawn", h),
		stfake.P("m_hPlayerPawn", h),
	)

	// the controller must be found by its entity ID, otherwise the recorder stops (disconnect)
	f.provider.entitiesByHandle[velocityFixtureControllerID] = controller

	f.pl = &Player{
		state:            csbridge.PlayerState{Entity: controller, EntityID: velocityFixtureControllerID},
		demoInfoProvider: f.provider,
	}

	f.update()

	return f
}

// update rebuilds the fake pawn from the fixture's current state.
func (f *velocityFixture) update() {
	props := []stfake.Prop{
		stfake.Pos(f.pos),
		stfake.P("m_iHealth", f.health),
		stfake.P("m_lifeState", uint64(map[bool]int{true: 0, false: 2}[f.health > 0])),
		stfake.P("m_ubInterpolationFrame", f.interp),
	}

	if f.velocity != nil {
		props = append(props,
			stfake.P("m_vecVelocity.m_vecX", float32(f.velocity.X)),
			stfake.P("m_vecVelocity.m_vecY", float32(f.velocity.Y)),
			stfake.P("m_vecVelocity.m_vecZ", float32(f.velocity.Z)),
		)
	} else {
		// pre AnimGraph 2 demos declare the property, but it's never populated
		props = append(props,
			stfake.P("m_vecVelocity.m_vecX", nil),
			stfake.P("m_vecVelocity.m_vecY", nil),
			stfake.P("m_vecVelocity.m_vecZ", nil),
		)
	}

	if f.pawn == nil || f.pawnOfID != f.pawnID {
		f.pawn = stfake.NewPawn(f.pawnID, props...)
		f.pawnOfID = f.pawnID
	} else {
		stfake.Set(f.pawn, props...)
	}

	f.provider.entitiesByHandle[1] = f.pawn
}

// frame simulates a parsed frame with an entity snapshot at the given (server) tick with the given pawn position
// and returns the velocity as seen during that frame (e.g. by a FrameDone handler).
func (f *velocityFixture) frame(tick int, pos r3.Vector) r3.Vector {
	f.provider.snapshotTick = tick
	f.pos = pos

	return f.frameNoSnapshot(tick)
}

// frameNoSnapshot simulates a parsed frame without an entity snapshot (e.g. a user command frame of a POV demo),
// which may still advance the in-game tick.
func (f *velocityFixture) frameNoSnapshot(ingameTick int) r3.Vector {
	f.provider.ingameTick = ingameTick
	f.update()

	v := f.pl.Velocity()

	// end of frame: the parser runs the registered position recorders, dropping those that return false
	*f.provider.tracked = slices.DeleteFunc(*f.provider.tracked, func(r trackedRecorder) bool {
		return !r.record()
	})

	return v
}

func assertVectorInDelta(t *testing.T, expected, actual r3.Vector) {
	t.Helper()

	assert.InDelta(t, expected.X, actual.X, 1e-6)
	assert.InDelta(t, expected.Y, actual.Y, 1e-6)
	assert.InDelta(t, expected.Z, actual.Z, 1e-6)
}

func TestPlayer_Velocity_PositionDelta(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	// first frame of a player - no history, no spike
	assert.Equal(t, r3.Vector{}, f.frame(100, r3.Vector{X: 1000, Y: -2000, Z: 50}))

	// 3 ticks per frame (like older GOTV demos) at 64 tick: 12 units / (3/64 s) = 256 u/s
	assertVectorInDelta(t, r3.Vector{X: 256, Y: -128, Z: 0}, f.frame(103, r3.Vector{X: 1012, Y: -2006, Z: 50}))

	// 1 tick per frame
	assertVectorInDelta(t, r3.Vector{X: 192, Y: 0, Z: -64}, f.frame(104, r3.Vector{X: 1015, Y: -2006, Z: 49}))

	// standing still
	assert.Equal(t, r3.Vector{}, f.frame(105, r3.Vector{X: 1015, Y: -2006, Z: 49}))
}

// Positions are recorded lazily: the first Velocity() call registers the player (once) and returns zero.
func TestPlayer_Velocity_PositionDelta_LazyTracking(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	assert.Empty(t, *f.provider.tracked)

	f.provider.snapshotTick = 100
	assert.Equal(t, r3.Vector{}, f.pl.Velocity())
	assert.Equal(t, r3.Vector{}, f.pl.Velocity())

	require.Len(t, *f.provider.tracked, 1, "registered exactly once")
	assert.True(t, (*f.provider.tracked)[0].lazy)
}

// Demos with networked velocity never record positions.
func TestPlayer_Velocity_Networked_NoTracking(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2)
	v := r3.Vector{X: 1}
	f.velocity = &v
	f.update()

	assert.Equal(t, v, f.pl.Velocity())
	assert.Empty(t, *f.provider.tracked)
}

// demoinfocs.WithEagerVelocityTracking(true) registers players at creation (not lazily), only on older demos.
func TestNewPlayer_EagerPositionTracking(t *testing.T) {
	cases := []struct {
		name     string
		protocol int
		flag     bool
		tracked  bool
	}{
		{"flag on, old demo", constants.NetworkProtocolAnimGraph2 - 1, true, true},
		{"flag on, new demo", constants.NetworkProtocolAnimGraph2, true, false},
		{"flag off, old demo", constants.NetworkProtocolAnimGraph2 - 1, false, false},
		{"flag on, unknown protocol", 0, true, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tracked := []trackedRecorder{}
			newPlayer(demoInfoProviderMock{networkProtocol: c.protocol, eagerVelocityTracking: c.flag, tracked: &tracked})

			if c.tracked {
				require.Len(t, tracked, 1)
				assert.False(t, tracked[0].lazy)
			} else {
				assert.Empty(t, tracked)
			}
		})
	}
}

func TestPlayer_Velocity_PositionDelta_FrameWithoutTickAdvance(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frame(101, r3.Vector{X: 2}))

	// same tick again, delta must be computed against the last frame of an earlier tick, not divided by zero
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frame(101, r3.Vector{X: 2}))
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(102, r3.Vector{X: 3}))
}

// POV demos have user command frames that advance the in-game tick without an entity snapshot,
// and the in-game tick jitters against the snapshots' server ticks. Time is measured in server ticks.
func TestPlayer_Velocity_PositionDelta_FrameWithoutSnapshot(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frame(101, r3.Vector{X: 2}))

	// in-game tick advanced, but no snapshot - keep the last velocity instead of reporting a standstill
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frameNoSnapshot(102))
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frameNoSnapshot(103))

	// the next snapshot, one server tick later - regardless of the in-game tick
	f.provider.snapshotTick = 102
	f.pos = r3.Vector{X: 5}
	assertVectorInDelta(t, r3.Vector{X: 192}, f.frameNoSnapshot(103))
	assertVectorInDelta(t, r3.Vector{X: 192}, f.frameNoSnapshot(103))

	// the next snapshot doesn't update the pawn - standing still
	assert.Equal(t, r3.Vector{}, f.frame(103, r3.Vector{X: 5}))
	assert.Equal(t, r3.Vector{}, f.frameNoSnapshot(104))
}

// Events like WeaponFire are dispatched while a snapshot is applied, when the pawn's position may or may not be
// updated yet - the velocity between the last two samples is used then.
func TestPlayer_Velocity_PositionDelta_DuringSnapshot(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	// the next snapshot is being applied, the pawn isn't updated yet - not a standstill
	f.provider.snapshotTick = 102
	f.provider.processingSnapshot = true
	assertVectorInDelta(t, r3.Vector{X: 64}, f.pl.Velocity())

	// updated within the same snapshot - still the last value, consistently for all players
	f.pos = r3.Vector{X: 3}
	f.update()
	assertVectorInDelta(t, r3.Vector{X: 64}, f.pl.Velocity())

	// after the snapshot
	f.provider.processingSnapshot = false
	assertVectorInDelta(t, r3.Vector{X: 128}, f.frameNoSnapshot(102))
}

// The recorder skips the (relatively expensive) position lookup in frames without an entity snapshot.
func TestPlayer_RecordFramePosition_SkipsFramesWithoutSnapshot(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	history := f.pl.positionHistory

	f.pos = r3.Vector{X: 1000} // must not be looked up
	f.frameNoSnapshot(102)
	f.frameNoSnapshot(103)

	assert.Equal(t, history, f.pl.positionHistory)
}

func TestPlayer_Velocity_PositionDelta_NoValueOrMissing(t *testing.T) {
	velocity := func(before, after []stfake.Prop) (v r3.Vector, missing []string) {
		f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
		f.provider.missingProps = &missing
		pawn := stfake.NewPawn(1, append(before, stfake.Pos(r3.Vector{}))...)
		f.provider.entitiesByHandle[1] = pawn

		f.provider.snapshotTick = 100
		f.pl.recordFramePosition()

		f.provider.snapshotTick = 101
		stfake.Set(pawn, append(after, stfake.Pos(r3.Vector{X: 2}))...)

		return f.pl.Velocity(), missing
	}

	v, missing := velocity(
		[]stfake.Prop{stfake.P("m_lifeState", nil), stfake.P("m_ubInterpolationFrame", nil)},
		[]stfake.Prop{stfake.P("m_ubInterpolationFrame", uint64(0))},
	)
	assertVectorInDelta(t, r3.Vector{X: 128}, v)
	assert.Empty(t, missing)

	v, missing = velocity(nil, nil)
	assertVectorInDelta(t, r3.Vector{X: 128}, v)
	assert.Equal(t, []string{"m_lifeState", "m_ubInterpolationFrame", "m_ubInterpolationFrame"}, missing)
}

func TestPlayer_Velocity_PositionDelta_Teleport(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	// teleport flagged by m_ubInterpolationFrame, small enough to look like a plausible movement
	f.interp++
	assert.Equal(t, r3.Vector{}, f.frame(102, r3.Vector{X: 30}))

	// back to normal on the next frame
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(103, r3.Vector{X: 31}))

	// not flagged, but physically impossible (> sv_maxvelocity)
	assert.Equal(t, r3.Vector{}, f.frame(104, r3.Vector{X: 31 + 100}))
}

func TestPlayer_Velocity_PositionDelta_Respawn(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	// died this frame - the history is cleared at the end of it
	f.health = 0
	f.frame(102, r3.Vector{X: 2})
	assert.Equal(t, r3.Vector{}, f.frame(103, r3.Vector{X: 2}))

	// respawned elsewhere - first frame after respawn is zero, not a spike
	f.health = 100
	assert.Equal(t, r3.Vector{}, f.frame(104, r3.Vector{X: 50}))
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(105, r3.Vector{X: 51}))
}

func TestPlayer_Velocity_PositionDelta_PawnChanged(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	f.pawnID = 2
	assert.Equal(t, r3.Vector{}, f.frame(102, r3.Vector{X: 2}))
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(103, r3.Vector{X: 3}))
}

// A pawn destroyed and re-created in the same entity slot between two samples is a different pawn.
func TestPlayer_Velocity_PositionDelta_PawnRecreatedInSameSlot(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	f.pawn = nil // same ID, new entity
	assert.Equal(t, r3.Vector{}, f.frame(102, r3.Vector{X: 2}))
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(103, r3.Vector{X: 3}))
}

func TestPlayer_Velocity_PositionDelta_TickWentBackwards(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})

	assert.Equal(t, r3.Vector{}, f.frame(50, r3.Vector{X: 2}))
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(51, r3.Vector{X: 3}))
}

func TestPlayer_Velocity_PositionDelta_NoTickRate(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
	f.provider.tickRate = 0

	f.frame(100, r3.Vector{})
	assert.Equal(t, r3.Vector{}, f.frame(101, r3.Vector{X: 1}))
}

// Since AnimGraph 2 the networked value is used, even when it's zero (standing still) -
// the source must not depend on the value.
func TestPlayer_Velocity_AnimGraph2_UsesNetworkedValue(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2)
	f.velocity = &r3.Vector{X: 250, Y: -10, Z: 0}

	assertVectorInDelta(t, r3.Vector{X: 250, Y: -10}, f.frame(100, r3.Vector{}))
	assertVectorInDelta(t, r3.Vector{X: 250, Y: -10}, f.frame(101, r3.Vector{X: 3.9}))

	f.velocity = &r3.Vector{}
	assert.Equal(t, r3.Vector{}, f.frame(102, r3.Vector{X: 10}))
}

// If a demo after AnimGraph 2 doesn't populate m_vecVelocity for a pawn, fall back to the position delta.
func TestPlayer_Velocity_AnimGraph2_NotPopulated(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2)

	f.frame(100, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{Y: 128}, f.frame(101, r3.Vector{Y: 2}))
}

// Before AnimGraph 2 the property may hold stale values (e.g. on POV demos for non-recording players),
// they must be ignored.
func TestPlayer_Velocity_BeforeAnimGraph2_IgnoresNetworkedValue(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
	f.velocity = &r3.Vector{X: 999}

	f.frame(100, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{Y: 64}, f.frame(101, r3.Vector{Y: 1}))
}

// On POV demos before AnimGraph 2 the recording player's networked velocity is exact and used as-is,
// without recording positions.
func TestPlayer_Velocity_BeforeAnimGraph2_RecordingPlayer(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
	f.provider.pov = true
	f.provider.recordingSlot = velocityFixtureControllerID - 1
	f.velocity = &r3.Vector{X: 250, Y: -10}

	assertVectorInDelta(t, r3.Vector{X: 250, Y: -10}, f.frame(100, r3.Vector{}))
	assertVectorInDelta(t, r3.Vector{X: 250, Y: -10}, f.frame(101, r3.Vector{Y: 1}))
	assert.Empty(t, *f.provider.tracked)
}

// Other players on the same POV demo hold stale values and use the position delta.
func TestPlayer_Velocity_BeforeAnimGraph2_NonRecordingPlayer(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
	f.provider.pov = true
	f.provider.recordingSlot = velocityFixtureControllerID // a different slot
	f.velocity = &r3.Vector{X: 999}

	f.frame(100, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{Y: 64}, f.frame(101, r3.Vector{Y: 1}))
}

// An unknown network protocol (0, e.g. no file header yet) is decided by property presence alone.
func TestPlayer_Velocity_UnknownProtocol(t *testing.T) {
	f := newVelocityFixture(0)
	f.velocity = &r3.Vector{X: 250}

	assertVectorInDelta(t, r3.Vector{X: 250}, f.frame(100, r3.Vector{}))
	assert.Empty(t, *f.provider.tracked)

	f.velocity = nil
	f.frame(101, r3.Vector{})
	assertVectorInDelta(t, r3.Vector{Y: 64}, f.frame(102, r3.Vector{Y: 1}))
}

// Once the controller entity is gone (disconnect), the recorder is dropped and the history cleared.
// A later Velocity() call registers again.
func TestPlayer_Velocity_PositionDelta_ControllerDestroyed(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)

	f.frame(100, r3.Vector{})
	f.frame(101, r3.Vector{X: 1})
	require.Len(t, *f.provider.tracked, 1)

	controller := f.provider.entitiesByHandle[velocityFixtureControllerID]
	delete(f.provider.entitiesByHandle, velocityFixtureControllerID)

	f.frame(102, r3.Vector{X: 2})
	assert.Empty(t, *f.provider.tracked, "recorder dropped")
	assert.False(t, f.pl.trackingPosition)
	assert.Equal(t, [2]positionSample{}, f.pl.positionHistory)

	f.provider.entitiesByHandle[velocityFixtureControllerID] = controller

	assert.Equal(t, r3.Vector{}, f.frame(103, r3.Vector{X: 3}))
	require.Len(t, *f.provider.tracked, 1, "registered again")
	assertVectorInDelta(t, r3.Vector{X: 64}, f.frame(104, r3.Vector{X: 4}))
}

// With demoinfocs.WithEagerVelocityTracking(true) a re-registration (after the recorder was dropped) isn't lazy (no warning).
func TestPlayer_Velocity_PositionDelta_ReRegistrationWithFlag(t *testing.T) {
	f := newVelocityFixture(constants.NetworkProtocolAnimGraph2 - 1)
	f.provider.eagerVelocityTracking = true

	f.frame(100, r3.Vector{})
	require.Len(t, *f.provider.tracked, 1)

	controller := f.provider.entitiesByHandle[velocityFixtureControllerID]
	delete(f.provider.entitiesByHandle, velocityFixtureControllerID)

	f.frame(101, r3.Vector{})
	require.Empty(t, *f.provider.tracked, "recorder dropped")

	f.provider.entitiesByHandle[velocityFixtureControllerID] = controller

	f.frame(102, r3.Vector{})
	require.Len(t, *f.provider.tracked, 1, "registered again")
	assert.False(t, (*f.provider.tracked)[0].lazy)
}

// Demos that don't network pawn velocity (e.g. before AnimGraph 2 update) must
// yield a zero vector, not the view-offset values held by the bare names.
func TestPlayer_Velocity_NotNetworked(t *testing.T) {
	pl := playerWithPawnPositionAndProperties(r3.Vector{}, []fakeProp{
		{propName: "m_vecX", value: st.PropertyValue{Any: float32(1.5)}},
		{propName: "m_vecY", value: st.PropertyValue{Any: float32(-2.25)}},
		{propName: "m_vecZ", value: st.PropertyValue{Any: float32(64)}},
	})

	assert.Equal(t, r3.Vector{}, pl.Velocity())
}

func TestPlayer_Velocity_WithNilPawn_ReturnsZeroVector(t *testing.T) {
	pl := &Player{}

	assert.NotPanics(t, func() {
		assert.Equal(t, r3.Vector{}, pl.Velocity())
	})
}

func TestPlayerFlags_OnGround(t *testing.T) {
	pl := playerWithPawnProperty("m_fFlags", st.PropertyValue{Any: uint64(0)})

	assert.False(t, pl.Flags().OnGround())

	pl = playerWithPawnProperty("m_fFlags", st.PropertyValue{Any: uint64(1)})

	assert.True(t, pl.Flags().OnGround())
}

func TestPlayer_HasDefuseKit(t *testing.T) {
	pl := playerWithPawnProperty("m_pItemServices.m_bHasDefuser", st.PropertyValue{Any: false})

	assert.False(t, pl.HasDefuseKit())

	pl = playerWithPawnProperty("m_pItemServices.m_bHasDefuser", st.PropertyValue{Any: true})

	assert.True(t, pl.HasDefuseKit())
}

func TestPlayer_HasHelmet(t *testing.T) {
	pl := playerWithPawnProperty("m_pItemServices.m_bHasHelmet", st.PropertyValue{Any: false})

	assert.False(t, pl.HasHelmet())

	pl = playerWithPawnProperty("m_pItemServices.m_bHasHelmet", st.PropertyValue{Any: true})

	assert.True(t, pl.HasHelmet())
}

// purchaseFakeProps returns the props of a purchases array with one {item definition index, count} element per pair.
func purchaseFakeProps(defCounts [][2]uint64) []fakeProp {
	props := make([]fakeProp, 0, 1+2*len(defCounts))
	props = append(props, fakeProp{propName: purchasesProp, value: st.PropertyValue{Any: make([]any, len(defCounts))}})

	for i, dc := range defCounts {
		props = append(props,
			fakeProp{propName: purchaseProps[i].itemDefIndex, value: st.PropertyValue{Any: dc[0]}},
			fakeProp{propName: purchaseProps[i].count, value: st.PropertyValue{Any: dc[1]}},
		)
	}

	return props
}

func TestPlayer_Purchases(t *testing.T) {
	// kevlar, kevlar + helmet x2, AK-47 x3, AWP refunded, unknown index
	pl := playerWithPawnProperties(purchaseFakeProps([][2]uint64{{50, 1}, {51, 2}, {7, 3}, {9, 0}, {9999, 1}}))

	assert.Equal(t, map[EquipmentType]int{EqKevlar: 1, EqHelmet: 2, EqAK47: 3, EqUnknown: 1}, pl.Purchases())
}

func TestPlayer_Purchases_Empty(t *testing.T) {
	pl := playerWithPawnProperties(purchaseFakeProps(nil))

	assert.Empty(t, pl.Purchases())
	assert.NotNil(t, pl.Purchases())
}

func TestPlayer_Purchases_NoData(t *testing.T) {
	assert.Nil(t, new(Player).Purchases(), "no pawn")

	var missing []string

	pl := playerWithPawnProperties(nil)
	dip := pl.demoInfoProvider.(demoInfoProviderMock)
	dip.missingProps = &missing
	pl.demoInfoProvider = dip

	assert.Nil(t, pl.Purchases(), "pawn without the property")
	assert.Equal(t, []string{purchasesProp}, missing)
}

func TestPlayer_IsControllingBot_NilEntity(t *testing.T) {
	pl := new(Player)

	assert.False(t, pl.IsControllingBot())
}

func TestPlayer_IsControllingBot(t *testing.T) {
	pl := playerWithProperty("m_bControllingBot", st.PropertyValue{Any: false})

	assert.False(t, pl.IsControllingBot())

	pl = playerWithProperty("m_bControllingBot", st.PropertyValue{Any: true})

	assert.True(t, pl.IsControllingBot())
}

func TestPlayer_ControlledBot_NilEntity(t *testing.T) {
	pl := new(Player)

	assert.Nil(t, pl.ControlledBot())
}

func TestPlayer_ControlledBot(t *testing.T) {
	dave := &Player{state: csbridge.PlayerState{Name: "Dave"}}
	demoInfoProvider := &demoInfoProviderMock{
		playersByHandle: map[uint64]*Player{
			12: dave,
		},
	}

	pl := playerWithProperty("m_hOriginalControllerOfCurrentPawn", st.PropertyValue{Any: uint64(0)})
	pl.demoInfoProvider = demoInfoProvider

	assert.Nil(t, pl.ControlledBot())

	pl = playerWithProperty("m_hOriginalControllerOfCurrentPawn", st.PropertyValue{Any: uint64(12)})
	pl.demoInfoProvider = demoInfoProvider

	assert.Same(t, dave, pl.ControlledBot())
}

func TestPlayer_ClanTag(t *testing.T) {
	pl := playerWithProperty("m_szClan", st.PropertyValue{Any: "SuperClan"})

	assert.Equal(t, "SuperClan", pl.ClanTag())
}

func TestPlayer_CrosshairCode(t *testing.T) {
	pl := playerWithProperty("m_szCrosshairCodes", st.PropertyValue{Any: "CSGO-jvnbx-S3xFK-iEJXD-Y27Nd-AO6FP"})

	assert.Equal(t, "CSGO-jvnbx-S3xFK-iEJXD-Y27Nd-AO6FP", pl.CrosshairCode())
}

func TestPlayer_WithoutCrosshairCode(t *testing.T) {
	pl := playerAtTick(0)

	assert.Equal(t, pl.CrosshairCode(), "")
}

func TestPlayer_Ping(t *testing.T) {
	pl := playerWithProperty("m_iPing", st.PropertyValue{Any: uint64(45)})

	assert.Equal(t, 45, pl.Ping())
}

func TestPlayer_Score(t *testing.T) {
	pl := playerWithProperty("m_iScore", st.PropertyValue{Any: int32(10)})

	assert.Equal(t, 10, pl.Score())
}

func TestPlayer_Color(t *testing.T) {
	pl := playerWithProperty("m_iCompTeammateColor", st.PropertyValue{Any: int32(ColorYellow)})

	color, err := pl.Color()
	assert.NoError(t, err)
	assert.Equal(t, ColorYellow, color)

	pl = &Player{
		state:            csbridge.PlayerState{EntityID: 1},
		demoInfoProvider: demoInfoProviderMock{},
	}

	_, err = pl.Color()
	assert.ErrorIs(t, ErrDataNotAvailable, err)
}

func TestColor_String(t *testing.T) {
	for color, want := range map[Color]string{
		ColorGrey:   "Grey",
		ColorYellow: "Yellow",
		ColorPurple: "Purple",
		ColorGreen:  "Green",
		ColorBlue:   "Blue",
		ColorOrange: "Orange",
		5:           "Unknown-Color",
	} {
		assert.Equal(t, want, color.String())
	}
}

func TestPlayer_Kills(t *testing.T) {
	pl := playerWithProperty("m_pActionTrackingServices.m_iKills", st.PropertyValue{Any: int32(5)})

	assert.Equal(t, 5, pl.Kills())
}

func TestPlayer_Deaths(t *testing.T) {
	pl := playerWithProperty("m_pActionTrackingServices.m_iDeaths", st.PropertyValue{Any: int32(2)})

	assert.Equal(t, 2, pl.Deaths())
}

func TestPlayer_Assists(t *testing.T) {
	pl := playerWithProperty("m_pActionTrackingServices.m_iAssists", st.PropertyValue{Any: int32(3)})

	assert.Equal(t, 3, pl.Assists())
}

func TestPlayer_MVPs(t *testing.T) {
	pl := playerWithProperty("m_iMVPs", st.PropertyValue{Any: int32(4)})

	assert.Equal(t, 4, pl.MVPs())
}

func TestPlayer_TotalDamage(t *testing.T) {
	pl := playerWithProperty("m_pActionTrackingServices.m_iDamage", st.PropertyValue{Any: int32(2900)})

	assert.Equal(t, 2900, pl.TotalDamage())
}

func TestPlayer_UtilityDamage(t *testing.T) {
	pl := playerWithProperty("m_pActionTrackingServices.m_iUtilityDamage", st.PropertyValue{Any: int32(420)})

	assert.Equal(t, 420, pl.UtilityDamage())
}

func TestPlayer_SteamID32(t *testing.T) {
	pl := &Player{state: csbridge.PlayerState{SteamID64: 76561198012952267}}

	assert.Equal(t, uint32(52686539), pl.SteamID32())
}

func TestPlayer_RankType(t *testing.T) {
	pl := playerWithProperty("m_iCompetitiveRankType", st.PropertyValue{Any: int32(6)})

	assert.Equal(t, 6, pl.RankType())
}

func TestPlayer_Rank(t *testing.T) {
	pl := playerWithProperty("m_iCompetitiveRanking", st.PropertyValue{Any: int32(10)})

	assert.Equal(t, 10, pl.Rank())
}

func TestPlayer_CompetitiveWins(t *testing.T) {
	pl := playerWithProperty("m_iCompetitiveWins", st.PropertyValue{Any: int32(190)})

	assert.Equal(t, 190, pl.CompetitiveWins())
}

func TestPlayer_ViewmodelOffset(t *testing.T) {
	// Set up controller entity with pawn references
	controllerEntity := entityWithProperties([]fakeProp{
		{propName: "m_hPlayerPawn", value: st.PropertyValue{Any: uint64(1)}},
		{propName: "m_hPawn", value: st.PropertyValue{Any: uint64(1)}},
	})

	// Set up pawn entity with viewmodel offset properties
	pawnEntity := pawnWithProperties([]fakeProp{
		{propName: "m_flViewmodelOffsetX", value: st.PropertyValue{Any: float32(-1.5)}},
		{propName: "m_flViewmodelOffsetY", value: st.PropertyValue{Any: float32(2.0)}},
		{propName: "m_flViewmodelOffsetZ", value: st.PropertyValue{Any: float32(-0.5)}},
	})

	pl := &Player{state: csbridge.PlayerState{Entity: controllerEntity}}
	pl.demoInfoProvider = demoInfoProviderMock{
		entitiesByHandle: map[uint64]*st.Entity{
			1: pawnEntity,
		},
	}

	assert.Equal(t, r3.Vector{X: -1.5, Y: 2.0, Z: -0.5}, pl.ViewmodelOffset())
}

func TestPlayer_ViewmodelFOV(t *testing.T) {
	// Set up controller entity with pawn references
	controllerEntity := entityWithProperties([]fakeProp{
		{propName: "m_hPlayerPawn", value: st.PropertyValue{Any: uint64(1)}},
		{propName: "m_hPawn", value: st.PropertyValue{Any: uint64(1)}},
	})

	// Set up pawn entity with viewmodel FOV property
	pawnEntity := pawnWithProperties([]fakeProp{{propName: "m_flViewmodelFOV", value: st.PropertyValue{Any: float32(60)}}})

	pl := &Player{state: csbridge.PlayerState{Entity: controllerEntity}}
	pl.demoInfoProvider = demoInfoProviderMock{
		entitiesByHandle: map[uint64]*st.Entity{
			1: pawnEntity,
		},
	}

	assert.Equal(t, float32(60), pl.ViewmodelFOV())
}

func playerAtTick(tick int) *Player {
	return newPlayer(mockDemoInfoProvider(128, tick))
}

func playerWithProperty(propName string, value st.PropertyValue) *Player {
	return &Player{state: csbridge.PlayerState{Entity: entityWithProperty(propName, value)}}
}

func playerWithPawnProperties(props []fakeProp) *Player {
	h := uint64(1)

	return &Player{
		state: csbridge.PlayerState{Entity: entityWithProperties([]fakeProp{
			{propName: "m_hPawn", value: st.PropertyValue{Any: h}},
			{propName: "m_hPlayerPawn", value: st.PropertyValue{Any: h}},
		})},
		demoInfoProvider: demoInfoProviderMock{
			entitiesByHandle: map[uint64]*st.Entity{
				h: pawnWithProperties(props),
			},
		},
	}
}

func playerWithPawnProperty(propName string, value st.PropertyValue) *Player {
	return playerWithPawnProperties([]fakeProp{{
		propName: propName,
		value:    value,
	}})
}

func playerWithPawnPositionAndProperties(pos r3.Vector, props []fakeProp) *Player {
	h := uint64(1)
	pawnEntity := pawnWithProperties(props)
	stfake.Set(pawnEntity, stfake.Pos(pos))

	return &Player{
		state: csbridge.PlayerState{Entity: entityWithProperties([]fakeProp{
			{propName: "m_hPawn", value: st.PropertyValue{Any: h}},
			{propName: "m_hPlayerPawn", value: st.PropertyValue{Any: h}},
		})},
		demoInfoProvider: demoInfoProviderMock{
			entitiesByHandle: map[uint64]*st.Entity{
				h: pawnEntity,
			},
		},
	}
}

// The getters that keep their property (see propRef) read its current value, also after the player got another
// pawn (respawn), acts through a bot's pawn (take-over) or got another controller (reconnect).
func TestPlayer_KeptGetters(t *testing.T) {
	pawnProps := func(n int) []stfake.Prop {
		return []stfake.Prop{
			stfake.P("m_iHealth", int32(n)),
			stfake.P("m_ArmorValue", int32(2*n)),
			stfake.P("m_bIsWalking", n&1 != 0),
			stfake.P("m_bIsScoped", n&2 != 0),
			stfake.P("m_pItemServices.m_bHasHelmet", n&4 != 0),
			stfake.P("m_pItemServices.m_bHasDefuser", n == 1),
			stfake.P("m_fFlags", uint64(n)),
			stfake.P("m_angEyeAngles", [3]float32{float32(n), float32(2 * n)}),
			stfake.P("m_szLastPlaceName", strconv.Itoa(n)),
			stfake.P("m_vecVelocity.m_vecX", float32(n)),
			stfake.P("m_vecVelocity.m_vecY", float32(2*n)),
			stfake.P("m_vecVelocity.m_vecZ", float32(3*n)),
			stfake.P(constants.ActiveWeaponProp, uint64(n)),
		}
	}
	controllerProps := func(pawn, playerPawn uint64, n int) []stfake.Prop {
		return []stfake.Prop{
			stfake.P("m_hPawn", pawn),
			stfake.P("m_hPlayerPawn", playerPawn),
			stfake.P("m_iConnected", uint32(n%2)),
			stfake.P("m_iTeamNum", uint64(n)),
			stfake.P("m_pInGameMoneyServices.m_iAccount", int32(n)),
		}
	}

	const controllerID = 10

	pawnA, pawnB := stfake.NewPawn(1, pawnProps(1)...), stfake.NewPawn(2, pawnProps(2)...)
	controller := stfake.NewEntity(controllerID, controllerProps(1, 1, 2)...)
	entities := map[uint64]*st.Entity{1: pawnA, 2: pawnB, controllerID: controller}
	weapons := map[int]*Equipment{}

	for id := range 10 {
		weapons[id] = newEquipment(nil, nil, EqAK47, UniqueID(id))
	}

	pl := &Player{
		state:            csbridge.PlayerState{Entity: controller},
		demoInfoProvider: demoInfoProviderMock{entitiesByHandle: entities, weapons: weapons},
	}

	assertReads := func(step string, controllerN, pawnN, weapon int) {
		t.Helper()

		for range 2 { // the second call reads through the kept properties
			assert.Equal(t, controllerN%2 == 0, pl.IsConnected(), step)
			assert.Equal(t, Team(controllerN), pl.Team(), step)
			assert.Equal(t, controllerN, pl.Money(), step)
			assert.Equal(t, pawnN, pl.Health(), step)
			assert.Equal(t, 2*pawnN, pl.Armor(), step)
			assert.Equal(t, pawnN&1 != 0, pl.IsWalking(), step)
			assert.Equal(t, pawnN&2 != 0, pl.IsScoped(), step)
			assert.Equal(t, pawnN&4 != 0, pl.HasHelmet(), step)
			assert.Equal(t, pawnN == 1, pl.HasDefuseKit(), step)
			assert.Equal(t, PlayerFlags(pawnN), pl.Flags(), step)
			assert.InDelta(t, pawnN, pl.ViewDirectionY(), 0, step)
			assert.InDelta(t, 2*pawnN, pl.ViewDirectionX(), 0, step)
			assert.Equal(t, strconv.Itoa(pawnN), pl.LastPlaceName(), step)
			assert.Equal(t, r3.Vector{X: float64(pawnN), Y: float64(2 * pawnN), Z: float64(3 * pawnN)}, pl.Velocity(), step)
			assert.Same(t, weapons[weapon], pl.ActiveWeapon(), step)
		}
	}

	assertReads("pawn A", 2, 1, 1)

	stfake.Set(pawnA, pawnProps(4)...)
	stfake.Set(controller, controllerProps(1, 1, 3)...)
	assertReads("values changed", 3, 4, 4)

	stfake.Set(controller, controllerProps(2, 1, 3)...)
	assertReads("acting through the bot's pawn B", 3, 4, 2)

	stfake.Set(controller, controllerProps(2, 2, 3)...)
	assertReads("own pawn is pawn B", 3, 2, 2)

	entities[2] = stfake.NewPawn(2, pawnProps(5)...)
	assertReads("pawn B re-created with the same handle", 3, 5, 5)

	pl.state.Entity = stfake.NewEntity(controllerID, controllerProps(1, 1, 6)...)
	entities[controllerID] = pl.state.Entity
	assertReads("another controller with the same ID", 6, 4, 4)

	pl.state.Entity = nil
	assert.Zero(t, pl.Health(), "no controller")
	assert.Zero(t, pl.Team(), "no controller")
}

// IsAlive() falls back to the pawn's m_lifeState at 0 health, which it keeps too.
func TestPlayer_IsAlive_KeptLifeState(t *testing.T) {
	pl := playerWithPawnProperties([]fakeProp{
		{propName: "m_iHealth", value: st.PropertyValue{Any: int32(0)}},
		{propName: "m_lifeState", value: st.PropertyValue{Any: uint64(0)}},
	})
	assert.True(t, pl.IsAlive())

	stfake.Set(pl.PlayerPawnEntity(), stfake.P("m_lifeState", uint64(2)))
	assert.False(t, pl.IsAlive())
}
