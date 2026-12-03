# Testing without a demo

This example shows how to unit-test code that uses `*demoinfocs.Parser` without parsing a real demo.

You don't need a fake parser: handlers are plain functions.
Keep the logic that reacts to events in handlers you can call directly, and keep the code that wires them to the parser trivial.

## System under test

First, let's have a look at our code, the 'system under test' ([collect_kills.go](collect_kills.go)):

```go
// killCollector holds the logic that reacts to events.
// Its handler is a plain method, so tests can call it directly without a parser.
type killCollector struct {
	kills []events.Kill
}

func (c *killCollector) handleKill(kill events.Kill) {
	c.kills = append(c.kills, kill)
}

// collectKills only wires the collector to the parser.
func collectKills(ctx context.Context, p *demoinfocs.Parser) ([]events.Kill, error) {
	var c killCollector

	p.On(c.handleKill)
	err := p.ParseToEnd(ctx)

	return c.kills, err
}
```

## Testing the handler

Our first test ensures that all kills are collected, in the right order ([mocking_test.go](mocking_test.go)).
It calls the handler directly with the events a demo would produce.

```go
func TestKillCollector(t *testing.T) {
	kill1 := kill(cs.EqAK47)
	kill2 := kill(cs.EqScout)
	kill3 := kill(cs.EqAUG)

	var c killCollector

	c.handleKill(kill1)
	c.handleKill(kill2)
	c.handleKill(kill3)

	assert.Equal(t, []events.Kill{kill1, kill2, kill3}, c.kills)
}

func kill(wep cs.EquipmentType) events.Kill {
	return events.Kill{
		Killer: new(cs.Player),
		Weapon: cstest.Equipment(wep),
		Victim: new(cs.Player),
	}
}
```

[`cstest`](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs/cstest) provides test doubles with some state, e.g. `cstest.Equipment(wep)` of a given type, `cstest.Teams()` or `cstest.Player(cstest.Name("s1mple"), cstest.Team(ct), cstest.Health(100))`.
Where a handler only passes a value along, the zero value is enough, e.g. `new(cs.Player)`.
For richer state, such as players with weapons or positions, parse a demo.

## Testing the error path

Last but not least we test that any error the parser encounters is returned to the caller and not suppressed by our function.
A real parser reading from a failing `io.Reader` is all it takes.

```go
func TestCollectKillsError(t *testing.T) {
	expectedErr := errors.New("test error")
	p := demoinfocs.NewParser(iotest.ErrReader(expectedErr))

	kills, actualErr := collectKills(t.Context(), p)

	assert.Nil(t, kills)
	assert.ErrorIs(t, actualErr, expectedErr)
}
```

The parser wraps the reader's error, so the test uses `assert.ErrorIs`.
It also makes sure that `kills` is nil, and not an empty slice.
