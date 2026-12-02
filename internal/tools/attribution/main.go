// Command attribution prints the weapon each grenade throw, shot, hit and kill of a demo is attributed to, one line
// per event, to compare two versions of the parser on a set of demos (#738, #812):
//
//	go run ./internal/tools/attribution demo.dem > after.txt
//
// To compare a branch with main on a set of demos (one path per line in demos.txt):
//
//	git worktree add /tmp/base origin/main && cp -r internal/tools /tmp/base/internal/
//	go build -o /tmp/attr-new ./internal/tools/attribution
//	(cd /tmp/base && go build -o /tmp/attr-base ./internal/tools/attribution)
//	n=0; while read -r d; do n=$((n+1))
//		for b in base new; do /tmp/attr-$b "$d" > /tmp/$n.$b.txt; done
//		cmp -s /tmp/$n.base.txt /tmp/$n.new.txt || echo "$d: $(diff /tmp/$n.base.txt /tmp/$n.new.txt | grep -c '^<') changed"
//	done < demos.txt
//
// Lines with the same tick, kind and player but another weapon are attribution changes;
// another player in the third column means the event is credited to someone else.
//
// A weapon is printed as its type and its entity's ID/serial, or "fresh" for an instance without an entity
// (the parser didn't find the weapon among the player's).
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	common "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: attribution <demo>")
		os.Exit(2)
	}

	out := bufio.NewWriter(os.Stdout)

	err := demoinfocs.ParseFile(context.Background(), os.Args[1], func(p *demoinfocs.Parser) error {
		line := func(kind string, pl *common.Player, wep *common.Equipment) {
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", p.GameState().IngameTick(), kind, pl, weapon(wep))
		}

		p.On(func(e events.GrenadeProjectileThrow) {
			line("THROW", e.Projectile.Thrower(), e.Projectile.WeaponInstance())
		})
		p.On(func(e events.WeaponFire) { line("FIRE", e.Shooter, e.Weapon) })
		p.On(func(e events.PlayerHurt) { line("HURT", e.Attacker, e.Weapon) })
		p.On(func(e events.Kill) { line("KILL", e.Killer, e.Weapon) })

		return nil
	})

	if flushErr := out.Flush(); err == nil {
		err = flushErr
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func weapon(wep *common.Equipment) string {
	if wep == nil {
		return "-"
	}

	if e := wep.Entity(); e != nil {
		return fmt.Sprintf("%s %d/%d", wep.Type(), e.ID(), e.SerialNum())
	}

	return fmt.Sprintf("%s fresh", wep.Type())
}
