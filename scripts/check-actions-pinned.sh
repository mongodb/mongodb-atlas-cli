#!/bin/bash
# Copyright 2026 MongoDB Inc
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Fails if a GitHub Actions `uses:` reference is not pinned to a full commit SHA.
# Tags and branches (@v4, @main, @latest) and missing refs are mutable, so the
# action owner can silently change the code we run. Local actions (./) are exempt.

set -euo pipefail

SCRIPT_DIR="${BASH_SOURCE%/*}"
cd "$SCRIPT_DIR/.."

# All workflow and action definition files
FILES=$(find .github -type f \( -name '*.yml' -o -name '*.yaml' \) | sort)

# Each grep below narrows the list of `uses:` lines down to the unpinned ones.
# `|| true` because grep -v exits 1 when nothing is left, which is the success case.
UNPINNED=$(
    # Every real `uses:` line (skips commented-out lines), with file:line prefix
    grep -nE '^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*[^[:space:]#]' $FILES |
    # Drop local actions (./), they live in this repo
    grep -vE 'uses:[[:space:]]*["'"'"']?\./' |
    # Drop refs pinned to exactly 40 lowercase hex chars (a trailing # comment is fine)
    grep -vE 'uses:[[:space:]]*["'"'"']?[^[:space:]#]+@[0-9a-f]{40}["'"'"']?([[:space:]]|$)' ||
    true
)

if [ -n "$UNPINNED" ]; then
    echo "GitHub Actions must be pinned to a full 40-character commit SHA (add the version as a trailing comment):"
    echo "$UNPINNED"
    exit 1
fi

echo "all GitHub Actions are pinned to commit SHAs"
