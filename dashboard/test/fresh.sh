#!/bin/bash
# A new test machine with the helper on it, and the page's relay in front:
# test/fresh.sh NAME PORT
# The same machine set up as one on Google Cloud:
# GOOGLE=1 test/fresh.sh NAME PORT
# After that, run a suite with BOX=NAME BASE=http://127.0.0.1:PORT/api/relay
set -euo pipefail; cd "$(dirname "$0")/.."
box=$1 port=$2 src=/tmp/src-$1 image=${IMAGE:-mctest} installer=$(cd ../installer && pwd)
[ -f /tmp/standin/standin.jar ] && [ -d deploy/bin ] || test/build.sh
docker image inspect "$image" >/dev/null 2>&1 || docker build -q -t "$image" test
(cd "$installer" && go mod download)
docker rm -f "$box" >/dev/null 2>&1 || true
pkill -f "PORT_TAG=$port" 2>/dev/null || true
rm -rf "$src"; mkdir -p "$src"; cp /tmp/standin/standin.jar test/machine.sh test/modrinth.py test/metadata.py ../server/setup.sh "$src/"; cp -r deploy "$src/"
docker run -d --name "$box" --privileged -v /usr/local/go:/usr/local/go:ro -v "$(go env GOMODCACHE)":/gomod:ro -v "$installer":/repo/installer:ro ${EXTRA:-} --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /tmp -v "$src":/src:ro -p "127.0.0.1:1$port:8443" "$image" >/dev/null
for i in $(seq 40); do docker exec "$box" systemctl is-system-running 2>/dev/null | grep -qE 'running|degraded' && break; sleep .5; done
docker exec "$box" bash -c '/src/machine.sh && cp -r /src/deploy /root/deploy' >"/tmp/$box.machine.log" 2>&1 || { tail -5 "/tmp/$box.machine.log"; exit 1; }
# A script plays the address that tells a Google machine about itself, and the
# files lie where GitHub's ZIP puts them.
[ -z "${GOOGLE:-}" ] || docker exec "$box" bash -c 'ip addr add 169.254.169.254/32 dev lo && echo "169.254.169.254 metadata.google.internal" >> /etc/hosts && echo 203.0.113.7 > /run/external-ip && systemd-run -q --unit metadata python3 /src/metadata.py && mkdir -p /root/FreeMC-main/dashboard && cp -r /src/deploy /root/FreeMC-main/dashboard/ && cp -r /repo/installer /root/FreeMC-main/installer'
python3 test/answer.py "$box" "1$port" "/tmp/$box.key" ${GOOGLE:+google}
cd web; PACK_REPO=someone/some-server MC_HELPER=$(cat "/tmp/$box.key") PORT=$port nohup node dev.mjs "PORT_TAG=$port" >"/tmp/$box.relay.log" 2>&1 &
sleep 1; echo "$box ready"
