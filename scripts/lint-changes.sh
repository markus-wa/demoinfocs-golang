#!/bin/bash

set -e

# default reference/baseline is main
if [[ "$base_rev" == "" ]]; then
	base_rev='origin/main'
fi

echo "Linting changes between/since $base_rev"

# examples are a separate module (paths are reported relative to the root .golangci.yml)
{
	golangci-lint run --new-from-rev $base_rev
	(cd examples && golangci-lint run --new-from-rev $base_rev)
} | reviewdog -f=golangci-lint -diff="git diff $base_rev" -reporter="${REVIEWDOG_REPORTER:-local}"
