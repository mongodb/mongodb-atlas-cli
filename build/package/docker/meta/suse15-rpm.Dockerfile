FROM registry.suse.com/suse/sle15

ARG mongo_repo
ARG mongo_package
ARG atlas_repo_version
ARG mongosh_repo_version
ARG pkg_version
ARG entrypoint
ARG pgp_server_version

RUN rpm --import https://pgp.mongodb.com/server-${pgp_server_version}.asc
RUN rpm --import https://pgp.mongodb.com/server-dev.asc

RUN zypper addrepo --gpgcheck "${mongo_repo}/zypper/suse/15/${mongo_package}/${atlas_repo_version}/x86_64/" ${mongo_package}-${atlas_repo_version}
RUN zypper addrepo --gpgcheck "${mongo_repo}/zypper/suse/15/${mongo_package}/${mongosh_repo_version}/x86_64/" ${mongo_package}-${mongosh_repo_version}

RUN set -eux; \
    zypper in -y mongodb-atlas=${pkg_version} mongodb-atlas-cli=${pkg_version} mongodb-mongosh; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas)" = "${pkg_version}"; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas-cli)" = "${pkg_version}"

RUN mongosh --version
RUN ${entrypoint} --version

ENV ENTRY=${entrypoint}

ENTRYPOINT $ENTRY
