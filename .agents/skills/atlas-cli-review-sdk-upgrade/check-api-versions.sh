#!/usr/bin/env bash

# Copyright 2026 MongoDB Inc
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Lists the operations the store calls through s.clientv2 whose Atlas API
# version (application/vnd.atlas.YYYY-MM-DD+json) differs between two SDK majors.
#
# Usage: check-api-versions.sh <old module version> <new module version> [store dir]
#   e.g. check-api-versions.sh v20250312029@v20250312029.0.0 v20261209001@v20261209001.0.0
#
# Output: one line per affected operation: <API>.<Operation> <old version> <new version>
# Exits 1 when there is at least one.

set -euo pipefail

old="${1:?old SDK version, e.g. v20250312029@v20250312029.0.0}"
new="${2:?new SDK version, e.g. v20261209001@v20261209001.0.0}"
store="${3:-internal/store}"

sdk_ops() {
  local dir
  dir=$(go mod download -json "go.mongodb.org/atlas-sdk/$1" | sed -nE 's/^[[:space:]]*"Dir": "(.*)",?$/\1/p')
  awk '
    /^func \(a \*[A-Za-z0-9]+APIService\) [A-Za-z0-9]+Execute\(/ {
      split($0, p, /[*) (]+/); svc = p[3]; sub(/Service$/, "", svc); op = p[4]; sub(/Execute$/, "", op)
    }
    /localVarHTTPHeaderAccepts :=/ && op != "" {
      if (match($0, /vnd\.atlas\.[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]/)) print svc "." op, substr($0, RSTART + 10, 10)
      op = ""
    }' "$dir"/admin/api_*.go | sort
}

changed=$(join <(sdk_ops "$old") <(sdk_ops "$new") | awk '$2 != $3')

affected=$(grep -rhoE 's\.clientv2\.[A-Za-z0-9]+API\.[A-Za-z0-9]+\(' "$store" --include='*.go' --exclude='*_test.go' \
  | sed -E 's/^s\.clientv2\.//; s/\($//' | sort -u | join - <(echo "$changed") || true)

if [ -z "$affected" ]; then
  echo "No store call through s.clientv2 changes Atlas API version."
  exit 0
fi

echo "$affected"
exit 1
