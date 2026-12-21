package sendtables

import (
	"fmt"
	"strconv"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

const (
	fieldModelSimple = iota
	fieldModelFixedArray
	fieldModelFixedTable
	fieldModelVariableArray
	fieldModelVariableTable
)

// polyUpdate is the decoded update of a polymorphic pointer.
// id is the field's polySerializerID; ser is the newly selected serializer
// (nil when the pointer is inactive / boolean was false).
type polyUpdate struct {
	id  int
	ser *serializer
}

type field struct {
	// decoder decodes the value sent for the field itself: that of a simple field, the size of a collection,
	// or whether a pointer is set.
	decoder fieldDecoder
	// elem describes the elements of a collection: the decoder of their values or their serializer.
	elem *field

	varName string
	// name is the canonical field name: the varName, prefixed with the sendNode
	// when another field in the same serializer shares the varName and only the
	// send_node distinguishes them on the wire
	// (e.g. m_vecVelocity.m_vecX vs m_vecViewOffset.m_vecX).
	name              string
	varType           string
	sendNode          string
	serializerName    string
	serializerVersion int32
	encoder           string
	encodeFlags       *int32
	bitCount          *int32
	lowValue          *float32
	highValue         *float32
	fieldType         *fieldType
	serializer        *serializer
	model             int
	polyTypes         []*serializer
	// polySerializerID is ≥ 0 for polymorphic fixed-table fields; -1 otherwise.
	// It indexes into the per-entity polySerializers slice, so the active
	// serializer is tracked per entity rather than on the shared field object.
	polySerializerID int
}

func newField(serializers map[string]*serializer, ser *msg.CSVCMsg_FlattenedSerializer, f *msg.ProtoFlattenedSerializerFieldT) *field {
	resolve := func(p *int32) string {
		if p == nil {
			return ""
		}

		return ser.GetSymbols()[*p]
	}

	x := &field{
		varName:           resolve(f.VarNameSym),
		varType:           resolve(f.VarTypeSym),
		sendNode:          resolve(f.SendNodeSym),
		serializerName:    resolve(f.FieldSerializerNameSym),
		serializerVersion: f.GetFieldSerializerVersion(),
		encoder:           resolve(f.VarEncoderSym),
		encodeFlags:       f.EncodeFlags,
		bitCount:          f.BitCount,
		lowValue:          f.LowValue,
		highValue:         f.HighValue,
		model:             fieldModelSimple,
		polySerializerID:  -1,
	}

	if len(f.PolymorphicTypes) > 0 {
		// Build combined slice: [0] = default/field serializer, [1..N] = polymorphic alternatives.
		// The ubitvar read from the bitstream is a direct index into this slice, where
		// 0 selects the field's own serializer and 1..N select the polymorphic variants.
		x.polyTypes = make([]*serializer, len(f.PolymorphicTypes)+1)
		x.polyTypes[0] = serializers[x.serializerName]

		if x.polyTypes[0] == nil {
			_panicf("polymorphic field %q: unknown serializer %q (missing or forward-declared)", x.varName, x.serializerName)
		}

		for i, t := range f.PolymorphicTypes {
			name := resolve(t.PolymorphicFieldSerializerNameSym)
			x.polyTypes[i+1] = serializers[name]

			if x.polyTypes[i+1] == nil {
				_panicf("polymorphic field %q: unknown serializer %q (missing or forward-declared)", x.varName, name)
			}
		}
	}

	if x.sendNode == "(root)" {
		x.sendNode = ""
	}

	x.name = x.varName

	return x
}

func (f *field) setModel(model int) {
	f.model = model

	switch model {
	case fieldModelFixedTable:
		// Fixed pointer: single serializer, never changes type.
		// Only a boolean is read from the stream; serializer is on the field.
		f.decoder = booleanDecoder

		if len(f.polyTypes) > 0 {
			f.decoder = fieldDecoder{kind: decodePoly}
		}

	case fieldModelVariableArray:
		if f.fieldType.genericType == nil {
			_panicf("no generic type for variable array field %#v", f)
		}

		f.decoder = collectionDecoder
		f.elem = &field{
			decoder: findDecoderByBaseType(f),
			model:   fieldModelVariableArray,
			elem:    &field{decoder: collectionDecoder, model: fieldModelSimple},
		}

	case fieldModelVariableTable:
		f.decoder = collectionDecoder
		f.elem = &field{
			decoder:          collectionDecoder,
			model:            fieldModelFixedTable,
			serializer:       f.serializer,
			polySerializerID: -1,
		}

	case fieldModelFixedArray, fieldModelSimple:
		f.decoder = findDecoder(f)
	}
}

// activeSerializer returns the serializer of the fields of a fixed table, nil if it's an inactive polymorphic pointer.
// ps are the active serializers of the polymorphic pointers, see Entity.polySerializers.
func (f *field) activeSerializer(ps []*serializer) *serializer {
	if f.polySerializerID >= 0 && f.polySerializerID < len(ps) {
		return ps[f.polySerializerID]
	}

	return f.serializer
}

// fieldLevel has the fields of one level of a field path.
type fieldLevel struct {
	fields []*field // by index
	elem   *field   // the field at every index if it's not nil
}

func (l *fieldLevel) field(z int) *field {
	if l.elem != nil {
		return l.elem
	}

	return l.fields[z]
}

// below returns the fields below f. Below a value (only in corrupt data) it's the field itself.
func (f *field) below(fp *fieldPath, ps []*serializer) fieldLevel {
	switch f.model {
	case fieldModelFixedTable:
		ser := f.activeSerializer(ps)
		if ser == nil {
			// A sub-field update under a polymorphic pointer that has no active
			// serializer. Field paths are emitted in ascending order, so the
			// pointer's own update (which selects the type) always precedes its
			// sub-fields within an entity's stream — reaching this means the
			// tracked per-entity type has desynced from the encoder's. Fail
			// loudly instead of skipping the value bits and misreading the
			// rest of the packet.
			_panicf("no serializer for polymorphic pointer at field path %v: corrupt or desynced demo bitstream", fp.components())
		}

		return fieldLevel{fields: ser.fields}
	case fieldModelVariableArray, fieldModelVariableTable:
		return fieldLevel{elem: f.elem}
	}

	return fieldLevel{elem: f}
}

func (f *field) getNameForFieldPath(fp *fieldPath, pos int32, ps []*serializer) []string {
	x := []string{f.name}

	switch f.model {
	case fieldModelFixedArray:
		if fp.last == pos {
			x = append(x, fmt.Sprintf("%04d", fp.path[pos]))
		}

	case fieldModelFixedTable:
		if fp.last >= pos {
			if ser := f.activeSerializer(ps); ser != nil {
				x = append(x, ser.getNameForFieldPath(fp, pos, ps)...)
			}
		}

	case fieldModelVariableArray:
		if fp.last == pos {
			x = append(x, fmt.Sprintf("%04d", fp.path[pos]))
		}

	case fieldModelVariableTable:
		if fp.last != pos-1 {
			x = append(x, fmt.Sprintf("%04d", fp.path[pos]))
			if fp.last != pos {
				x = append(x, f.serializer.getNameForFieldPath(fp, pos+1, ps)...)
			}
		}
	}

	return x
}

// getFieldPathForName resolves the remainder of a dotted name below this field.
// What the remainder looks like depends on the field's model:
//
//	array:          "0014"                    (m_pWeaponServices.m_iAmmo.0014 after m_iAmmo)
//	fixed table:    "m_iAmmo.0014"            (after m_pWeaponServices; nothing is consumed here, the sub-serializer resolves the remainder from its own fields)
//	variable table: "0007.m_nCount"           (after m_weaponPurchasesThisMatch.m_weaponPurchases)
//	simple:         nothing may remain, so any remainder fails
//
// It must not panic on names that don't resolve: since disambiguated field
// names contain dots themselves, the serializer-level walk tries each dot as
// a possible boundary and backtracks through here on failure — e.g. it may
// descend into a field "m_x" with the remainder "m_sub.0001.m_y2", which must
// return false so the walk can retry with the longer prefix "m_x.m_sub".
func (f *field) getFieldPathForName(fp *fieldPath, name string, ps []*serializer) bool {
	switch f.model {
	case fieldModelFixedArray, fieldModelVariableArray:
		i, ok := atoi4(name)
		if !ok {
			return false
		}

		fp.path[fp.last] = i

		return true

	case fieldModelFixedTable:
		ser := f.activeSerializer(ps)
		if ser == nil {
			return false
		}

		return ser.getFieldPathForName(fp, name, ps)

	case fieldModelVariableTable:
		if len(name) < 6 || name[4] != '.' {
			return false
		}

		i, ok := atoi4(name[:4])
		if !ok {
			return false
		}

		fp.path[fp.last] = i
		fp.last++

		return f.serializer.getFieldPathForName(fp, name[5:], ps)
	}

	return false
}

//nolint:gocognit,funlen
func (f *field) getFieldPaths(fp *fieldPath, state *fieldState, ps []*serializer) []fieldPath {
	x := make([]fieldPath, 0, 1)

	switch f.model {
	case fieldModelFixedArray:
		if sub := stateAtField(state, fp); sub != nil {
			fp.last++

			for i := range sub.state {
				if sub.state[i].ref != nil {
					fp.path[fp.last] = int32(i)
					x = append(x, *fp)
				}
			}

			fp.last--
		}

	case fieldModelFixedTable:
		if sub := stateAtField(state, fp); sub != nil {
			if ser := f.activeSerializer(ps); ser != nil {
				fp.last++
				x = append(x, ser.getFieldPaths(fp, sub, ps)...)
				fp.last--
			}
		}

	case fieldModelVariableArray:
		if sub := stateAtField(state, fp); sub != nil {
			fp.last++

			for i := range sub.state {
				if sub.state[i].ref != nil {
					fp.path[fp.last] = int32(i)
					x = append(x, *fp)
				}
			}

			fp.last--
		}

	case fieldModelVariableTable:
		if sub := stateAtField(state, fp); sub != nil {
			fp.last += 2

			for i := range sub.state {
				if vv := sub.state[i].fields(); vv != nil {
					fp.path[fp.last-1] = int32(i)
					x = append(x, f.serializer.getFieldPaths(fp, vv, ps)...)
				}
			}

			fp.last -= 2
		}

	case fieldModelSimple:
		x = append(x, *fp)
	}

	return x
}

// stateAtField returns the fieldState stored at the state slot of the current
// field during a getFieldPaths traversal, nil if there is none.
//
// state is the fieldState of the serializer currently being enumerated, and the
// current field's component within it is fp.path[fp.last] (set by
// serializer.getFieldPaths before calling into this field). Once a table has
// been descended, state is the enclosing table's fieldState while fp keeps the
// full path from the serializer root, so a full-path state lookup would
// mis-index (this previously broke enumeration of tables nested under tables,
// e.g. polymorphic pointer sub-fields).
func stateAtField(state *fieldState, fp *fieldPath) *fieldState {
	i := int(fp.path[fp.last])

	if i < 0 || i >= len(state.state) {
		return nil
	}

	return state.state[i].fields()
}

// atoi4 parses a 4-digit array-index segment (e.g. "0007") as generated by
// getNameForFieldPath.
func atoi4(s string) (int32, bool) {
	if len(s) != 4 {
		return 0, false
	}

	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n < 0 {
		return 0, false
	}

	return int32(n), true
}
