#!/bin/sh
# Copies asyncapi-gen's golden cases into testdata/projects/<case>/:
# the case's asyncapi-gen.yaml plus its expected documents under docs/asyncapi/.
set -eu

if [ $# -ne 1 ]; then
	echo "usage: $0 <asyncapi-gen-dir>" >&2
	exit 2
fi

src="$1/testdata/golden"
dst="$(cd "$(dirname "$0")/.." && pwd)/testdata/projects"

if [ ! -d "$src" ]; then
	echo "no golden cases in $src" >&2
	exit 1
fi

for case_dir in "$src"/*/; do
	name="$(basename "$case_dir")"
	out="$dst/$name"
	rm -rf "$out"
	mkdir -p "$out/docs/asyncapi"
	cp "$case_dir/input/asyncapi-gen.yaml" "$out/asyncapi-gen.yaml"
	cp "$case_dir"/expected/* "$out/docs/asyncapi/"
	echo "synced $name"
done
