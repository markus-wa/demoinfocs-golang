package sendtables

import (
	"strings"
)

type serializer struct {
	name            string
	version         int32
	fields          []*field
	indexes         map[string]int // see fieldIndexes()
	fieldNameChecks map[string]bool
}

func newSerializer(name string, version int32) *serializer {
	return &serializer{
		name:            name,
		version:         version,
		fields:          []*field{},
		fieldNameChecks: make(map[string]bool),
	}
}

// fieldIndexes returns the indexes of the fields by name. They're built when they're used first,
// as most serializers of a demo never need them.
func (s *serializer) fieldIndexes() map[string]int {
	if s.indexes == nil {
		s.indexes = make(map[string]int, len(s.fields))
		for i, f := range s.fields {
			s.indexes[f.name] = i
		}
	}

	return s.indexes
}

func (s *serializer) getNameForFieldPath(fp *fieldPath, pos int32, ps []*serializer) []string {
	return s.fields[fp.path[pos]].getNameForFieldPath(fp, pos+1, ps)
}

// levelOf returns the fields of the level of fp's last component.
// It panics if an index of an element is out of range, like applying fp would, see fieldState.grow().
func (s *serializer) levelOf(fp *fieldPath, ps []*serializer) fieldLevel {
	level := fieldLevel{fields: s.fields}
	for _, z := range fp.path[:fp.last] {
		if level.elem != nil {
			validateFieldIndex(int(z), fp)
		}

		level = level.field(int(z)).below(fp, ps)
	}

	return level
}

func (s *serializer) getFieldPathForName(fp *fieldPath, name string, ps []*serializer) bool {
	indexes := s.fieldIndexes()

	if i, ok := indexes[name]; ok {
		fp.path[fp.last] = int32(i)
		return true
	}

	// Fields disambiguated with their sendNode contain dots in their own name
	// (e.g. m_AttributeList.m_Attributes), so the prefix before any dot may be
	// the field name. Try each dot position and backtrack on failure.
	for dotIndex := strings.Index(name, "."); dotIndex != -1; {
		nameBeforeDot := name[:dotIndex]
		if i, ok := indexes[nameBeforeDot]; ok {
			last := fp.last
			fp.path[fp.last] = int32(i)
			fp.last++

			if s.fields[i].getFieldPathForName(fp, name[dotIndex+1:], ps) {
				return true
			}

			fp.last = last
		}

		next := strings.Index(name[dotIndex+1:], ".")
		if next == -1 {
			break
		}

		dotIndex += 1 + next
	}

	return false
}

func (s *serializer) getFieldPaths(fp *fieldPath, state *fieldState, ps []*serializer) []fieldPath {
	results := make([]fieldPath, 0, 4)

	for i, f := range s.fields {
		fp.path[fp.last] = int32(i)
		results = append(results, f.getFieldPaths(fp, state, ps)...)
	}

	return results
}

func (s *serializer) addField(f *field) {
	s.fields = append(s.fields, f)
	s.indexes = nil
}

// resolveFieldNameCollisions disambiguates fields that share a varName within
// the same serializer and are distinguished on the wire only by their
// send_node — e.g. CCSPlayerPawn declares m_vecX/m_vecY/m_vecZ twice, once
// under m_vecVelocity and once under m_vecViewOffset, so name-based lookups
// would otherwise resolve to whichever was registered last and shadow the
// other. Affected fields are renamed to sendNode+"."+varName, the only name
// they can be looked up by; the bare varName doesn't resolve to them any more.
//
// Field objects are shared between serializers (a class serializer re-lists
// its parents' fields), so renames are applied globally after a full detection
// pass and their indexes by name are built anew.
// serializers must contain every instance created for the message, including
// ones shadowed by a later version of the same serializer name.
func resolveFieldNameCollisions(serializers []*serializer) {
	type declaration struct {
		*field
		in *serializer
	}

	renamed := make(map[*field]bool)
	last := make(map[string]declaration) // by name

	for _, s := range serializers {
		for _, f := range s.fields {
			if prev := last[f.name]; prev.in == s && prev.field != f && prev.sendNode != f.sendNode {
				if prev.sendNode != "" {
					renamed[prev.field] = true
				}

				if f.sendNode != "" {
					renamed[f] = true
				}
			}

			last[f.name] = declaration{f, s}
		}
	}

	if len(renamed) == 0 {
		return
	}

	for f := range renamed {
		f.name = f.sendNode + "." + f.varName
	}

	for _, s := range serializers {
		s.indexes = nil
	}
}

func (s *serializer) checkFieldName(name string) bool {
	ok, exists := s.fieldNameChecks[name]
	if !exists {
		ok = s.getFieldPathForName(newFieldPath(), name, nil)
		s.fieldNameChecks[name] = ok
	}

	return ok
}

// maxPolyID returns the highest polymorphic serializer ID reachable from s,
// including through polymorphic type alternatives, or -1 if none.
//
// It is used to size the per-entity polySerializers slice of classes so that
// only classes that can actually reach polymorphic pointer fields pay for the
// per-entity tracking and lose the shared fast paths.
//
// cache memoizes results across calls, but only fully computed ones: a
// traversal that crosses a back-edge into a node still being computed (a
// serializer cycle, which flattened-serializer data cannot produce) never
// writes an understated value to the cache. Intermediate results on such a
// path may be lower bounds, but the value returned by a top-level call is
// exact — every reachable node's own poly IDs are aggregated on the way up —
// so a later top-level call on a node crossed mid-cycle simply recomputes it.
func (s *serializer) maxPolyID(cache map[*serializer]int) int {
	m, _ := s.maxPolyIDRec(cache, make(map[*serializer]bool, 8))

	return m
}

func (s *serializer) maxPolyIDRec(cache map[*serializer]int, visiting map[*serializer]bool) (int, bool) {
	if s == nil {
		return -1, true
	}

	if v, ok := cache[s]; ok {
		return v, true
	}

	if visiting[s] {
		// Back-edge into an in-progress traversal: contributes no value (its
		// poly IDs are already counted by the in-progress ancestor) but marks
		// the path as non-memoizable.
		return -1, false
	}

	visiting[s] = true

	maxID := -1
	complete := true

	consider := func(m int, ok bool) {
		// The value is always a valid contribution to the traversed aggregate
		// — back-edges only skip in-progress ancestors, whose own subtrees are
		// still counted above them, so the top-level result is exact. Only the
		// completeness flag decides whether this node may be memoized.
		if m > maxID {
			maxID = m
		}

		if !ok {
			complete = false
		}
	}

	for _, f := range s.fields {
		consider(f.polySerializerID, true)

		m, ok := f.serializer.maxPolyIDRec(cache, visiting)
		consider(m, ok)

		for _, pt := range f.polyTypes {
			m, ok := pt.maxPolyIDRec(cache, visiting)
			consider(m, ok)
		}
	}

	delete(visiting, s)

	if complete {
		cache[s] = maxID
	}

	return maxID, complete
}
