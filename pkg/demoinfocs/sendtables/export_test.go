package sendtables

import "testing"

// PolyPawn is a CCSPlayerPawn whose m_pItemServices is polymorphic: only one of its two types has m_bHasHelmet.
type PolyPawn struct {
	*Entity
	withHelmet, withoutHelmet *serializer
}

// NewPolyPawn returns a PolyPawn without an active type.
func NewPolyPawn(t *testing.T) *PolyPawn {
	t.Helper()

	cls, withHelmet, withoutHelmet := polyTestClass(t)
	cls.name = "CCSPlayerPawn"

	services := cls.serializer.fields[1]
	services.name, services.varName = "m_pItemServices", "m_pItemServices"
	cls.serializer = newSerializer("CCSPlayerPawn", 0)
	cls.serializer.addField(simpleField("m_iHealth", ""))
	cls.serializer.addField(services)
	withHelmet.addField(simpleField("m_bHasHelmet", ""))

	return &PolyPawn{Entity: newEntity(1, 1, cls), withHelmet: withHelmet, withoutHelmet: withoutHelmet}
}

// Activate makes the type with or without m_bHasHelmet the active one.
func (p *PolyPawn) Activate(helmet bool) {
	ser := p.withoutHelmet
	if helmet {
		ser = p.withHelmet
	}

	p.applyPolyUpdate(&polyUpdate{id: 0, ser: ser})
}

// SetHelmet writes m_bHasHelmet's field, whatever type is active.
func (p *PolyPawn) SetHelmet(v bool) {
	fp := polySubPath()
	fp.path[1] = 1
	p.state.set(fp, v)
}

// Reenter re-creates the entity with the same serial and without any values, which resets the active type.
func (p *PolyPawn) Reenter(t *testing.T) {
	t.Helper()

	w := &bitWriter{}
	w.fieldPathOp(t, "FieldPathEncodeFinish")

	r := newReader(w.buf)
	defer r.release()

	budget := newEntityBudget()
	paths := []*fieldPath(nil)

	p.reenter(r, nil, &paths, &budget)
}
