FROM 901841024863.dkr.ecr.us-east-1.amazonaws.com/dockerhub/library/debian:13-slim

RUN apt-get install -y ./${entrypoint}.deb
