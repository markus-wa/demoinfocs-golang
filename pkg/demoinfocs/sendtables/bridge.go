package sendtables

import "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stbridge"

// The parser constructor, the registration of the parser's own entity callbacks and its reads, see stbridge.
// The callbacks skip tagging their panics as user-code panics, unlike the public registration methods.
func init() {
	stbridge.NewParser = func() any {
		return newParser()
	}
	stbridge.OnUpdate = func(prop, handler any) {
		h := handler.(PropertyUpdateHandler)
		prop.(*Property).onUpdate(&h)
	}
	stbridge.OnEntityCreated = func(class, handler any) {
		class.(*ServerClass).onEntityCreated(handler.(EntityCreatedHandler))
	}
	stbridge.BindProperty = func(entity any, prop string, variable any, t stbridge.PropertyValueType) {
		entity.(*Entity).bindProperty(prop, variable, t)
	}
	stbridge.ArrayElements = func(entity any, prop string) stbridge.Array {
		if arr := entity.(*Entity).arrayElements(prop); arr != nil {
			return arr
		}

		return nil
	}
	stbridge.ArrayLen = func(entity any, prop string) (int, bool) {
		return entity.(*Entity).arrayLen(prop)
	}
	stbridge.Uint64 = func(prop any) (uint64, bool) {
		p := prop.(*Property)
		if bits, ok := p.cell().numberBits(kindUint64); ok {
			return bits, true
		}

		v := p.Value()
		if v.Any == nil {
			return 0, false
		}

		return v.Uint64(), true
	}
	stbridge.HasProperty = func(class any, prop string) bool {
		return class.(*ServerClass).hasProperty(prop)
	}
	stbridge.OnDestroy = func(entity any, delegate func()) {
		entity.(*Entity).addOnDestroy(delegate)
	}
	stbridge.OnCreateFinished = func(entity any, delegate func()) {
		entity.(*Entity).addOnCreateFinished(delegate)
	}
	stbridge.OnUpdateFinished = func(entity any, delegate func()) {
		entity.(*Entity).addOnUpdateFinished(delegate)
	}
}
