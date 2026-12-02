package main

import (
	"context"
	"fmt"
	_ "image/jpeg"
	"os"

	ex "github.com/markus-wa/demoinfocs-golang/v6/examples"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Run like this: go run entities.go -demo /path/to/demo.dem
func main() {
	f, err := os.Open(ex.DemoPathFromArgs())
	checkError(err)

	defer f.Close()

	p := demoinfocs.NewParser(f)
	defer p.Close()

	p.On(func(events.DataTablesParsed) {
		p.ServerClasses().FindByName("CWeaponAWP").OnEntityCreated(func(ent *st.Entity) {
			ent.Property("m_hOwnerEntity").OnUpdate(func(val st.PropertyValue) {
				x := p.GameState().Participants().FindByControllerHandle(val.Uint64())
				if x != nil { //nolint:nestif
					var prev string

					prevHandle := ent.Property("m_hPrevOwner").Value().Uint64()

					prevPlayer := p.GameState().Participants().FindByControllerHandle(prevHandle)
					if prevPlayer != nil {
						if prevHandle != val.Uint64() {
							prev = prevPlayer.Name() + "'s"
						} else {
							prev = "his dropped"
						}
					} else {
						prev = "a brand new"
					}

					fmt.Printf("%s picked up %s AWP (#%d)\n", x.Name(), prev, ent.ID())
				}
			})
		})
	})

	err = p.ParseToEnd(context.Background())
	checkError(err)
}

func checkError(err error) {
	if err != nil {
		panic(err)
	}
}
