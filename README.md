# demoinfocs-golang

A Go library that parses Counter-Strike 2 demos and live broadcasts into game events and game state.

[![go.dev reference](https://img.shields.io/badge/go.dev-reference-007d9c?logo=go&logoColor=white&style=flat-square)](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs)
[![Build Status](https://img.shields.io/github/actions/workflow/status/markus-wa/demoinfocs-golang/ci.yml?branch=main&style=flat-square)](https://github.com/markus-wa/demoinfocs-golang/actions)
[![codecov](https://img.shields.io/codecov/c/github/markus-wa/demoinfocs-golang?style=flat-square)](https://codecov.io/gh/markus-wa/demoinfocs-golang)
[![OSV-Scanner](https://img.shields.io/github/actions/workflow/status/markus-wa/demoinfocs-golang/osv-scanner.yml?branch=main&label=osv-scanner&style=flat-square)](https://github.com/markus-wa/demoinfocs-golang/actions/workflows/osv-scanner.yml)
[![License](https://img.shields.io/badge/license-MIT-blue.svg?style=flat-square)](LICENSE.md)
[![Discord](https://img.shields.io/discord/901824796302643281?color=%235865F2&label=discord&style=flat-square)](https://discord.gg/eTVBgKeHnh)

<p align="center">
  <img width="480" alt="2D replay of one round on de_dust2, drawn from parsed player positions" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/replay.gif">
</p>

Register handlers for the events you need, such as kills, shots or grenades, and read player positions, health and weapons from the game state at any point of the demo.
It works with GOTV and POV demos, and with CSTV+ broadcasts while the match is being played.

[Quickstart](#quickstart) · [What you can build](#what-you-can-build) · [Features](#features) · [Performance](#performance) · [How it works](#how-it-works) · [API docs](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs) · [Migrating from v5](MIGRATING_v6.md)

## Quickstart

```sh
go get github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs
```

Needs [Go](https://go.dev/dl/) 1.27 or newer.
v6 is a pre-release, the latest stable release is [v5](https://github.com/markus-wa/demoinfocs-golang/tree/v5).
For CS:GO demos, use v4, see [versions](#versions).

This program prints every kill of a demo:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

func main() {
	err := demoinfocs.ParseFile(context.Background(), "match.dem", func(p *demoinfocs.Parser) error {
		p.On(func(kill events.Kill) {
			fmt.Printf("%s <%v> %s\n", kill.Killer, kill.Weapon, kill.Victim)
		})

		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
Spinx <AWP> poiii
xertioN <Knife> sirah
torzsi <M4A1> Gizmy
poiii <Glock-18> xertioN
Spinx <Dual Berettas> rain
...
```

To run it, create a module with `go mod init my-project`, run the `go get` command above, save the code as `main.go` and run `go run .`

Truncated demos, corrupt demos and stopping early are covered in [error handling](docs/error-handling.md).

## What you can build

<table>
  <tr>
    <td width="50%"><img alt="Map of de_dust2 with a dot for every gun shot of a match, coloured by team" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/show-shots.png"></td>
    <td width="50%"><img alt="Map of de_dust2 with the paths of all grenades of a match, coloured by grenade type" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/show-nades.png"></td>
  </tr>
  <tr>
    <td width="50%"><img alt="Map of de_dust2 with a line from killer to victim for every kill of a match" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/show-kills.png"></td>
    <td width="50%"><img alt="Heatmap of where players spent their time on de_dust2" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/show-heatmap.png"></td>
  </tr>
</table>

To draw your own, start from the code of [heatmap](examples/heatmap) or [nade-trajectories](examples/nade-trajectories).

## Features

| Feature | What you get | Example |
|---|---|---|
| [Events](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events) | Kills, shots, rounds, bomb, footsteps | [print-events](examples/print-events) |
| [Game state](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs#GameState) | Players, teams, weapons, ConVars | [print-events](examples/print-events) |
| [Grenades](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs#GameState.GrenadeProjectiles) | Projectiles and full trajectories | [nade-trajectories](examples/nade-trajectories) |
| [Player inputs](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events#PlayerButtonsStateUpdate) | Movement keys, jump, fire | [player-actions](examples/player-actions) |
| [Chat](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events#ChatMessage) | Chat and console messages | [print-events](examples/print-events) |
| Voice | Capture player voice data | [voice-capture](examples/voice-capture) |
| [Matchmaking ranks](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events#RankUpdate) | Rank changes, in official matchmaking demos only | [print-events](examples/print-events) |
| [Live broadcasts](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/broadcast) | Parse CSTV+ while the match runs | [broadcasts](examples/broadcasts) |
| [Entities](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables#ServerClasses) | Every server class and property | [entities](examples/entities) |
| [Net-messages](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs#Parser.OnNetMessage) | Raw messages of the demo | [net-messages](examples/net-messages) |
| WebAssembly | Run it in a browser or Node.js | [web-assembly](examples/web-assembly) |
| Testing | Test your handlers without a demo | [mocking](examples/mocking) |

The [examples](examples) are a separate Go module, so run them from that folder:

```sh
cd examples
go run ./print-events -demo /path/to/demo.dem
```

## Performance

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/chart-metrics-dark.svg">
    <img alt="v6 compared with v5.3.0 on one match. 5.1x less wall time, 4.7x less CPU time, 22x less memory allocated and 1.7x lower peak memory" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/chart-metrics-light.svg">
  </picture>
</p>

<details>
<summary>Compared with other CS2 parsers</summary>

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/perf-libs-dark.svg">
    <img alt="Seconds to read all player positions of one match. demoparser2 0.71, DemoFile parallel 0.74, demoinfocs v6 0.87, source2-demo 1.92, DemoFile 2.33, demoinfocs v5.3.0 4.16" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/perf-libs-light.svg">
  </picture>
</p>

</details>

You can run the [benchmarks](docs/development.md#benchmarks) on your own machine.

## How it works

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/arch-pipeline-dark.svg">
    <img alt="A demo passes through three goroutines, reading, decoding and handling, and then to your handlers" src="https://raw.githubusercontent.com/markus-wa/demoinfocs-golang/080c6ea710c43a0b3e15aa3fab963901285853ea/readme/arch-pipeline-light.svg">
  </picture>
</p>

- `ParseToEnd()` and `ParseFile()` read the demo, decode entity updates and call your handlers on three goroutines.
- Handlers run one at a time during a parse, so they can share state without locks.
- Net-messages stay encoded until the parser or one of your handlers needs them.
- Each parser is independent. To parse many demos at once, run one parser per goroutine.

## Who uses it

<table>
  <tr>
    <td width="25%" valign="top"><a href="https://www.noesis.gg/">noesis.gg</a><br>Tools to analyze and improve your CS2 performance</td>
    <td width="25%" valign="top"><a href="https://www.hltv.org/">HLTV</a><br>Counter-Strike news, statistics and demos</td>
    <td width="25%" valign="top"><a href="https://www.pglesports.com/">PGL</a><br>Esports tournaments</td>
    <td width="25%" valign="top"><a href="https://esportal.com/">Esportal</a><br>Tournament platform</td>
  </tr>
  <tr>
    <td width="25%" valign="top"><a href="https://refrag.gg/">Refrag</a><br>CS2 training</td>
    <td width="25%" valign="top"><a href="https://scope.gg/">SCOPE.GG</a><br>Analytics and advice for players</td>
    <td width="25%" valign="top"><a href="https://pureskill.gg/">PureSkill.gg</a><br>Automated CS2 coach</td>
    <td width="25%" valign="top"><a href="https://fastcup.net/">FASTCUP</a><br>Matchmaking and tournaments</td>
  </tr>
  <tr>
    <td width="25%" valign="top"><a href="https://esportslab.gg/">Esports Lab</a><br>ML and AI tools for pro players</td>
    <td width="25%" valign="top"><a href="https://www.clutchkings.gg/">clutchkings.gg</a><br>Create and share gameplay clips</td>
    <td width="25%" valign="top"><a href="https://www.cs2lens.com/">CS2 Lens</a><br>Demo replayer and analysis</td>
    <td width="25%" valign="top"><a href="https://github.com/pnxenopoulos/awpy">awpy</a><br>Python library, built on this parser up to v1</td>
  </tr>
  <tr>
    <td width="25%" valign="top"><a href="https://github.com/DandrewsDev/CS2VoiceData">CS2VoiceData</a><br>Extracts voice chat from demos</td>
    <td width="25%" valign="top"><a href="https://csconfederation.com/">CSC</a><br>Free league in North America</td>
    <td width="25%" valign="top"><a href="https://csskill.com/">csskill.com</a><br>Performance analytics and 2D replays</td>
    <td width="25%" valign="top"><a href="https://setpos.gg/">setpos.gg</a><br>Smokes and molotovs pros throw from spawn</td>
  </tr>
</table>

<details>
<summary>CS:GO projects (may no longer work with CS2)</summary>

- [cs-demo-minifier](https://github.com/markus-wa/cs-demo-minifier) - Converts demos to JSON, MessagePack and more
- [csgo_spray_pattern_plotter](https://github.com/o40/csgo_spray_pattern_plotter) - Extracts and plots spray patterns from replays
- [CS:GO Player Skill Prediction](https://drive.google.com/file/d/1JXIB57BA2XBTYVLSy6Xg_5nfL6dWyDmG/view) - Machine learning master thesis by [@quancore](https://github.com/quancore) about predicting player performance
- [csgoverview](https://github.com/Linus4/csgoverview) - 2D demo replay tool
- [csgo-coach-bug-detector](https://github.com/softarn/csgo-coach-bug-detector) - Detects the abuse of an exploit used by some team coaches in professional matches
- [megaclan3000](https://github.com/megaclan3000/megaclan3000) - Stats page for clans with recent matches and player statistics

</details>

Related tools:

- [csgo-centrifuge](https://github.com/saiko-tech/csgo-centrifuge) - Historic radar images, to make 2D replays and heatmaps accurate on all map versions
- [head-position-model](https://github.com/David-Durst/head-position-model) - Approximates the player's head position, rather than the camera position

Using it in your project? Open a PR or tell us on [Discord](https://discord.gg/eTVBgKeHnh) to be listed.

## Docs and support

- [API documentation](https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs) on pkg.go.dev
- [Error handling](docs/error-handling.md): which errors to expect, and how to stop parsing early
- [Raw game events](docs/game-events.md): which ones appear in GOTV and POV demos
- [Migrating from v5 to v6](MIGRATING_v6.md): one line per breaking change
- [Development](docs/development.md): debugging, tests, benchmarks, protobuf generation and git hooks
- Questions and ideas: [Discord](https://discord.gg/eTVBgKeHnh) or [GitHub Discussions](https://github.com/markus-wa/demoinfocs-golang/discussions)
- Business inquiries: see the contact information on the [GitHub profile](https://github.com/markus-wa)

## Versions

| Your demos | Version | Package |
|---|---|---|
| CS2 | v6, pre-release | `github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs` |
| CS2 | [v5](https://github.com/markus-wa/demoinfocs-golang/tree/v5), latest stable | `github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs` |
| CS:GO and older CS2 demos | [v4](https://github.com/markus-wa/demoinfocs-golang/tree/v4) | `github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs` |
| CS:GO | [v3](https://github.com/markus-wa/demoinfocs-golang/tree/v3) | `github.com/markus-wa/demoinfocs-golang/v3/pkg/demoinfocs` |

v5 and later parse CS2 demos only.

[Releases](https://github.com/markus-wa/demoinfocs-golang/tags) follow [SemVer](https://semver.org/), with two exceptions:

- Beta features may change in minor releases. They are marked in comments and release notes.
- The `msg` package may change in any release, because it's generated from CS2's protobufs. That includes the messages you get from `OnNetMessage`, `UserCmd.Command` and `GenericGameEvent.Data`.

## Acknowledgements

This library was originally based on [Valve's demoinfogo](https://github.com/ValveSoftware/csgo-demoinfo) and [StatsHelix's demoinfo](https://github.com/StatsHelix/demoinfo).

For CS2, [dotabuff/manta](https://github.com/dotabuff/manta) was an amazing resource on how to parse Source 2 demos. CS2 support would not have been possible without it.
Special thanks to [@akiver](https://github.com/akiver) and [@LaihoE](https://github.com/LaihoE) for their brilliant help with CS2, and to all [contributors](https://github.com/markus-wa/demoinfocs-golang/graphs/contributors), be it for PRs, issues or anything else.

Further shoutouts go to:

- [@JuhaKiili](https://github.com/JuhaKiili) for financial contributions in the form of bug bounties
- [@PGL-ESPORTS](https://github.com/PGL-ESPORTS), [@esportalgroup](https://github.com/esportalgroup), [@refrag](https://github.com/refrag) and [@pureskillgg](https://github.com/pureskillgg) for offering past and present consulting work that keeps my lights on

## License

[MIT](LICENSE.md)

[![FOSSA Status](https://app.fossa.io/api/projects/git%2Bgithub.com%2Fmarkus-wa%2Fdemoinfocs-golang.svg?type=large)](https://app.fossa.io/projects/git%2Bgithub.com%2Fmarkus-wa%2Fdemoinfocs-golang?ref=badge_large)
