package sendtables

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// OnPacketEntities decodes and applies m.
func (p *parser) OnPacketEntities(m *msg.CSVCMsg_PacketEntities) error {
	decoded := p.DecodePacketEntities(nil, m)
	defer p.ReleaseDecoded(decoded)

	return p.ApplyPacketEntities(decoded)
}

// The updates of a packet are all decoded before they're applied,
// they mustn't allocate GBs before the parse fails, also if each entity update is small (#907).
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestDecodePacketEntities_PacketUpdatesAreBounded(t *testing.T) {
	const entities = 100

	p := budgetTestParser(t)

	ops := make([]entityOp, entities)
	for i := range int32(entities) {
		ops[i] = entityOp{index: i, serial: 1, noArr: true}
	}

	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 1<<10, ops...)))

	for i := range int32(entities) {
		ops[i] = entityOp{index: i, update: true, elems: true, arrSize: 60_000} // 6M updates without the limit
	}

	m := entitiesMsg(t, 8<<20, ops...)

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	err := p.OnPacketEntities(m)
	runtime.ReadMemStats(&after)

	assertBudgetExceeded(t, err, fmt.Sprintf("limit of %d field updates", maxFieldUpdates))
	assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(100), "MB allocated")
}

// Packets that are decoded ahead may have more updates together than one may have,
// they're bounded by the entity data per batch (#907).
func TestDecodePacketEntities_DecodedAheadUpdatesArentLimited(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)
	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true})))

	m := entitiesMsg(t, 1<<20, entityOp{index: 5, update: true, elems: true, arrSize: 60_000})

	const packets = 20 // more than maxFieldUpdates together

	var decoded any

	for range packets {
		decoded = p.DecodePacketEntities(decoded, m)
	}

	for range packets {
		require.NoError(t, p.ApplyPacketEntities(decoded))
	}
}

// readFields decodes an update of e from r and applies it, updates is a buffer to reuse.
func readFields(e *Entity, r *reader, updates *fieldUpdates, budget *entityBudget) {
	ps := make([]*serializer, e.class.polyCount)
	copy(ps, e.polySerializers)

	updates.reset()

	failure := recoverPanic(func() { updates.decode(r, e.class.serializer, ps) })
	if failure != nil {
		updates.dropUnread(0)
	}

	e.apply(updates.updates, updates, budget)

	if failure != nil {
		panic(failure)
	}
}

func entityStates(p *parser) map[int32]string {
	states := make(map[int32]string)
	for id, e := range p.entities.all() {
		states[id] = e.String()
	}

	return states
}

// Decoding messages ahead has the same result as decoding each right before it's applied.
func TestDecodePacketEntities_Ahead(t *testing.T) {
	t.Parallel()

	sendTables := s2File(t, "sendtables.bin")
	msgs := readPacketEntities(s2File(t, "packetentities.bin"))

	want, err := newS2Parser(t, sendTables)
	require.NoError(t, err)
	require.NoError(t, applyPacketEntities(want, msgs))

	for _, ahead := range []int{2, 7, len(msgs)} {
		p, err := newS2Parser(t, sendTables)
		require.NoError(t, err)

		var decoded any

		for rest := msgs; len(rest) > 0; {
			n := min(ahead, len(rest))

			for _, m := range rest[:n] {
				decoded = p.DecodePacketEntities(decoded, m)
			}

			for range n {
				require.NoError(t, p.ApplyPacketEntities(decoded))
			}

			rest = rest[n:]
		}

		assert.Equal(t, entityStates(want), entityStates(p), "%d ahead", ahead)
		assert.Equal(t, want.entityBudget, p.entityBudget, "%d ahead", ahead)
	}
}

// A message that can't be decoded fails when it's applied: the messages and entities before the corrupt data are applied,
// and so are the messages after it (see demoinfocs.WithIgnorePacketEntitiesPanic()).
func TestDecodePacketEntities_FailureAhead(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)

	var decoded any

	for _, m := range []*msg.CSVCMsg_PacketEntities{
		entitiesMsg(t, 16, entityOp{index: 5, serial: 1, arrSize: 2}),
		entitiesMsg(t, 24,
			entityOp{index: 5, update: true, arrSize: 3},
			entityOp{index: 6, serial: 1, arrSize: maxFieldIndex + 1},
			entityOp{index: 7, serial: 1, arrSize: 1}),
		entitiesMsg(t, 16, entityOp{index: 7, update: true, arrSize: 4}),
		entitiesMsg(t, 16, entityOp{index: 6, update: true, arrSize: 4}),
	} {
		decoded = p.DecodePacketEntities(decoded, m)
	}

	arrLen := func(index int32) int { return len(p.entities.at(index).MustPropertyValue("m_arr").Array()) }

	require.NoError(t, p.ApplyPacketEntities(decoded))
	assert.Equal(t, 2, arrLen(5))

	require.ErrorContains(t, p.ApplyPacketEntities(decoded), "out of range [0, 65536] (path [0])")
	assert.Equal(t, 3, arrLen(5))
	assert.Contains(t, p.entities.all(), int32(6))
	assert.NotContains(t, p.entities.all(), int32(7))

	require.ErrorContains(t, p.ApplyPacketEntities(decoded), "unable to find existing entity 7")

	require.NoError(t, p.ApplyPacketEntities(decoded))
	assert.Equal(t, 4, arrLen(6))
}

// After applying a message failed, the decoder goes on from the entities as they were applied:
// the entities after the failure were decoded, and an entity created again there had another class.
func TestResetDecoder(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)
	p.classesById[0].polyCount, p.classesById[1].polyCount = 2, 2

	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 20, serial: 1, arrSize: 2})))

	// the arrays exceed the live budget, which only applying checks
	ops := make([]entityOp, 0, 21)
	for index := range int32(20) {
		ops = append(ops, entityOp{index: index, serial: 1, arrSize: maxFieldIndex})
	}

	ops = append(ops, entityOp{index: 20, serial: 2, classID: 1, arrSize: 1})

	require.ErrorContains(t, p.OnPacketEntities(entitiesMsg(t, 256, ops...)), "exceeds the budget")
	p.ResetDecoder()

	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 20, update: true, arrSize: 4})))
	assert.Equal(t, "CArr", p.entities.at(20).class.name)
	assert.Len(t, p.entities.at(20).MustPropertyValue("m_arr").Array(), 4)
	assert.Equal(t, p.entityBudget.maxBaselineBytes, p.decoder.budget.maxBaselineBytes)
	assert.Equal(t, p.entityBudget.maxLiveSlots, p.decoder.budget.maxLiveSlots)
	// the polySerializers of the applied entities are charged, one slot each, those decoded after them aren't anymore
	assert.EqualValues(t, len(p.entities.all()), p.decoder.polySlots)
	assert.Equal(t, p.decoder.polySlots, p.decoder.budget.liveSlots)
}

// If applying a message fails although it could be decoded, the entities after the failure are missing or the previous ones.
// Updates decoded for the new ones aren't applied to those.
func TestApplyPacketEntities_EntityMissingAfterFailure(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)

	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 7, serial: 1, arrSize: 2})))

	unregister := p.classesById[0].OnEntityCreated(func(*Entity) { panic(&PropertyNotFoundError{}) })

	assert.Panics(t, func() {
		_ = p.OnPacketEntities(entitiesMsg(t, 32,
			entityOp{index: 5, serial: 1, arrSize: 1},
			entityOp{index: 6, serial: 1, arrSize: 1},
			entityOp{index: 7, serial: 2, classID: 1, arrSize: 1}))
	})

	unregister()

	for _, index := range []int32{6, 7} {
		require.ErrorContains(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: index, update: true, arrSize: 3})),
			"unable to find existing entity")
	}

	assert.Len(t, p.entities.at(7).MustPropertyValue("m_arr").Array(), 2)
}

// A decoded baseline is replaced when the baseline or the class's serializer changes.
func TestSetInstanceBaseline_Changed(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)

	create := func(serial uint64) int {
		require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: serial, noArr: true})))

		return len(p.entities.at(5).MustPropertyValue("m_arr").Array())
	}

	for i, n := range []uint64{3, 3, 5} {
		w := &bitWriter{}
		w.arrayFieldUpdate(t, n)

		p.SetInstanceBaseline(0, w.buf)
		assert.EqualValues(t, n, create(uint64(i)))
		assert.Equal(t, p.decoder.baselines[0].slots, p.decoder.budget.liveSlots, "only the cached baseline is charged")
	}

	p.classesById[0].serializer = newSerializer("CArr", 1)

	require.Error(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 4, noArr: true})))
	assert.Zero(t, p.decoder.budget.liveSlots, "the replaced baseline is released, the one that failed isn't cached")
}

// A baseline that exceeds the budget isn't decoded: its updates need much more memory than the baseline.
func TestDecodePacketEntities_BaselineBudget(t *testing.T) {
	t.Parallel()

	const exceeded = "decoded instance baselines exceed the budget of 64 bytes per byte of entity data"

	p := budgetTestParser(t)
	p.SetInstanceBaseline(0, make([]byte, entityBudgetBaseBaselineBytes+64*16+1))

	decoded, _ := p.DecodePacketEntities(nil, entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true})).(*decodedPackets)
	assert.Contains(t, decoded.packets[0].failure, exceeded)
	assert.Empty(t, decoded.creates[0].baseline.updates)
	assertBudgetExceeded(t, p.ApplyPacketEntities(decoded), exceeded)

	// Baselines count together.
	baseline := make([]byte, entityBudgetBaseBaselineBytes/2+64*16)
	baseline[0] = 0x02 // FieldPathEncodeFinish, the rest isn't read

	p = budgetTestParser(t)
	p.SetInstanceBaseline(0, baseline)
	p.SetInstanceBaseline(1, baseline)

	second := entityOp{index: 6, serial: 1, classID: 1, noArr: true}
	assertBudgetExceeded(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 1, noArr: true}, second)), exceeded)

	// The budget grows with the entity data, so the same baseline may fit later.
	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 64<<10, second)))
}

// The serializer of a class can be missing, its entities have no fields then.
func TestPacketEntities_NoSerializer(t *testing.T) {
	t.Parallel()

	p := budgetTestParser(t)
	p.classesById[1].serializer = nil

	require.NoError(t, p.OnPacketEntities(entitiesMsg(t, 16, entityOp{index: 5, serial: 1, classID: 1, noArr: true})))
	assert.NotNil(t, p.entities.at(5))
}

// The decoder runs ahead of applying: the polymorphic types of its entities count towards its own budget,
// so crafted schemas with many polymorphic fields mustn't allocate much more than the entity data allows.
//
//nolint:paralleltest // TotalAlloc counts the allocations of tests running in parallel
func TestDecodePacketEntities_PolySerializersAreCharged(t *testing.T) {
	const entities = 5000 // 32 KB of polymorphic types each, 160 MB

	p := budgetTestParser(t)
	p.classesById[0].polyCount = 4096

	ops := make([]entityOp, entities)
	for i := range ops {
		ops[i] = entityOp{index: int32(i), serial: 1, noArr: true}
	}

	m := entitiesMsg(t, 32<<10, ops...) // the budget allows 48 MiB

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	decoded, _ := p.DecodePacketEntities(nil, m).(*decodedPackets)
	runtime.ReadMemStats(&after)

	assert.Contains(t, decoded.packets[0].failure, "decoded entities exceed the budget of live slots")
	assert.Less(t, (after.TotalAlloc-before.TotalAlloc)>>20, uint64(64), "MB allocated")
}
