package mocking

import (
	"context"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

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

	demoinfocs.On(p, c.handleKill)
	err := p.ParseToEnd(ctx)

	return c.kills, err
}
