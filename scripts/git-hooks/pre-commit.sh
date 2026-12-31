#!/bin/bash

scripts_dir=$(dirname "$0")/../../scripts

if [[ "$(git diff --ignore-submodules)" != "" ]]; then
	echo 'stashing unstaged changes for checks'
	git stash -q --keep-index
	trap 'echo "unstashing unstaged changes" && git stash pop -q' EXIT
fi

echo -n 'running build ...'
BUILD_OUTPUT=$($scripts_dir/build.sh 2>&1)
retVal=$?

if [ $retVal -eq 0 ]; then
	echo ' OK'
else
	echo -e "\n\n$BUILD_OUTPUT\n"
	echo 'ERROR: build failed. please fix before committing.'
	exit 1
fi

echo -n 'running unit tests ...'
TEST_OUTPUT=$($scripts_dir/unit-tests.sh 2>&1)
retVal=$?

if [ $retVal -eq 0 ]; then
	echo ' OK'
else
	echo -e "\n\n$TEST_OUTPUT\n"
	echo 'ERROR: unit tests failed. please fix before committing.'
	exit 1
fi
