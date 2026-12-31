# Development

- [Debugging](#debugging)
- [Testing](#testing)
- [Benchmarks](#benchmarks)
- [Generating protobuf code](#generating-protobuf-code)
- [Git hooks](#git-hooks)

## Debugging

You can use the build tag `debugdemoinfocs` to print out debugging information, such as game events, during the parsing process:

```sh
cd examples # examples are a separate Go module
go run -tags debugdemoinfocs ./print-events -demo example.dem
```

The tag isn't called `debug` to avoid naming conflicts with other libraries.

To change the default debugging behavior, use Go's `ldflags` parameter. This example also prints all server-classes with their properties:

```sh
go run -tags debugdemoinfocs -ldflags="-X 'github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs.debugServerClasses=YES'" ./print-events -demo example.dem
```

See [`debug_on.go`](../pkg/demoinfocs/debug_on.go) for the other settings that can be changed.

## Testing

### Unit tests

For any new features, [Test Driven Development](https://medium.com/@pierreprinetti/test-driven-development-in-go-baeab5adb468) should be practiced where possible.
However, due to some design flaws in some parts of the code it's currently not always practical to do so.

Some unit tests read a demo of the test demo-set, so download it first (see [prerequisites](#regression-tests)):

```sh
scripts/download-test-data.sh s2.7z
```

Running unit tests:

```sh
scripts/unit-tests.sh
# or, without the additional assertions of the unassert_panic build tag
go test -short ./...
```

### Regression tests

For the full regression suite you will need to download the test demo-set.

Prerequisites:

- [Git LFS](https://git-lfs.com/) must be installed
- [`7z`](https://www.7-zip.org/) must be in your `PATH` environment variable (`p7zip` or `p7zip-full` package on most Linux distros)

Downloading demos and running regression tests:

```sh
scripts/regression-tests.sh
```

### Updating the `default.golden` file

The file [`test/default.golden`](../test/default.golden) contains a serialized output of all expected game events in `test/cs-demos/s2/s2.dem`.

If there is a change to game events (new fields etc.) it is necessary to update this file so the regression tests pass.
To update it you can run the following command:

```sh
go test -run TestDemoInfoCs ./pkg/demoinfocs -update
```

Please don't update the `.golden` file if you are not sure it's required. Maybe the failing CI is just pointing out a regression.

## Benchmarks

These benchmarks parse `test/cs-demos/s2/s2.dem` from the test demo-set:

| Benchmark | What it does |
|---|---|
| `BenchmarkDemoInfoCs` | Read a demo from the drive and parse it |
| `BenchmarkInMemory` | Parse a demo that's already in memory |
| `BenchmarkConcurrent` | Read and parse several demos at once, `-concurrentdemos` sets how many |

```sh
go test -run _NONE_ -bench 'DemoInfoCs|InMemory|Concurrent' -benchtime 30s -benchmem ./pkg/demoinfocs -concurrentdemos 8
```

## Generating protobuf code

Should you need to re-generate the protobuf generated code in the `msg` package, you will need `protoc`, `protoc-gen-go` and `python3`:

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
```

Make sure they're inside your `PATH` variable.

The protos live in `pkg/demoinfocs/msg/proto/v6`. After copying updated protos there, run `pkg/demoinfocs/msg/generate.sh` (from Bash).
It first runs `prepare-protos.py`, which gives them the package `com.github.markus_wa.demoinfocs_golang.v6` and removes Valve's custom options, so they don't clash with demoinfocs v4's protos in programs that import both versions.

## Git hooks

To install some (optional, but quite handy) `pre-commit` and `pre-push` hooks, you can run the following script:

```sh
scripts/git-hooks/link-git-hooks.sh
```

`pre-commit`:

- build the code
- run unit tests

`pre-push`:

- run regression tests
