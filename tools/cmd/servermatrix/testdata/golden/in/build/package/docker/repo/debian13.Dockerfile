FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/debian:13-slim

RUN echo "deb [ arch=amd64,arm64 ] ${mongo_repo}/apt/debian trixie/${mongo_package}/${server_version} main" | tee /etc/apt/sources.list.d/${mongo_package}-${server_version}.list
