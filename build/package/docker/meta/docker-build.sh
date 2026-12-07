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

set -Eeou pipefail

VERSION="$("$(dirname "${BASH_SOURCE[0]}")/../../git-version.sh")"

FILE_EXT=deb
if [[ "${image-}" =~ "rpm" ]]; then
	FILE_EXT=rpm
fi

META_PKG_URL=https://mongodb-mongocli-build.s3.amazonaws.com/${project-}/dist/${revision-}_${created_at-}/mongodb-atlas_${VERSION}-next_linux_all.${FILE_EXT}
# mongodb-atlas-cli is not in the repository until the first release publishes there, so
# install the commit's own package, the same file the non-meta smoke tests install.
CLI_PKG_URL=https://mongodb-mongocli-build.s3.amazonaws.com/${project-}/dist/${revision-}_${created_at-}/mongodb-atlas-cli_${VERSION}-next_linux_x86_64.${FILE_EXT}
ENTRYPOINT=atlas

docker build \
	--build-arg meta_pkg_url="${META_PKG_URL-}" \
	--build-arg cli_pkg_url="${CLI_PKG_URL-}" \
	--build-arg entrypoint="${ENTRYPOINT-}" \
	--build-arg server_version="${server_version-}" \
	--build-arg pgp_server_version="${pgp_server_version-}" \
	-t "atlascli-${image-}" \
	-f "${image-}.Dockerfile" .
