package common

import (
	"testing"

	"github.com/golang/geo/r3"
	"github.com/stretchr/testify/assert"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/commonbridge"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func TestGrenadeProjectileUniqueID(t *testing.T) {
	assert.NotEqual(t, newGrenadeProjectile(nil, nil, nil, UniqueID(1)).UniqueID(), newGrenadeProjectile(nil, nil, nil, UniqueID(2)).UniqueID(), "UniqueIDs of different grenade projectiles should be different")
}

func TestGrenadeProjectile_Thrower(t *testing.T) {
	const pawnHandle = uint64(10)

	atCreation, current := new(Player), new(Player)
	provider := demoInfoProviderMock{playersByHandle: map[uint64]*Player{pawnHandle: current}}
	proj := newGrenadeProjectile(provider, stfake.NewEntity(1, stfake.P("m_hThrower", pawnHandle)), atCreation, 1)

	assert.Same(t, current, proj.Thrower(), "read from m_hThrower")

	delete(provider.playersByHandle, pawnHandle) // e.g. the thrower disconnected

	assert.Same(t, atCreation, proj.Thrower(), "the thrower known when the projectile was created")
}

func TestGrenadeProjectile_Thrower_NoProvider(t *testing.T) {
	thrower := new(Player)

	assert.Same(t, thrower, newGrenadeProjectile(nil, nil, thrower, 1).Thrower())
}

func TestGrenadeProjectile_Trajectory_ReturnsCopy(t *testing.T) {
	proj := &GrenadeProjectile{state: commonbridge.GrenadeProjectileState{Trajectory: []TrajectoryEntry{{Tick: 1}}}}

	proj.Trajectory()[0].Tick = 2

	assert.Equal(t, []TrajectoryEntry{{Tick: 1}}, proj.Trajectory())
}

func TestBomb(t *testing.T) {
	const carrierPawnHandle = uint64(10)

	invalid := uint64(constants.InvalidEntityHandleSource2)
	carrierPos, droppedPos, plantedPos := r3.Vector{X: 1}, r3.Vector{X: 2}, r3.Vector{X: 3}
	carrier := playerWithPawnPositionAndProperties(carrierPos, nil)
	c4 := stfake.NewEntity(1, stfake.Pos(droppedPos), stfake.P("m_hOwnerEntity", carrierPawnHandle))
	planted := stfake.NewEntity(2, stfake.Pos(plantedPos))
	bomb := &Bomb{state: commonbridge.BombState{
		C4:       c4,
		Provider: demoInfoProviderMock{playersByHandle: map[uint64]*Player{carrierPawnHandle: carrier}},
	}}

	assert.Same(t, carrier, bomb.Carrier())
	assert.Equal(t, carrierPos, bomb.Position(), "carried")

	stfake.Set(c4, stfake.P("m_hOwnerEntity", invalid))

	assert.Nil(t, bomb.Carrier())
	assert.Equal(t, droppedPos, bomb.Position(), "dropped")

	bomb.state.PlantedC4 = planted

	assert.Equal(t, plantedPos, bomb.Position(), "the planted C4's position, not the CC4's")

	bomb.state.C4, bomb.state.PlantedC4, bomb.state.LastPosition = nil, nil, plantedPos

	assert.Nil(t, bomb.Carrier())
	assert.Equal(t, plantedPos, bomb.Position(), "the last position once the entities are gone")
}

func TestGrenadeProjectile_Velocity(t *testing.T) {
	expected := r3.Vector{
		X: 1,
		Y: 2,
		Z: 3,
	}

	p := GrenadeProjectile{
		entity: entityWithProperties([]fakeProp{
			{propName: "m_vecVelocity.m_vecX", value: st.PropertyValue{Any: float32(1)}},
			{propName: "m_vecVelocity.m_vecY", value: st.PropertyValue{Any: float32(2)}},
			{propName: "m_vecVelocity.m_vecZ", value: st.PropertyValue{Any: float32(3)}},
		}),
	}

	assert.Equal(t, expected, p.Velocity())
}

// Demos where the projectile's class does not also declare view-offset
// components keep the un-prefixed component names.
func TestGrenadeProjectile_Velocity_CS2_BareComponentNames(t *testing.T) {
	expected := r3.Vector{
		X: 1,
		Y: 2,
		Z: 3,
	}

	p := GrenadeProjectile{
		entity: entityWithProperties([]fakeProp{
			{propName: "m_vecX", value: st.PropertyValue{Any: float32(1)}},
			{propName: "m_vecY", value: st.PropertyValue{Any: float32(2)}},
			{propName: "m_vecZ", value: st.PropertyValue{Any: float32(3)}},
		}),
	}

	assert.Equal(t, expected, p.Velocity())
}

func TestGrenadeProjectile_Velocity_Unavailable(t *testing.T) {
	p := GrenadeProjectile{
		entity: entityWithProperties(nil),
	}

	assert.Equal(t, r3.Vector{}, p.Velocity())
}

func TestTeamState_Team(t *testing.T) {
	tState := newTeamState(TeamTerrorists, nil, demoInfoProviderMock{}, nil)
	ctState := newTeamState(TeamCounterTerrorists, nil, demoInfoProviderMock{}, nil)

	assert.Equal(t, TeamTerrorists, tState.Team())
	assert.Equal(t, TeamCounterTerrorists, ctState.Team())
}

func TestTeamState_Members(t *testing.T) {
	members := []*Player{new(Player), new(Player)}
	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, demoInfoProviderMock{}, nil)

	assert.Equal(t, members, state.Members())
}

func TestTeamState_EquipmentValueCurrent(t *testing.T) {
	members := []*Player{
		playerWithPawnProperty("m_unCurrentEquipmentValue", st.PropertyValue{Any: uint64(100)}),
		playerWithPawnProperty("m_unCurrentEquipmentValue", st.PropertyValue{Any: uint64(200)}),
	}

	dip := demoInfoProviderMock{}

	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, dip, nil)

	assert.Equal(t, 300, state.CurrentEquipmentValue())
}

func TestTeamState_EquipmentValueRoundStart(t *testing.T) {
	members := []*Player{
		playerWithPawnProperty("m_unRoundStartEquipmentValue", st.PropertyValue{Any: uint64(100)}),
		playerWithPawnProperty("m_unRoundStartEquipmentValue", st.PropertyValue{Any: uint64(200)}),
	}

	dip := demoInfoProviderMock{}

	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, dip, nil)

	assert.Equal(t, 300, state.RoundStartEquipmentValue())
}

func TestTeamState_EquipmentValueFreezeTimeEnd(t *testing.T) {
	members := []*Player{
		playerWithPawnProperty("m_unFreezetimeEndEquipmentValue", st.PropertyValue{Any: uint64(100)}),
		playerWithPawnProperty("m_unFreezetimeEndEquipmentValue", st.PropertyValue{Any: uint64(200)}),
	}

	dip := demoInfoProviderMock{}

	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, dip, nil)

	assert.Equal(t, 300, state.FreezeTimeEndEquipmentValue())
}

func TestTeamState_MoneySpentThisRound(t *testing.T) {
	members := []*Player{
		playerWithProperty("m_pInGameMoneyServices.m_iCashSpentThisRound", st.PropertyValue{Any: int32(100)}),
		playerWithProperty("m_pInGameMoneyServices.m_iCashSpentThisRound", st.PropertyValue{Any: int32(200)}),
	}
	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, demoInfoProviderMock{}, nil)

	assert.Equal(t, 300, state.MoneySpentThisRound())
}

func TestTeamState_MoneySpentTotal(t *testing.T) {
	members := []*Player{
		playerWithProperty("m_pInGameMoneyServices.m_iTotalCashSpent", st.PropertyValue{Any: int32(100)}),
		playerWithProperty("m_pInGameMoneyServices.m_iTotalCashSpent", st.PropertyValue{Any: int32(200)}),
	}
	state := newTeamState(TeamTerrorists, func(Team) []*Player { return members }, demoInfoProviderMock{}, nil)

	assert.Equal(t, 300, state.MoneySpentTotal())
}

func TestParseSteamID32(t *testing.T) {
	id, err := ParseSteamID32("STEAM_0:1:26343269")

	assert.Nil(t, err)
	assert.Equal(t, uint32(52686539), id)
}

func TestParseSteamID32_Error(t *testing.T) {
	id, err := ParseSteamID32("STEAM_0:1:a")

	assert.Equal(t, uint32(0), id)
	assert.NotNil(t, err)

	id, err = ParseSteamID32("STEAM_0:b:21643603")

	assert.Equal(t, uint32(0), id)
	assert.NotNil(t, err)

	id, err = ParseSteamID32("STEAM_0:b")

	assert.Equal(t, uint32(0), id)
	assert.NotNil(t, err)
}

func TestConvertSteamID32To64(t *testing.T) {
	id := ConvertSteamID32To64(52686539)

	assert.Equal(t, uint64(76561198012952267), id)
}

func TestConvertSteamID64To32(t *testing.T) {
	id := ConvertSteamID64To32(76561198012952267)

	assert.Equal(t, uint32(52686539), id)
}

type fakeProp struct {
	propName string
	value    st.PropertyValue
	isNil    bool
}

type demoInfoProviderMock struct {
	tickRate              float64
	ingameTick            int
	playersByHandle       map[uint64]*Player
	entitiesByHandle      map[uint64]*st.Entity
	weapons               map[int]*Equipment // by entity ID
	teamStates            map[Team]*TeamState
	networkProtocol       int
	eagerVelocityTracking bool
	snapshotTick          int
	processingSnapshot    bool
	tracked               *[]trackedRecorder
	pov                   bool // recordingSlot is only used if set, so the zero value is a GOTV demo
	recordingSlot         int
	missingProps          *[]string // names passed to PropertyMissing, if set
}

func (p demoInfoProviderMock) PropertyMissing(_ *st.Entity, name string) {
	if p.missingProps != nil {
		*p.missingProps = append(*p.missingProps, name)
	}
}

type trackedRecorder struct {
	record func() bool
	lazy   bool
}

func (p demoInfoProviderMock) EagerVelocityTracking() bool {
	return p.eagerVelocityTracking
}

func (p demoInfoProviderMock) SnapshotTick() int {
	return p.snapshotTick
}

func (p demoInfoProviderMock) ProcessingSnapshot() bool {
	return p.processingSnapshot
}

func (p demoInfoProviderMock) RecordingPlayerSlot() int {
	if !p.pov {
		return -1
	}

	return p.recordingSlot
}

func (p demoInfoProviderMock) TrackFramePosition(record func() bool, lazy bool) {
	if p.tracked != nil {
		*p.tracked = append(*p.tracked, trackedRecorder{record: record, lazy: lazy})
	}
}

func (p demoInfoProviderMock) NetworkProtocol() int {
	return p.networkProtocol
}

func (p demoInfoProviderMock) FindEntityByHandle(handle uint64) *st.Entity {
	return p.entitiesByHandle[handle]
}

// FindEntityByID uses entitiesByHandle as well, handles of the fake entities have serial 0.
func (p demoInfoProviderMock) FindEntityByID(id int) *st.Entity {
	return p.entitiesByHandle[uint64(id)]
}

func (p demoInfoProviderMock) TickRate() float64 {
	return p.tickRate
}

func (p demoInfoProviderMock) IngameTick() int {
	return p.ingameTick
}

func (p demoInfoProviderMock) FindPlayerByControllerHandle(handle uint64) *Player {
	return p.playersByHandle[handle]
}

func (p demoInfoProviderMock) FindPlayerByPawnHandle(handle uint64) *Player {
	return p.playersByHandle[handle]
}

func (p demoInfoProviderMock) FindWeaponByEntityID(id int) *Equipment {
	return p.weapons[id]
}

func (p demoInfoProviderMock) TeamState(team Team) *TeamState {
	return p.teamStates[team]
}

func mockDemoInfoProvider(tickRate float64, tick int) demoInfoProvider {
	return demoInfoProviderMock{
		tickRate:   tickRate,
		ingameTick: tick,
	}
}

func entityWithID(id int) *st.Entity {
	return stfake.NewEntity(id)
}

func entityWithProperty(propName string, value st.PropertyValue) *st.Entity {
	return stfake.NewEntity(1, stfake.P(propName, value))
}

// entityWithProperties returns an entity that has the given properties, except for the ones marked isNil.
func entityWithProperties(properties []fakeProp) *st.Entity {
	return stfake.NewEntity(1, stfakeProps(properties)...)
}

// pawnWithProperties is like entityWithProperties, but returns a CCSPlayerPawn.
func pawnWithProperties(properties []fakeProp) *st.Entity {
	return stfake.NewPawn(1, stfakeProps(properties)...)
}

func stfakeProps(properties []fakeProp) []stfake.Prop {
	props := make([]stfake.Prop, 0, len(properties))

	for _, prop := range properties {
		if prop.isNil {
			continue
		}

		props = append(props, stfake.P(prop.propName, prop.value))
	}

	return props
}

// entityWithoutProperty returns an entity that doesn't have the given property (nor any other).
func entityWithoutProperty(string) *st.Entity {
	return stfake.NewEntity(1)
}
