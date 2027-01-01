package dispatch

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/panics"
)

type object struct{ n int }

func (object) String() string { return "object" }

type other struct{}

// Handlers of the object's type and of interfaces it implements are called in registration order.
func TestDispatch_Order(t *testing.T) {
	var (
		d   Dispatcher
		got []string
	)

	for i := range 3 {
		d.RegisterHandler(func(o object) { got = append(got, fmt.Sprint("object ", i, o.n)) })
		d.RegisterHandler(func(other) { got = append(got, "other") })
		d.RegisterHandler(func(fmt.Stringer) { got = append(got, fmt.Sprint("stringer ", i)) })
		d.RegisterHandler(func(any) { got = append(got, fmt.Sprint("any ", i)) })
	}

	want := []string{"object 0 7", "stringer 0", "any 0", "object 1 7", "stringer 1", "any 1", "object 2 7", "stringer 2", "any 2"}

	d.Dispatch(object{7})
	assert.Equal(t, want, got)

	got = nil

	d.Dispatch(&object{7}) // a pointer is another type
	assert.Equal(t, []string{"stringer 0", "any 0", "stringer 1", "any 1", "stringer 2", "any 2"}, got)
}

// Handlers receive objects that are assignable to their parameter type, also if that's not an interface.
func TestDispatch_Assignable(t *testing.T) {
	var (
		d   Dispatcher
		got []any
	)

	d.RegisterHandler(func(o struct{}) { got = append(got, o) })
	d.RegisterHandler(func(o struct{ n int }) { got = append(got, o) })

	d.Dispatch(other{})
	d.Dispatch(object{7})
	d.Dispatch(&other{})

	assert.Equal(t, []any{struct{}{}, struct{ n int }{7}}, got)
}

// Changes of the handlers from inside a handler apply to later Dispatch() calls.
func TestDispatch_ChangeInHandler(t *testing.T) {
	var (
		d          Dispatcher
		got        []string
		unregister func()
	)

	d.RegisterHandler(func(object) {
		got = append(got, "first")

		unregister()
		unregister()
		d.RegisterHandler(func(object) { got = append(got, "new") })
	})

	unregister = d.RegisterHandler(func(object) { got = append(got, "second") })

	d.Dispatch(object{})
	assert.Equal(t, []string{"first", "second"}, got)

	got = nil

	d.Dispatch(object{})
	assert.Equal(t, []string{"first", "new"}, got)

	d.UnregisterAllHandlers()

	got = nil

	d.Dispatch(object{})
	assert.Empty(t, got)
}

// The panic is tagged as user code, the handlers after the one that panics aren't called.
func TestDispatch_Panic(t *testing.T) {
	var d Dispatcher

	d.RegisterHandler(func(object) { panic("boom") })
	d.RegisterHandler(func(object) { assert.Fail(t, "called after a panic") })

	defer func() {
		c, ok := recover().(*panics.Captured)
		require.True(t, ok)
		assert.Equal(t, "boom", c.Value)
		assert.Contains(t, string(c.Stack), "TestDispatch_Panic")
	}()

	d.Dispatch(object{})
}

func TestDispatch_InternalPanicIsNotTagged(t *testing.T) {
	var d Dispatcher

	d.RegisterInternalHandler(func(object) { panic("boom") })

	assert.PanicsWithValue(t, "boom", func() { d.Dispatch(object{}) })
}

// Run with -race.
func TestDispatch_Concurrent(t *testing.T) {
	var (
		d  Dispatcher
		wg sync.WaitGroup
	)

	wg.Go(func() {
		for range 1000 {
			d.RegisterHandler(func(any) {})()
		}
	})

	for range 1000 {
		d.Dispatch(object{})
	}

	wg.Wait()
	assert.False(t, d.HandlersOf(reflect.TypeFor[object]()).Any())
}

// All goroutines get the same handlers of a type, or changes would only reach the last ones.
func TestHandlersOf_Concurrent(t *testing.T) {
	for range 200 {
		var (
			d     Dispatcher
			wg    sync.WaitGroup
			start = make(chan struct{})
			got   [4]*Handlers
		)

		for i := range got {
			wg.Go(func() {
				<-start

				got[i] = d.HandlersOf(reflect.TypeFor[object]())
			})
		}

		close(start)
		wg.Wait()
		d.RegisterHandler(func(object) {})

		for _, handlers := range got {
			require.True(t, handlers.Any())
		}
	}
}

func BenchmarkDispatch(b *testing.B) {
	for name, handlers := range map[string]int{"none": 0, "one": 1} {
		b.Run(name, func(b *testing.B) {
			var d Dispatcher

			for range handlers {
				d.RegisterHandler(func(*object) {})
			}

			o := new(object)

			b.ReportAllocs()

			for b.Loop() {
				d.Dispatch(o)
			}
		})
	}
}
