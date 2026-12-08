FROM registry.suse.com/bci/bci-base:16.0

ARG mongo_repo
ARG mongo_package
ARG atlas_repo_version
ARG mongosh_repo_version
ARG pkg_version
ARG entrypoint
ARG pgp_server_version

# server-9.asc has no trailing newline, which rpm on SLES 16 rejects
RUN set -eux; \
    curl --silent --show-error --fail --location --retry 3 \
    --output mongodb.asc \
    https://pgp.mongodb.com/server-${pgp_server_version}.asc; \
    echo >> mongodb.asc; \
    rpm --import mongodb.asc; \
    rm mongodb.asc; \
    curl --silent --show-error --fail --location --retry 3 \
    --output mongodb-dev.asc \
    https://pgp.mongodb.com/server-dev.asc; \
    echo >> mongodb-dev.asc; \
    rpm --import mongodb-dev.asc; \
    rm mongodb-dev.asc

RUN zypper addrepo --gpgcheck "${mongo_repo}/zypper/suse/16/${mongo_package}/${atlas_repo_version}/x86_64/" ${mongo_package}-${atlas_repo_version}
RUN zypper addrepo --gpgcheck "${mongo_repo}/zypper/suse/16/${mongo_package}/${mongosh_repo_version}/x86_64/" ${mongo_package}-${mongosh_repo_version}

RUN set -eux; \
    zypper in -y mongodb-atlas=${pkg_version} mongodb-atlas-cli=${pkg_version} mongodb-mongosh; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas)" = "${pkg_version}"; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas-cli)" = "${pkg_version}"

RUN mongosh --version
RUN ${entrypoint} --version

ENV ENTRY=${entrypoint}

ENTRYPOINT $ENTRY
