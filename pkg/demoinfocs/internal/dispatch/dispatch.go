// Package dispatch calls the handlers that are registered for the type of an object.
//
// Intended for internal use only.
package dispatch

import (
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
)

// Dispatcher holds handlers and dispatches objects to them. The zero value is ready to use.
// All methods may be called from any goroutine and from inside handlers.
type Dispatcher struct {
	mu       sync.Mutex // guards changes of both fields
	handlers []*handler // in registration order

	// The handlers of each type of object dispatched so far.
	// The map isn't changed but replaced, so Dispatch() doesn't have to lock.
	byType atomic.Pointer[map[reflect.Type]*Handlers]
}

// Handlers are the handlers of a type of object, see Dispatcher.HandlersOf().
type Handlers struct {
	list atomic.Pointer[handlerList] // not changed but replaced, see Dispatcher.byType
}

type handlerList struct {
	handlers []*handler
	user     bool // whether some of them are user code
}

type handler struct {
	call func(object any)
	t    reflect.Type // the parameter type of the handler
	user bool
}

// RegisterHandler registers a handler of user code for objects of type T, or of a type that's assignable to T
// (e.g. all that implement T if it's an interface).
// Its panics are tagged as user-code panics, see panics.GuardUser().
//
// The returned function removes the handler, calling it more than once has no further effect.
// Dispatch() calls that are in progress aren't affected by registering or removing handlers.
func (d *Dispatcher) RegisterHandler[T any](h func(T)) (unregister func()) {
	return d.register(reflect.TypeFor[T](), true, func(object any) {
		defer panics.GuardUser()

		h(assign[T](object))
	})
}

// RegisterInternalHandler is RegisterHandler() for handlers of the library itself: their panics aren't tagged.
func (d *Dispatcher) RegisterInternalHandler[T any](h func(T)) {
	d.register(reflect.TypeFor[T](), false, func(object any) {
		h(assign[T](object))
	})
}

// assign returns object as T, its type must be assignable to T.
func assign[T any](object any) T {
	if o, ok := object.(T); ok {
		return o
	}

	// Either T or the object's type isn't named, e.g. struct{}.
	return reflect.ValueOf(object).Convert(reflect.TypeFor[T]()).Interface().(T) //nolint:forcetypeassert // converted to T
}

func (d *Dispatcher) register(t reflect.Type, user bool, call func(any)) (unregister func()) {
	h := &handler{call: call, t: t, user: user}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.handlers = append(d.handlers, h)
	d.update(t)

	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()

		d.handlers = slices.DeleteFunc(d.handlers, func(other *handler) bool { return other == h })
		d.update(t)
	}
}

// UnregisterAllHandlers removes all handlers.
func (d *Dispatcher) UnregisterAllHandlers() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.handlers = nil

	if byType := d.byType.Load(); byType != nil {
		for _, handlers := range *byType {
			handlers.list.Store(new(handlerList))
		}
	}
}

// update applies a change of the handlers with parameter type t to byType, d.mu must be held.
func (d *Dispatcher) update(t reflect.Type) {
	byType := d.byType.Load()
	if byType == nil {
		return
	}

	for object, handlers := range *byType {
		if object.AssignableTo(t) {
			handlers.list.Store(d.find(object))
		}
	}
}

// find returns the handlers of a type of object, d.mu must be held.
func (d *Dispatcher) find(object reflect.Type) *handlerList {
	list := new(handlerList)

	for _, h := range d.handlers {
		if object.AssignableTo(h.t) {
			list.handlers = append(list.handlers, h)
			list.user = list.user || h.user
		}
	}

	return list
}

// HandlersOf returns the handlers of objects of a type. They stay up to date when handlers are registered and unregistered,
// so they can be kept to save the lookup.
func (d *Dispatcher) HandlersOf(object reflect.Type) *Handlers {
	if byType := d.byType.Load(); byType != nil {
		if handlers, ok := (*byType)[object]; ok {
			return handlers
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	byType := make(map[reflect.Type]*Handlers)
	if current := d.byType.Load(); current != nil {
		if handlers, ok := (*current)[object]; ok {
			return handlers // added by another goroutine in the meantime
		}

		maps.Copy(byType, *current)
	}

	handlers := new(Handlers)
	handlers.list.Store(d.find(object))

	byType[object] = handlers
	d.byType.Store(&byType)

	return handlers
}

// Any reports whether there is a handler.
func (h *Handlers) Any() bool {
	return len(h.list.Load().handlers) > 0
}

// AnyUser reports whether there is a handler registered with RegisterHandler().
func (h *Handlers) AnyUser() bool {
	return h.list.Load().user
}

// Dispatch calls the handlers in the order they were registered, object has to be of their type.
func (h *Handlers) Dispatch(object any) {
	for _, handler := range h.list.Load().handlers {
		handler.call(object)
	}
}

// Dispatch calls the handlers of the object's type in the order in which they were registered.
// If a handler panics, the handlers after it aren't called.
func (d *Dispatcher) Dispatch(object any) {
	d.HandlersOf(reflect.TypeOf(object)).Dispatch(object)
}
