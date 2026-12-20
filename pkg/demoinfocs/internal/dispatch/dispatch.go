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
	byType atomic.Pointer[map[reflect.Type]*typeHandlers]
}

// typeHandlers are the handlers of a type of object. They aren't changed but replaced, see Dispatcher.byType.
type typeHandlers = atomic.Pointer[handlerList]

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
	d.byType.Store(nil)
}

// update applies a change of the handlers with parameter type t to byType, d.mu must be held.
func (d *Dispatcher) update(t reflect.Type) {
	byType := d.byType.Load()
	if byType == nil {
		return
	}

	for object, handlers := range *byType {
		if object.AssignableTo(t) {
			handlers.Store(d.find(object))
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

func (d *Dispatcher) handlersOf(object reflect.Type) *handlerList {
	if byType := d.byType.Load(); byType != nil {
		if handlers, ok := (*byType)[object]; ok {
			return handlers.Load()
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	byType := make(map[reflect.Type]*typeHandlers)
	if current := d.byType.Load(); current != nil {
		maps.Copy(byType, *current)
	}

	handlers := new(typeHandlers)
	handlers.Store(d.find(object))

	byType[object] = handlers
	d.byType.Store(&byType)

	return handlers.Load()
}

// HasHandlers reports whether objects of type T have a handler.
func (d *Dispatcher) HasHandlers[T any]() bool {
	return d.HasHandlersOf(reflect.TypeFor[T]())
}

// HasHandlersOf reports whether objects of type t have a handler.
func (d *Dispatcher) HasHandlersOf(t reflect.Type) bool {
	return len(d.handlersOf(t).handlers) > 0
}

// HasUserHandlersOf reports whether objects of type t have a handler registered with RegisterHandler().
func (d *Dispatcher) HasUserHandlersOf(t reflect.Type) bool {
	return d.handlersOf(t).user
}

// Dispatch calls the handlers of the object's type in the order in which they were registered.
// If a handler panics, the handlers after it aren't called.
func (d *Dispatcher) Dispatch(object any) {
	for _, h := range d.handlersOf(reflect.TypeOf(object)).handlers {
		h.call(object)
	}
}
