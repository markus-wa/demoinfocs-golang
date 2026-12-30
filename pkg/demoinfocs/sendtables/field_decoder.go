package sendtables

import (
	"math"
)

// fieldDecoder describes how the value of a field is read from the bitstream, and which type it has.
type fieldDecoder struct {
	kind decoderKind
	bits uint8     // size of decodeBits and decodeSigned, number of components of decodeFloats
	typ  valueKind // type of the value if it's a number
	// quantized has the parameters of decodeQuantized
	quantized *quantizedFloatDecoder
	// elem decodes the components of decodeVector and decodeFloats
	elem *fieldDecoder
}

type decoderKind uint8

// Numbers, see fieldDecoder.number().
const (
	decodeBits      decoderKind = iota // raw bits
	decodeSigned                       // raw bits of an int32
	decodeVarUint                      // varint of at most 32 bits
	decodeVarInt                       // zigzag varint of at most 32 bits
	decodeAmmo                         // varint of the value + 1
	decodeSimTime                      // varint of the number of ticks
	decodeQuantized                    // see quantizedFloatDecoder
	decodeCoord                        // see coord()
	decodeAngle                        // raw bits of an angle in [0, 360)
	decodeAngle180                     // raw bits of an angle in [-180, 180)

	// Other kinds, see fieldUpdates.decodeOther().

	decodeVarUint64
	decodeFixed64
	decodeString
	decodeBytes
	decodeVector     // 3 components elem
	decodeOptVector  // a flag for each of the 3 components elem, then those whose flag is set
	decodeNormal     // a vector of length 1, see reader.read3BitNormal()
	decodeFloats     // a []float32 of bits components elem
	decodeCollection // varint of the number of elements, at most maxFieldIndex
	decodePoly       // a flag whether the pointer is set, then the index of the type in field.polyTypes
)

var (
	booleanDecoder        = fieldDecoder{kind: decodeBits, bits: 1, typ: kindBool}
	stringDecoder         = fieldDecoder{kind: decodeString}
	binaryBlockDecoder    = fieldDecoder{kind: decodeBytes}
	defaultDecoder        = fieldDecoder{kind: decodeVarUint, typ: kindUint32}
	signedDecoder         = fieldDecoder{kind: decodeVarInt, typ: kindInt32}
	floatCoordDecoder     = fieldDecoder{kind: decodeCoord, typ: kindFloat32}
	ammoDecoder           = fieldDecoder{kind: decodeAmmo, typ: kindUint32}
	noscaleDecoder        = fieldDecoder{kind: decodeBits, bits: 32, typ: kindFloat32}
	runeTimeDecoder       = fieldDecoder{kind: decodeBits, bits: 4, typ: kindFloat32}
	simulationTimeDecoder = fieldDecoder{kind: decodeSimTime, typ: kindFloat32}
	unsignedDecoder       = fieldDecoder{kind: decodeVarUint, typ: kindUint64}
	unsigned64Decoder     = fieldDecoder{kind: decodeVarUint64, typ: kindUint64}
	fixed64Decoder        = fieldDecoder{kind: decodeFixed64, typ: kindUint64}
	componentDecoder      = fieldDecoder{kind: decodeBits, bits: 1, typ: kindUint32}
	vectorNormalDecoder   = fieldDecoder{kind: decodeNormal}
	collectionDecoder     = fieldDecoder{kind: decodeCollection}

	qanglePreciseDecoder = fieldDecoder{
		kind: decodeOptVector, elem: &fieldDecoder{kind: decodeAngle180, bits: 20, typ: kindFloat32},
	}
	qangleCoordDecoder = fieldDecoder{kind: decodeOptVector, elem: &floatCoordDecoder}
)

// number decodes a number at the start of x, the next peekedBits bits of the stream.
// It returns the bits of its value (see cell) and its size in the stream, 0 if it isn't one of the number kinds.
func (d *fieldDecoder) number(x uint64) (value uint64, size uint) {
	switch d.kind { //nolint:exhaustive // see decodeOther() for the others
	case decodeBits:
		size = uint(d.bits)

		return x & (1<<(size&63) - 1), size
	case decodeSigned:
		size = uint(d.bits)
		shift := 32 - size

		return uint64(uint32(int32(uint32(x)<<shift) >> shift)), size
	case decodeVarUint:
		v, size := varUint32(x)

		return uint64(v), size
	case decodeVarInt:
		v, size := varUint32(x)

		return uint64(uint32(unZigZag(v))), size
	case decodeAmmo:
		v, size := varUint32(x)

		return uint64(v - 1), size
	case decodeSimTime:
		v, size := varUint32(x)

		return uint64(math.Float32bits(float32(v) * (1.0 / 64))), size
	case decodeQuantized:
		v, size := d.quantized.decode(x)

		return uint64(math.Float32bits(v)), size
	case decodeCoord:
		v, size := coord(x)

		return uint64(math.Float32bits(v)), size
	case decodeAngle:
		return uint64(math.Float32bits(angle(x, uint(d.bits)))), uint(d.bits)
	case decodeAngle180:
		return uint64(math.Float32bits(angle(x, uint(d.bits)) - 180.0)), uint(d.bits)
	}

	return 0, 0
}

// float reads a number of type float32.
func (d *fieldDecoder) float(r *reader) float32 {
	v, size := d.number(r.peek())
	r.skip(size)

	return math.Float32frombits(uint32(v))
}

func (d *fieldDecoder) optVector(r *reader) (v [3]float32) {
	has := r.readBits(3)

	for i := range v {
		if has>>i&1 != 0 {
			v[i] = d.elem.float(r)
		}
	}

	return v
}

// angle returns the angle in [0, 360) of size bits at the start of x.
func angle(x uint64, size uint) float32 {
	return float32(uint32(x&(1<<size-1))) * float32(360.0) / float32(int(1<<size))
}

type fieldFactory func(*field) fieldDecoder

var fieldTypeFactories = map[string]fieldFactory{
	/*
		DemoSimpleEncoders_t { m_Name = "float32"								m_VarType = "NET_DATA_TYPE_FLOAT32" },
		DemoSimpleEncoders_t { m_Name = "CNetworkedQuantizedFloat"				m_VarType = "NET_DATA_TYPE_FLOAT32" },
	*/
	"float32":                  floatFactory,
	"CNetworkedQuantizedFloat": quantizedFactory,

	"uint64": unsigned64Factory,

	/*
		// some things with > 1 component
		DemoSimpleEncoders_t { m_Name = "Vector"								m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="3" },
		DemoSimpleEncoders_t { m_Name = "QAngle"								m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="3" },
		DemoSimpleEncoders_t { m_Name = "Vector2D"								m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="2" },
		DemoSimpleEncoders_t { m_Name = "Vector4D"								m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="4" },
		DemoSimpleEncoders_t { m_Name = "Quaternion"							m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="4" },
		DemoSimpleEncoders_t { m_Name = "CTransform"							m_VarType = "NET_DATA_TYPE_FLOAT32"		m_nComponents="6" },
	*/
	"Vector":     vectorFactory(3),
	"VectorWS":   vectorFactory(3),
	"Vector2D":   vectorFactory(2),
	"Vector4D":   vectorFactory(4),
	"Quaternion": vectorFactory(4),
	"CTransform": vectorFactory(6),

	"CStrongHandle": unsigned64Factory,
	"QAngle":        qangleFactory,
}

var fieldNameDecoders = map[string]fieldDecoder{
	"m_iClip1": ammoDecoder,
}

var fieldTypeDecoders = map[string]fieldDecoder{
	//nolint:godox
	/*
		FIXME: dotabuff/manta doesn't have these?
				DemoSimpleEncoders_t { m_Name = "float32"								m_VarType = "NET_DATA_TYPE_FLOAT32" },
				DemoSimpleEncoders_t { m_Name = "float64"								m_VarType = "NET_DATA_TYPE_FLOAT64" },
	*/
	// "float32": noscaleDecoder,

	/*
		DemoSimpleEncoders_t { m_Name = "bool"									m_VarType = "NET_DATA_TYPE_BOOL" },

		DemoSimpleEncoders_t { m_Name = "char"									m_VarType = "NET_DATA_TYPE_INT64" },
		DemoSimpleEncoders_t { m_Name = "int8"									m_VarType = "NET_DATA_TYPE_INT64" },
		DemoSimpleEncoders_t { m_Name = "int16"									m_VarType = "NET_DATA_TYPE_INT64" },
		DemoSimpleEncoders_t { m_Name = "int32"									m_VarType = "NET_DATA_TYPE_INT64" },
		DemoSimpleEncoders_t { m_Name = "int64"									m_VarType = "NET_DATA_TYPE_INT64" },

		DemoSimpleEncoders_t { m_Name = "uint8"									m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "uint16"								m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "uint32"								m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "uint64"								m_VarType = "NET_DATA_TYPE_UINT64" },

		DemoSimpleEncoders_t { m_Name = "CUtlString"							m_VarType = "NET_DATA_TYPE_STRING" },
		DemoSimpleEncoders_t { m_Name = "CUtlSymbolLarge"						m_VarType = "NET_DATA_TYPE_STRING" },
	*/
	"bool": booleanDecoder,

	"int8":  signedDecoder,
	"int16": signedDecoder,
	"int32": signedDecoder,

	"uint8":  unsignedDecoder,
	"uint16": unsignedDecoder,
	"uint32": unsignedDecoder,

	"char":            stringDecoder,
	"CUtlString":      stringDecoder,
	"CUtlSymbolLarge": stringDecoder,
	"CGlobalSymbol":   stringDecoder,

	// some dotabuff/manta stuff
	"GameTime_t": noscaleDecoder,
	"CHandle":    unsignedDecoder,

	/*
		// some commmon stufff
		DemoSimpleEncoders_t { m_Name = "Color"									m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CUtlStringToken"						m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "EHandle"								m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CEntityHandle"							m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CGameSceneNodeHandle"					m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CStrongHandle"							m_VarType = "NET_DATA_TYPE_UINT64" },
	*/
	"Color":                unsignedDecoder,
	"CUtlStringToken":      unsignedDecoder,
	"EHandle":              unsignedDecoder,
	"CEntityHandle":        unsignedDecoder,
	"CGameSceneNodeHandle": unsignedDecoder,
	"CStrongHandle":        unsignedDecoder,

	"CUtlBinaryBlock": binaryBlockDecoder,

	/*
		/// some commmon stufff
		DemoSimpleEncoders_t { m_Name = "HSequence"								m_VarType = "NET_DATA_TYPE_INT64" },
		DemoSimpleEncoders_t { m_Name = "AttachmentHandle_t"					m_VarType = "NET_DATA_TYPE_UINT64" }, // uint8
		DemoSimpleEncoders_t { m_Name = "CEntityIndex"							m_VarType = "NET_DATA_TYPE_INT64" },
	*/
	"HSequence":          signedDecoder,
	"AttachmentHandle_t": unsignedDecoder,
	"CEntityIndex":       signedDecoder,

	/*
		// bunch of enum types, too
		DemoSimpleEncoders_t { m_Name = "MoveCollide_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "MoveType_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "RenderMode_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "RenderFx_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "SolidType_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "SurroundingBoundsType_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "ModelConfigHandle_t"					m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "NPC_STATE"								m_VarType = "NET_DATA_TYPE_INT64" },	// int32
		DemoSimpleEncoders_t { m_Name = "StanceType_t"							m_VarType = "NET_DATA_TYPE_INT64" },	// int32  ?
		DemoSimpleEncoders_t { m_Name = "AbilityPathType_t"						m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32 ? no neg values
		DemoSimpleEncoders_t { m_Name = "WeaponState_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32 ? no neg values
		DemoSimpleEncoders_t { m_Name = "DoorState_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32 ? no neg values
		DemoSimpleEncoders_t { m_Name = "RagdollBlendDirection"					m_VarType = "NET_DATA_TYPE_INT64" },	// int32  ?
		DemoSimpleEncoders_t { m_Name = "BeamType_t"							m_VarType = "NET_DATA_TYPE_INT64" },	// int32  ?
		DemoSimpleEncoders_t { m_Name = "BeamClipStyle_t"						m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "EntityDisolveType_t"					m_VarType = "NET_DATA_TYPE_INT64" },	// int32  ?
	*/
	"MoveCollide_t":           unsignedDecoder,
	"MoveType_t":              unsignedDecoder,
	"RenderMode_t":            unsignedDecoder,
	"RenderFx_t":              unsignedDecoder,
	"SolidType_t":             unsignedDecoder,
	"SurroundingBoundsType_t": unsignedDecoder,
	"ModelConfigHandle_t":     unsignedDecoder,
	"NPC_STATE":               signedDecoder,
	"StanceType_t":            signedDecoder,
	"WeaponState_t":           unsignedDecoder,
	"DoorState_t":             unsignedDecoder,
	"RagdollBlendDirection":   signedDecoder,
	"BeamType_t":              signedDecoder,
	"BeamClipStyle_t":         unsignedDecoder,
	"EntityDisolveType_t":     signedDecoder,

	/*
		DemoSimpleEncoders_t { m_Name = "ValueRemapperInputType_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "ValueRemapperOutputType_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "ValueRemapperHapticsType_t"			m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "ValueRemapperMomentumType_t"			m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "ValueRemapperRatchetType_t"			m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?

		DemoSimpleEncoders_t { m_Name = "PointWorldTextJustifyHorizontal_t"		m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "PointWorldTextJustifyVertical_t"		m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "PointWorldTextReorientMode_t"			m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?

		DemoSimpleEncoders_t { m_Name = "PoseController_FModType_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "PrecipitationType_t"					m_VarType = "NET_DATA_TYPE_INT64" },	// int32  ?
		DemoSimpleEncoders_t { m_Name = "ShardSolid_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
		DemoSimpleEncoders_t { m_Name = "ShatterPanelMode"						m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32  ?
	*/
	"ValueRemapperInputType_t":          unsignedDecoder,
	"ValueRemapperOutputType_t":         unsignedDecoder,
	"ValueRemapperHapticsType_t":        unsignedDecoder,
	"ValueRemapperMomentumType_t":       unsignedDecoder,
	"ValueRemapperRatchetType_t":        unsignedDecoder,
	"PointWorldTextJustifyHorizontal_t": unsignedDecoder,
	"PointWorldTextJustifyVertical_t":   unsignedDecoder,
	"PointWorldTextReorientMode_t":      unsignedDecoder,
	"PoseController_FModType_t":         unsignedDecoder,
	"PrecipitationType_t":               signedDecoder,
	"ShardSolid_t":                      unsignedDecoder,
	"ShatterPanelMode":                  unsignedDecoder,

	/*
		DemoSimpleEncoders_t{ m_Name = "gender_t"								m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8, deprecated enum type in S2 ?

		DemoSimpleEncoders_t { m_Name = "item_definition_index_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint16/32 depending on game
		DemoSimpleEncoders_t { m_Name = "itemid_t"								m_VarType = "NET_DATA_TYPE_UINT64" },	// uint64
		DemoSimpleEncoders_t { m_Name = "style_index_t"							m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "attributeprovidertypes_t"				m_VarType = "NET_DATA_TYPE_UINT64" },	// uint32 ?
		DemoSimpleEncoders_t { m_Name = "DamageOptions_t"						m_VarType = "NET_DATA_TYPE_UINT64" },	// uint8
		DemoSimpleEncoders_t { m_Name = "ScreenEffectType_t"					m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "MaterialModifyMode_t"					m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "AmmoIndex_t"							m_VarType = "NET_DATA_TYPE_INT64" },	// int8
		DemoSimpleEncoders_t { m_Name = "TakeDamageFlags_t"						m_VarType = "NET_DATA_TYPE_INT64" },	// uint16
	*/
	"gender_t":                 unsignedDecoder,
	"item_definition_index_t":  unsignedDecoder,
	"itemid_t":                 unsignedDecoder,
	"style_index_t":            unsignedDecoder,
	"attributeprovidertypes_t": unsignedDecoder,
	"DamageOptions_t":          unsignedDecoder,
	"ScreenEffectType_t":       unsignedDecoder,
	"MaterialModifyMode_t":     unsignedDecoder,
	"AmmoIndex_t":              signedDecoder,
	"TakeDamageFlags_t":        signedDecoder,

	/*
		// csgo
		DemoSimpleEncoders_t { m_Name = "CSWeaponMode"							m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "ESurvivalSpawnTileState"				m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "SpawnStage_t"							m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "ESurvivalGameRuleDecision_t"			m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "RelativeDamagedDirection_t"			m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CSPlayerState"							m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "MedalRank_t"							m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "CSPlayerBlockingUseAction_t"			m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "MoveMountingAmount_t"					m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "QuestProgress::Reason"					m_VarType = "NET_DATA_TYPE_UINT64" },
		DemoSimpleEncoders_t { m_Name = "tablet_skin_state_t"					m_VarType = "NET_DATA_TYPE_UINT64" },
	*/
	"CSWeaponMode":                unsignedDecoder,
	"ESurvivalSpawnTileState":     unsignedDecoder,
	"SpawnStage_t":                unsignedDecoder,
	"ESurvivalGameRuleDecision_t": unsignedDecoder,
	"RelativeDamagedDirection_t":  unsignedDecoder,
	"CSPlayerState":               unsignedDecoder,
	"MedalRank_t":                 unsignedDecoder,
	"CSPlayerBlockingUseAction_t": unsignedDecoder,
	"MoveMountingAmount_t":        unsignedDecoder,
	"QuestProgress::Reason":       unsignedDecoder,
	"tablet_skin_state_t":         unsignedDecoder,

	"CBodyComponent":    componentDecoder,
	"CPhysicsComponent": componentDecoder,
	"CLightComponent":   componentDecoder,
	"CRenderComponent":  componentDecoder,

	"ResourceId_t": unsigned64Decoder,
}

func unsigned64Factory(f *field) fieldDecoder {
	switch f.encoder { //nolint:gocritic
	case "fixed64":
		return fixed64Decoder
	}

	return unsigned64Decoder
}

func floatFactory(f *field) fieldDecoder {
	switch f.encoder {
	case "coord":
		return floatCoordDecoder
	case "simtime":
		return simulationTimeDecoder
	case "runetime":
		return runeTimeDecoder
	}

	if f.bitCount == nil || (*f.bitCount <= 0 || *f.bitCount >= 32) {
		return noscaleDecoder
	}

	return quantizedFactory(f)
}

func quantizedFactory(f *field) fieldDecoder {
	if f.bitCount == nil || (*f.bitCount <= 0 || *f.bitCount >= 32) {
		return noscaleDecoder
	}

	return fieldDecoder{
		kind:      decodeQuantized,
		typ:       kindFloat32,
		quantized: newQuantizedFloatDecoder(f.bitCount, f.encodeFlags, f.lowValue, f.highValue),
	}
}

func vectorFactory(n uint8) fieldFactory {
	return func(f *field) fieldDecoder {
		if n == 3 && f.encoder == "normal" {
			return vectorNormalDecoder
		}

		elem := floatFactory(f)

		if n == 3 {
			return fieldDecoder{kind: decodeVector, elem: &elem}
		}

		return fieldDecoder{kind: decodeFloats, bits: n, elem: &elem}
	}
}

func qangleFactory(f *field) fieldDecoder {
	if f.encoder == "qangle_precise" {
		return qanglePreciseDecoder
	}

	if f.bitCount != nil && *f.bitCount != 0 {
		if *f.bitCount < 0 {
			_panicf("QAngle field %q has an invalid bit count %d", f.name, *f.bitCount)
		}

		// A 32-bit (or wider) QAngle component is a full-precision noscale float32, not a scaled
		// angle. Reading it as an angle would map the raw IEEE bits into [0,360) and garble the value (e.g.
		// m_aimPunchAngle reading a near-constant ~265-273 deg). Mirror floatFactory's noscale guard.
		if *f.bitCount >= 32 {
			return fieldDecoder{kind: decodeVector, elem: &noscaleDecoder}
		}

		elem := fieldDecoder{kind: decodeAngle, bits: uint8(*f.bitCount), typ: kindFloat32}

		return fieldDecoder{kind: decodeVector, elem: &elem}
	}

	return qangleCoordDecoder
}

// fixedWidthBits maps the fixedN encoders of integers to their width in bits.
var fixedWidthBits = map[string]uint8{
	"fixed8":  8,
	"fixed16": 16,
	"fixed32": 32,
}

// fixedWidthFactory handles the fixedN encoders of integers: N raw bits instead of a varint.
// Since the 2026-11-11 update CS2 sends most 8-bit fields with "fixed8" (e.g.
// CCSPlayerController.m_recentKillQueue, m_iTeamNum, m_iCompetitiveRankType). Read as a varint,
// any value >= 128 consumes an extra byte and misaligns the rest of the packet.
//
// The value keeps the type the varint decoder of baseType returns, so property getters don't
// change: int32 (sign-extended) for signedDecoder, uint64 for unsignedDecoder and uint32 for
// defaultDecoder (base types without a decoder of their own).
// Returns false if f has no fixedN encoder or baseType isn't an integer type (floats, vectors,
// bools, strings, ...), which then keep their own decoder.
//
// The encoder decides the wire width, so this must run before fieldNameDecoders and
// fieldTypeDecoders, which would read a varint.
func fixedWidthFactory(f *field, baseType string) (fieldDecoder, bool) {
	n, ok := fixedWidthBits[f.encoder]
	if !ok {
		return fieldDecoder{}, false
	}

	if _, ok := fieldTypeFactories[baseType]; ok {
		return fieldDecoder{}, false
	}

	varint, ok := fieldTypeDecoders[baseType]

	switch {
	case !ok:
		return fieldDecoder{kind: decodeBits, bits: n, typ: kindUint32}, true
	case varint == signedDecoder:
		return fieldDecoder{kind: decodeSigned, bits: n, typ: kindInt32}, true
	case varint == unsignedDecoder:
		return fieldDecoder{kind: decodeBits, bits: n, typ: kindUint64}, true
	}

	return fieldDecoder{}, false
}

func findDecoder(f *field) fieldDecoder {
	if d, ok := fixedWidthFactory(f, f.fieldType.baseType); ok {
		return d
	}

	if v, ok := fieldTypeFactories[f.fieldType.baseType]; ok {
		return v(f)
	}

	if v, ok := fieldNameDecoders[f.varName]; ok {
		return v
	}

	if v, ok := fieldTypeDecoders[f.fieldType.baseType]; ok {
		return v
	}

	return defaultDecoder
}

func findDecoderByBaseType(f *field) fieldDecoder {
	if d, ok := fixedWidthFactory(f, f.fieldType.genericType.baseType); ok {
		return d
	}

	if v, ok := fieldTypeFactories[f.fieldType.genericType.baseType]; ok {
		return v(f)
	}

	if v, ok := fieldTypeDecoders[f.fieldType.genericType.baseType]; ok {
		return v
	}

	return defaultDecoder
}
