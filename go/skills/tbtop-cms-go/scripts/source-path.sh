#!/usr/bin/env sh
# Prints the directory of the installed tbtop cms Go module (source, examples, README.md).
set -eu

go list -m -f '{{.Dir}}' github.com/DiVotek/tbtop-cms/go
