package sendtables

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// packetDecoder is the part of the parser that decodes PacketEntities messages, see parser.DecodePacketEntities().
type packetDecoder struct {
	fullPackets int
	entities    entityTable[decoderEntity]
	baselines   map[int32]*decodedBaseline // by class ID, decoded when they're used first
	budget      entityBudget               // only for the baselines. Applying has its own, which is behind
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
	failure         any // the panic value if it couldn't be decoded completely
}

// decodedPackets are consecutive decoded PacketEntities messages.
type decodedPackets struct {
	fieldUpdates

	packets  []decodedPacket
	entities []decodedEntity

	applied        int // the number of packets that were applied
	appliedUpdates int // the number of updates that were applied, or belong to packets that couldn't be
}

type decodedPacket struct {
	firstEntity, firstUpdate int

	size    int // of the entity data
	ignored bool
	failure any // the panic value if it couldn't be decoded completely, the entities before are still applied
}

// decodedEntity is the entry of an entity in a PacketEntities message.
type decodedEntity struct {
	class     *ServerClass
	baseline  *decodedBaseline // only of entityCreate, nil if the class has none
	index     int32
	serial    int32  // only of entityCreate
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

	d.packets = append(d.packets, decodedPacket{firstEntity: len(d.entities), firstUpdate: len(d.updates), size: len(m.GetEntityData())})
	packet := &d.packets[len(d.packets)-1]

	if !m.GetLegacyIsDelta() {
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

		if ent.cmd == entityCreate {
			p.decodeCreate(r, &ent)
		} else if ent.cmd == entityUpdate && hasVisBits && r.readBits(2)&0x01 != 0 {
			continue
		}

		known := p.decoder.entities.at(ent.index)
		if known == nil {
			_panicf("unable to find existing entity %d", ent.index)
		}

		ent.class = known.class

		if ent.cmd == entityCreate || ent.cmd == entityUpdate {
			inFields = true

			if ent.baseline != nil && ent.baseline.failure != nil {
				panic(ent.baseline.failure)
			}

			known.growPolySerializers()
			d.decode(r, known.class.serializer, known.polySerializers)

			inFields = false
			firstUpdate = len(d.updates)
		}

		ent.endUpdate = uint32(firstUpdate)
		d.entities = append(grow(d.entities, 1), ent)
		ent.baseline, ent.serial = nil, 0
	}

	return nil
}

// decodeCreate reads what's sent for a new entity before its fields.
func (p *parser) decodeCreate(r *reader, ent *decodedEntity) {
	classID := int32(r.readBits(p.classIdSize))
	ent.serial = int32(r.readBits(17))
	r.readVarUint32()

	ent.class = p.classesById[classID]
	if ent.class == nil {
		_panicf("unable to find new class %d", classID)
	}

	ent.baseline = p.decodedBaseline(ent.class)
	p.decoder.create(ent)
}

// create sets the entity at ent.index to a new one.
func (d *packetDecoder) create(ent *decodedEntity) {
	e := d.entities.at(ent.index)
	if e == nil {
		e = new(decoderEntity)
		d.entities.set(ent.index, e)
	}

	e.class = ent.class
	e.polySerializers = e.polySerializers[:0]

	if ent.baseline != nil {
		e.polySerializers = append(e.polySerializers, ent.baseline.polySerializers...)
	}
}

// growPolySerializers adds the polymorphic fields of e's class that it doesn't have yet,
// also those that a later schema added (see parser.ParsePacket()).
func (e *decoderEntity) growPolySerializers() {
	if n := e.class.polyCount - len(e.polySerializers); n > 0 {
		e.polySerializers = append(e.polySerializers, make([]*serializer, n)...)
	}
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
}

// next returns the first packet that wasn't applied yet and its entities, and counts it as applied.
func (d *decodedPackets) next() (decodedPacket, []decodedEntity) {
	packet, end := d.packets[d.applied], len(d.entities)
	d.applied++
	d.appliedUpdates = packet.firstUpdate

	if d.applied < len(d.packets) {
		end = d.packets[d.applied].firstEntity
	}

	return packet, d.entities[packet.firstEntity:end]
}

func (d *decodedPackets) reset() {
	d.fieldUpdates.reset()

	clear(d.packets)
	clear(d.entities)

	d.packets, d.entities, d.applied, d.appliedUpdates = d.packets[:0], d.entities[:0], 0, 0
}
