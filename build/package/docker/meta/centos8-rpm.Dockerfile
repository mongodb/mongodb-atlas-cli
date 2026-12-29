FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/centos:8

ARG mongo_repo
ARG mongo_package
ARG server_version
ARG is_snapshot
ARG pkg_version
ARG entrypoint
ARG pgp_server_version

RUN rm -rf /etc/yum.repos.d/*

RUN printf "[${mongo_package}-${server_version}]\nname=MongoDB Repository\nbaseurl=${mongo_repo}/yum/redhat/\$releasever/${mongo_package}/${server_version}/x86_64/\ngpgcheck=1\nenabled=1\ngpgkey=https://pgp.mongodb.com/server-${pgp_server_version}.asc\n" > /etc/yum.repos.d/${mongo_package}.repo

RUN if [ "${is_snapshot}" = "true" ]; then printf "[${mongo_package}-testing]\nname=MongoDB Repository\nbaseurl=${mongo_repo}/yum/redhat/\$releasever/${mongo_package}/testing/x86_64/\ngpgcheck=1\nenabled=1\ngpgkey=https://pgp.mongodb.com/server-dev.asc\n" > /etc/yum.repos.d/${mongo_package}-testing.repo; fi

RUN set -eux; \
    yum install -y mongodb-atlas-${pkg_version} mongodb-atlas-cli-${pkg_version} mongodb-mongosh; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas)" = "${pkg_version}"; \
    test "$(rpm -q --qf '%{VERSION}' mongodb-atlas-cli)" = "${pkg_version}"

RUN mongosh --version
RUN ${entrypoint} --version

ENV ENTRY=${entrypoint}

ENTRYPOINT $ENTRY
