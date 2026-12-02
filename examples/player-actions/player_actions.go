// Demonstrates tracking player actions and button states.
package main

import (
	"context"
	"fmt"
	"os"

	ex "github.com/markus-wa/demoinfocs-golang/v6/examples"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Run like this: go run player_actions.go -demo /path/to/demo.dem
func main() {
	f, err := os.Open(ex.DemoPathFromArgs())
	checkError(err)

	defer f.Close()

	p := demoinfocs.NewParser(f)
	defer p.Close()

	p.On(func(e events.PlayerButtonsStateUpdate) {
		fmt.Printf("[Tick %d] %s actions: %v (raw state: 0x%x)\n", p.GameState().IngameTick(), e.Player.Name(), common.ButtonBitMask(e.ButtonsState), e.ButtonsState)
	})

	err = p.ParseToEnd(context.Background())
	checkError(err)
}

func checkError(err error) {
	if err != nil {
		panic(err)
	}
}
