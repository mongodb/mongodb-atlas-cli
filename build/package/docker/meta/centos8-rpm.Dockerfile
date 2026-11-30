FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/centos:8

ARG meta_pkg_url
ARG cli_pkg_url
ARG entrypoint
ARG server_version
ARG pgp_server_version

RUN rm -rf /etc/yum.repos.d/*

RUN printf "[mongodb-org-${server_version}]\nname=MongoDB Repository\nbaseurl=https://repo.mongodb.org/yum/redhat/\$releasever/mongodb-org/${server_version}/x86_64/\ngpgcheck=1\nenabled=1\ngpgkey=https://pgp.mongodb.com/server-${pgp_server_version}.asc\n" > /etc/yum.repos.d/mongodb-org-${server_version}.repo

RUN set -eux; \
    curl --silent --show-error --fail --location --retry 3 \
    --output ${entrypoint}.rpm \
    ${meta_pkg_url}; \
    curl --silent --show-error --fail --location --retry 3 \
    --output ${entrypoint}-cli.rpm \
    ${cli_pkg_url}; \
    yum install -y ./${entrypoint}.rpm ./${entrypoint}-cli.rpm; \
    rm ./${entrypoint}.rpm ./${entrypoint}-cli.rpm

RUN mongosh --version
RUN ${entrypoint} --version

ENV ENTRY=${entrypoint}

ENTRYPOINT $ENTRY
