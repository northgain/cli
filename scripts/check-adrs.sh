#!/bin/sh
# Fails when go.mod requires a module that no ADR in docs/adr/ names.
set -eu
cd "$(dirname "$0")/.."

modules=$(go list -m -f '{{if not (or .Main .Indirect)}}{{.Path}}{{end}}' all)
failed=0
for module in $modules; do
	if ! grep -rqF "$module" docs/adr/ 2>/dev/null; then
		echo "$module is required in go.mod but no ADR in docs/adr/ says why the standard library cannot do the job"
		failed=1
	fi
done
exit "$failed"
