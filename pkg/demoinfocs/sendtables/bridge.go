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
	stbridge.Number = func(prop any, kind stbridge.NumberKind) (uint64, bool) {
		return prop.(*Property).cell().numberBits(numberKinds[kind])
	}
	stbridge.Vector = func(prop any) ([3]float32, bool) {
		c := prop.(*Property).cell()
		if c == nil || c.ref == nil || c.ref.kind != kindVector {
			return [3]float32{}, false
		}

		return c.ref.vector, true
	}
	stbridge.Version = func(entity any) uint64 {
		return entity.(*Entity).version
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

// numberKinds are the kinds of the cells with the numbers of stbridge.NumberKind.
var numberKinds = [...]valueKind{
	stbridge.NumberBool:    kindBool,
	stbridge.NumberInt32:   kindInt32,
	stbridge.NumberUint32:  kindUint32,
	stbridge.NumberUint64:  kindUint64,
	stbridge.NumberFloat32: kindFloat32,
}
