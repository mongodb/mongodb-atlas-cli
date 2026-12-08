FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/debian:12-slim

ARG mongo_repo
ARG mongo_package
ARG atlas_repo_version
ARG mongosh_repo_version
ARG pkg_version
ARG entrypoint
ARG pgp_server_version

RUN set -eux; \
	apt-get update; \
	apt-get install -y --no-install-recommends \
		ca-certificates \
		curl \
		gnupg \
		apt-transport-https \
	; \
	if ! command -v ps > /dev/null; then \
		apt-get install -y --no-install-recommends procps; \
	fi; \
	curl -L https://www.mongodb.org/static/pgp/server-${pgp_server_version}.asc | apt-key add -; \
	curl -L https://pgp.mongodb.com/server-dev.asc | apt-key add -; \
	echo "deb [ arch=amd64,arm64 ] ${mongo_repo}/apt/debian bookworm/${mongo_package}/${atlas_repo_version} main" | tee /etc/apt/sources.list.d/${mongo_package}-${atlas_repo_version}.list; \
	echo "deb [ arch=amd64,arm64 ] ${mongo_repo}/apt/debian bookworm/${mongo_package}/${mongosh_repo_version} main" | tee /etc/apt/sources.list.d/${mongo_package}-${mongosh_repo_version}.list; \
	apt-get update; \
	apt-get install -y mongodb-atlas=${pkg_version} mongodb-atlas-cli=${pkg_version} mongodb-mongosh; \
	dpkg -s mongodb-atlas | grep -qx "Version: ${pkg_version}"; \
	dpkg -s mongodb-atlas-cli | grep -qx "Version: ${pkg_version}"; \
	rm -rf /var/lib/apt/lists/*

RUN mongosh --version
RUN ${entrypoint} --version

ENV ENTRY=${entrypoint}

ENTRYPOINT $ENTRY
