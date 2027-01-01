#!/bin/bash
# Turns a fresh Ubuntu container into a game server, using the real
# server/setup.sh. Only the game itself is a stand-in: the script is
# pointed at a copy of Fabric's download server that hands out StandIn.jar.
set -euo pipefail
# The same stand-in answers for Modrinth and Fabric over HTTPS, under a
# certificate only this machine trusts.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj /CN=stand-in -keyout /root/fake.key -out /usr/local/share/ca-certificates/fake.crt \
	-addext "subjectAltName=DNS:api.modrinth.com,DNS:cdn.modrinth.com,DNS:meta.fabricmc.net" 2>/dev/null
update-ca-certificates >/dev/null 2>&1
echo "127.0.0.1 api.modrinth.com cdn.modrinth.com meta.fabricmc.net" >> /etc/hosts
systemd-run -q --unit fakenet python3 /src/modrinth.py serve /src/standin.jar
sleep 1
cd /root && cp /src/setup.sh . && sed -i 's/openjdk-\$JAVA_VERSION-jre-headless/openjdk-21-jre-headless/' setup.sh
MC_VERSION=26.4.1 JAVA_VERSION=21 MEMORY_MB=1024 FABRIC_META=http://127.0.0.1:9000 bash setup.sh || [ $? = 3 ]
# The stand-in isn't Minecraft, so there's no EULA to accept. This takes the
# question out of the test machine instead of answering it.
printf '#!/bin/sh\nexit 0\n' > /usr/local/lib/minecraft/check-eula
echo "eula=not-minecraft" > /opt/minecraft/server/eula.txt
sed -i 's/JAVA_FLAGS=.*/JAVA_FLAGS="-XX:+UseSerialGC"/; s/MEMORY_MB=.*/MEMORY_MB="128"/; s/START_MB=.*/START_MB="128"/' /etc/minecraft/server.conf
sed -i 's/RestartSec=10/RestartSec=3/' /etc/systemd/system/minecraft.service
systemctl daemon-reload
systemctl start minecraft
# Go's modules come from a local copy, since this machine may not be online.
mkdir -p /etc/systemd/system/mcdash-installer.service.d
printf '[Service]\nEnvironment=GOPROXY=file:///gomod/cache/download GONOSUMDB=* GONOSUMCHECK=1 GOFLAGS=-mod=mod GONOSUMDB=* GOTOOLCHAIN=local\n' > /etc/systemd/system/mcdash-installer.service.d/test.conf
