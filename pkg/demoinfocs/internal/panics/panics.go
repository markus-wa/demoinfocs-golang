// Package panics contains the building blocks to tell panics in user code (handlers, readers)
// apart from panics in the library's own code.
//
// User code is tagged where the library calls into it (handlers, send-table callbacks, the demo stream):
// it defers GuardUser(), which re-panics with a *Captured.
//
// Everything that isn't tagged comes from the library itself.
//
// Intended for internal use only.
package panics

import (
	"fmt"
	"runtime/debug"
)

// Captured is a panic value recovered from user code, together with the stack trace of the panic.
type Captured struct {
	Value any    // the original panic value
	Stack []byte // stack trace of the goroutine at the time of the panic, see debug.Stack()
}

// String formats the original panic value, so a *Captured prints like the value it captured.
func (c *Captured) String() string {
	return fmt.Sprint(c.Value)
}

// Capture tags the recovered value r as a user-code panic.
//
// An existing *Captured is returned as is, so its original stack is kept.
// Otherwise the stack of the current goroutine is recorded, which still contains the panicking frames
// when Capture is called from a deferred function while panicking.
func Capture(r any) *Captured {
	if c, ok := r.(*Captured); ok {
		return c
	}

	return &Captured{
		Value: r,
		Stack: debug.Stack(),
	}
}

// IsTagged reports whether r is a panic from user code, i.e. a *Captured.
func IsTagged(r any) bool {
	_, ok := r.(*Captured)

	return ok
}

// GuardUser tags a panic of the calling function as a user-code panic: it recovers and re-panics with Capture(r).
//
// It must be deferred directly (defer panics.GuardUser()), recover() doesn't work from a nested function call.
func GuardUser() {
	if r := recover(); r != nil {
		panic(Capture(r))
	}
}

// ReadError is an error returned by the demo stream (io.Reader / io.Seeker) passed to the parser,
// other than io.EOF and io.ErrUnexpectedEOF.
type ReadError struct {
	Err error
}

// Error implements error.
func (e *ReadError) Error() string {
	return "failed to read demo stream: " + e.Err.Error()
}

// Unwrap returns the underlying error.
func (e *ReadError) Unwrap() error {
	return e.Err
}
