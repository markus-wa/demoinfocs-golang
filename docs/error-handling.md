# Error handling

`ParseToEnd()` and `ParseNextFrame()` return the parser's own errors:

- `ErrUnexpectedEndOfDemo` (also matches `io.ErrUnexpectedEOF`): the demo is truncated. Everything up to that point has been parsed and dispatched.
- `ErrDecodeFailed` / `*DecodeError`: some data couldn't be decoded, either because it's corrupt or because this version doesn't support the demo's schema / format (e.g. a `*sendtables.PropertyNotFoundError` after a game update). Events dispatched before the error are valid.
- `ErrInvalidFileType`: the input isn't a CS2 demo, for example because it's a CS:GO demo.
- `ErrParserStopped`: the parser was used again after a handler panicked.
- Errors of the demo stream (e.g. the `io.Reader` you passed in), wrapped.
- `context.Cause(ctx)` if the context passed to `ParseToEnd()` is done.

Corrupt or crafted demos fail with one of these errors. Sizes read from the demo are checked before memory is allocated for them:
e.g. frames are limited to 16 MiB (64 MiB for `DEM_AnimationData`), far above what real demos use.
One exception is `DEM_FullPacket` frames with broken content, which some Valve matchmaking demos contain ([#409](https://github.com/markus-wa/demoinfocs-golang/issues/409)):
they are skipped with a `ParserWarn` of type `WarnTypeBrokenFullPacket`.
Only a full packet whose raw payload size (in the frame header) exceeds the frame limit still fails: that size is corrupt, so the rest of the demo can't be read.

Game events without a descriptor or with missing keys are skipped too, with a `ParserWarn` of type `WarnTypeBrokenGameEvent`.

If a handler panics, parsing stops and `ParseToEnd()` / `ParseNextFrame()` panic with a `*PanicError` on the calling goroutine.
It contains the original panic value (`errors.Is()` / `errors.As()` work if it's an error) and the stack trace of the handler.

## Stop parsing early

To stop parsing from a handler, cancel the context instead of panicking:

```go
ctx, cancel := context.WithCancelCause(context.Background())
defer cancel(nil)

p.On(func(e events.RoundEnd) {
	cancel(errEnoughRounds)
})

err := p.ParseToEnd(ctx) // errors.Is(err, errEnoughRounds)
```
