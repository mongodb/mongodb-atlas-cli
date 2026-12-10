FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/debian:13-slim

RUN echo "deb [ arch=amd64,arm64 ] https://repo.mongodb.org/apt/debian trixie/mongodb-org/${server_version} main" | tee /etc/apt/sources.list.d/mongodb-org-${server_version}.list
