#!/usr/bin/env bash

# Copyright 2022 MongoDB Inc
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

# Meta package test: validates that the mongodb-atlas meta package was published by
# installing it from the repository it was published to.
#   - is_snapshot=true: snapshot mode, runs on every master push; installs the
#     <version>~next build from the testing repo.
#   - is_snapshot=false: release mode, runs post-release; installs the released build
#     from the production repo for server_version.
# mongodb-mongosh is not published to the testing repo, so snapshot mode also adds the
# production repo (server_version) to install mongodb-mongosh from. In release mode the
# production repo serves both, so only one repo is added.

set -Eeou pipefail

VERSION="$("$(dirname "${BASH_SOURCE[0]}")/../../git-version.sh")"

# Both atlas packages must be pinned: the snapshot version (<ver>~next) sorts below the
# released one, so an unpinned install would silently pick the production build instead
# of the one under test.
PKG_VERSION="${VERSION}"
if [[ "${is_snapshot-}" == "true" ]]; then
	PKG_VERSION="${VERSION}~next"
fi
ENTRYPOINT=atlas

docker build \
	--build-arg mongo_repo="${mongo_repo-}" \
	--build-arg mongo_package="${mongo_package-}" \
	--build-arg server_version="${server_version-}" \
	--build-arg is_snapshot="${is_snapshot-}" \
	--build-arg pkg_version="${PKG_VERSION-}" \
	--build-arg entrypoint="${ENTRYPOINT-}" \
	--build-arg pgp_server_version="${pgp_server_version-}" \
	-t "atlascli-${image-}" \
	-f "${image-}.Dockerfile" .
