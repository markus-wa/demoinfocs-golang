package sendtables

import (
	"slices"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// packetDecoder is the part of the parser that decodes PacketEntities messages, see parser.DecodePacketEntities().
type packetDecoder struct {
	fullPackets int
	entities    entityTable[decoderEntity]
	baselines   map[int32]*decodedBaseline // by class ID, decoded when they're used first
	budget      entityBudget               // for what the decoder keeps (decoded baselines, live slots). Applying has its own, which is behind
	polySlots   int64                      // the live slots of the entities' polySerializers, charged to budget
	released    chan *decodedPackets       // to reuse. Not a sync.Pool, the GC empties those so often that most were allocated anew
}

func newPacketDecoder() packetDecoder {
	return packetDecoder{
		baselines: make(map[int32]*decodedBaseline),
		budget:    newEntityBudget(),
		released:  make(chan *decodedPackets, 8),
	}
}

// decoderEntity is what decoding the updates of an entity depends on.
type decoderEntity struct {
	class           *ServerClass
	polySerializers []*serializer // the active types, like Entity.polySerializers
}

// decodedBaseline is a decoded instance baseline. All entities created from it share the values.
type decodedBaseline struct {
	fieldUpdates

	serializer      *serializer // of the class when it was decoded
	size            int
	polySerializers []*serializer
	failure         any   // the panic value if it couldn't be decoded completely
	slots           int64 // charged to the live slots of packetDecoder.budget while it's cached
}

// decodedPackets are consecutive decoded PacketEntities messages.
type decodedPackets struct {
	fieldUpdates

	packets  []decodedPacket
	entities []decodedEntity
	creates  []decodedCreate // one per entityCreate

	applied        int // the number of packets that were applied
	appliedCreates int // like appliedUpdates
	appliedUpdates int // the number of updates that were applied, or belong to packets that couldn't be
}

type decodedPacket struct {
	firstEntity, firstCreate, firstUpdate int

	size    int // of the entity data
	full    bool
	ignored bool
	failure any // the panic value if it couldn't be decoded completely, the entities before are still applied
}

// decodedCreate is what's only sent for a new entity.
type decodedCreate struct {
	class    *ServerClass
	baseline *decodedBaseline // nil if the class has none
	serial   int32
}

// decodedEntity is the entry of an entity in a PacketEntities message.
// Millions of them pass from the decoding to the applying goroutine, so they're kept small.
type decodedEntity struct {
	index     int32
	classID   int32
	endUpdate uint32 // index after its last update, the first one is the endUpdate of the entity before
	cmd       entityCmd
	failed    bool // whether the packet's failure happened in the fields of this entity, the updates before are still applied
}

// entityCmd tells what a PacketEntities message does with an entity.
type entityCmd uint8

const (
	entityUpdate entityCmd = 0
	entityLeave  entityCmd = 1
	entityCreate entityCmd = 2
	entityDelete entityCmd = 3
)

// maxReusedUpdates bounds the buffers that are kept for later packets (1 MiB of updates),
// so those of the rare large ones aren't.
const maxReusedUpdates = 1 << 16

// DecodePacketEntities decodes m and adds it to decoded, which is returned by the previous call. It may be nil.
//
// It can run ahead of ApplyPacketEntities() on another goroutine: what it reads only depends on the schema,
// the instance baselines and the messages before, not on the values of the entities or what handlers do.
// So the methods that change the schema and baselines must not be called while it runs,
// and all decoded messages before them must be decoded with the previous ones.
func (p *parser) DecodePacketEntities(decoded any, m *msg.CSVCMsg_PacketEntities) any {
	d, _ := decoded.(*decodedPackets)
	if d == nil {
		select {
		case d = <-p.decoder.released:
		default:
			d = new(decodedPackets)
		}
	} else if d.applied == len(d.packets) {
		d.reset()
	}

	d.packets = append(d.packets, decodedPacket{
		firstEntity: len(d.entities),
		firstCreate: len(d.creates),
		firstUpdate: len(d.updates),
		size:        len(m.GetEntityData()),
	})
	packet := &d.packets[len(d.packets)-1]
	d.countFrom = packet.firstUpdate

	if packet.full = !m.GetLegacyIsDelta(); packet.full {
		if p.decoder.fullPackets > 0 {
			packet.ignored = true

			return d
		}

		p.decoder.fullPackets++
	}

	p.decoder.budget.credit(packet.size)

	packet.failure = p.decodeEntities(d, m)

	return d
}

// ResetDecoder makes DecodePacketEntities() go on from the entities as they were applied.
// It's needed after ApplyPacketEntities() failed: the entities after the failure weren't applied, but decoded.
// The messages that were decoded and not applied must not be applied anymore.
func (p *parser) ResetDecoder() {
	d := &p.decoder
	d.entities = entityTable[decoderEntity]{}
	d.fullPackets = p.appliedFullPackets
	// the messages that weren't applied are credited again
	d.budget.maxLiveSlots, d.budget.maxBaselineBytes = p.entityBudget.maxLiveSlots, p.entityBudget.maxBaselineBytes
	d.budget.liveSlots -= d.polySlots
	d.polySlots = 0

	reset := func(index int32, e *Entity) {
		if e != nil {
			polySerializers := slices.Clone(e.polySerializers)
			d.polySlots += int64(polySerializersSlots(cap(polySerializers)))
			d.entities.set(index, &decoderEntity{class: e.class, polySerializers: polySerializers})
		}
	}

	for index, e := range p.entities.dense {
		reset(int32(index), e)
	}

	for index, e := range p.entities.other {
		reset(index, e)
	}

	d.budget.liveSlots += d.polySlots
}

// ReleaseDecoded recycles the result of DecodePacketEntities(), it must not be used anymore.
func (p *parser) ReleaseDecoded(decoded any) {
	d, _ := decoded.(*decodedPackets)
	if d == nil || cap(d.updates) > maxReusedUpdates {
		return
	}

	d.reset()

	select {
	case p.decoder.released <- d:
	default:
	}
}

// decodeEntities adds the entities of m to d. If the data is corrupt, it returns the panic value.
func (p *parser) decodeEntities(d *decodedPackets, m *msg.CSVCMsg_PacketEntities) (failure any) {
	var (
		r           = newReader(m.GetEntityData())
		hasVisBits  = m.GetHasPvsVisBitsDeprecated() > 0
		ent         = decodedEntity{index: -1}
		firstUpdate = len(d.updates)
		inFields    bool
	)

	defer func() {
		if failure = recover(); failure != nil && inFields {
			d.dropUnread(firstUpdate)

			ent.failed = true
			ent.endUpdate = uint32(len(d.updates))
			d.entities = append(d.entities, ent)
		}

		r.release()
	}()

	for updates := m.GetUpdatedEntries(); updates > 0; updates-- {
		x := r.peek()
		skipped, size := uBitVar(x)
		ent.index += int32(skipped) + 1
		ent.cmd = entityCmd(x >> size & 3)
		r.skip(size + 2)

		var baseline *decodedBaseline

		if ent.cmd == entityCreate {
			baseline = p.decodeCreate(r, d, ent.index)
		} else if ent.cmd == entityUpdate && hasVisBits && r.readBits(2)&0x01 != 0 {
			continue
		}

		known := p.decoder.entities.at(ent.index)
		if known == nil {
			_panicf("unable to find existing entity %d", ent.index)
		}

		ent.classID = known.class.classId

		if ent.cmd == entityCreate || ent.cmd == entityUpdate {
			inFields = true

			if baseline != nil && baseline.failure != nil {
				panic(baseline.failure)
			}

			p.decoder.growPolySerializers(known)
			d.decode(r, known.class.serializer, known.polySerializers)

			inFields, firstUpdate = false, len(d.updates)
		}

		ent.endUpdate = uint32(firstUpdate)
		d.entities = append(grow(d.entities, 1), ent)
	}

	return nil
}

// decodeCreate reads what's sent for a new entity before its fields and adds it to d. It returns the class' baseline.
func (p *parser) decodeCreate(r *reader, d *decodedPackets, index int32) *decodedBaseline {
	classID := int32(r.readBits(p.classIdSize))
	serial := int32(r.readBits(17))
	r.readVarUint32()

	class := p.classesById[classID]
	if class == nil {
		_panicf("unable to find new class %d", classID)
	}

	create := decodedCreate{class: class, baseline: p.decodedBaseline(class), serial: serial}
	p.decoder.create(index, create)
	d.creates = append(d.creates, create)

	return create.baseline
}

// create sets the entity at index to a new one.
func (d *packetDecoder) create(index int32, create decodedCreate) {
	var polySerializers []*serializer
	if create.baseline != nil {
		polySerializers = create.baseline.polySerializers
	}

	e := d.entities.at(index)
	isNew := e == nil

	if isNew {
		e = new(decoderEntity)
	}

	d.reservePolySerializers(e, len(polySerializers), create.class.classId) // before anything changes, it may panic

	if isNew {
		d.entities.set(index, e)
	}

	e.class = create.class
	e.polySerializers = append(e.polySerializers[:0], polySerializers...)
}

// growPolySerializers adds the polymorphic fields of e's class that it doesn't have yet,
// also those that a later schema added (see parser.ParsePacket()).
func (d *packetDecoder) growPolySerializers(e *decoderEntity) {
	if n := len(e.polySerializers); e.class.polyCount > n {
		d.reservePolySerializers(e, e.class.polyCount, e.class.classId)
		e.polySerializers = e.polySerializers[:e.class.polyCount]
		clear(e.polySerializers[n:]) // the room may have those of a class before
	}
}

// reservePolySerializers makes room for n polymorphic types in e.polySerializers and charges it to the live slots.
// The decoder runs ahead of applying, whose budget would come too late for crafted schemas with many polymorphic fields.
func (d *packetDecoder) reservePolySerializers(e *decoderEntity, n int, classID int32) {
	if n <= cap(e.polySerializers) {
		return
	}

	slots := int64(polySerializersSlots(n) - polySerializersSlots(cap(e.polySerializers)))
	d.budget.spendDecoded(slots, "decoded entities", classID)
	d.polySlots += slots

	polySerializers := make([]*serializer, len(e.polySerializers), n)
	copy(polySerializers, e.polySerializers)
	e.polySerializers = polySerializers
}

// decodedBaseline returns the decoded instance baseline of the class, nil if it has none (some are missing in POV demos).
func (p *parser) decodedBaseline(class *ServerClass) *decodedBaseline {
	data := p.classBaselines[class.classId]
	if data == nil {
		return nil
	}

	b := p.decoder.baselines[class.classId]
	if b != nil && b.serializer == class.serializer {
		return b
	}

	p.decoder.dropBaseline(class.classId)

	b = &decodedBaseline{
		serializer:      class.serializer,
		size:            len(data),
		polySerializers: make([]*serializer, class.polyCount),
	}

	b.decodeAll(data, class.classId, &p.decoder.budget)

	if b.failure == nil { // otherwise it may succeed later, the budget grows
		p.decoder.baselines[class.classId] = b
	}

	return b
}

func (b *decodedBaseline) decodeAll(data []byte, classID int32, budget *entityBudget) {
	r := newReader(data)

	defer func() {
		if b.failure = recover(); b.failure != nil {
			b.dropUnread(0)
		}

		r.release()
	}()

	budget.spendBaseline(len(data), classID)
	b.decode(r, b.serializer, b.polySerializers)

	b.slots = b.fieldUpdates.slots() + int64(polySerializersSlots(len(b.polySerializers)))
	budget.spendDecoded(b.slots, "decoded instance baselines", classID)
}

// dropBaseline removes the decoded baseline of the class from the cache and releases its live slots.
func (d *packetDecoder) dropBaseline(classID int32) {
	if b := d.baselines[classID]; b != nil {
		d.budget.liveSlots -= b.slots
		delete(d.baselines, classID)
	}
}

// next returns the first packet that wasn't applied yet and its entities, and counts it as applied.
func (d *decodedPackets) next() (decodedPacket, []decodedEntity) {
	packet, end := d.packets[d.applied], len(d.entities)
	d.applied++
	d.appliedCreates, d.appliedUpdates = packet.firstCreate, packet.firstUpdate

	if d.applied < len(d.packets) {
		end = d.packets[d.applied].firstEntity
	}

	return packet, d.entities[packet.firstEntity:end]
}

// nextCreate returns what was sent for the next new entity.
func (d *decodedPackets) nextCreate() *decodedCreate {
	d.appliedCreates++

	return &d.creates[d.appliedCreates-1]
}

func (d *decodedPackets) reset() {
	d.fieldUpdates.reset()

	clear(d.packets)
	clear(d.creates)

	d.packets, d.entities, d.creates = d.packets[:0], d.entities[:0], d.creates[:0]
	d.applied, d.appliedCreates, d.appliedUpdates = 0, 0, 0
}
