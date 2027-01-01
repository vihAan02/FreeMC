#!/bin/bash
# Swaps a test machine's helper for the ARM build, run by an emulator:
# EXTRA="-v /tmp/q:/q:ro" test/fresh.sh t5 4005 && test/arm.sh t5
# /tmp/q holds qemu-aarch64 and the libraries it needs.
docker exec "$1" bash -c '
systemctl stop mcdash mcdash-agent mcdash.socket mcdash-agent.socket
cp /root/deploy/bin/mcdash-arm64 /usr/local/bin/
rm /usr/local/bin/mcdash
printf "#!/bin/sh\nexec /q/ld-linux-x86-64.so.2 --library-path /q /q/qemu-aarch64 /usr/local/bin/mcdash-arm64 \"\$@\"\n" > /usr/local/bin/mcdash
chmod 755 /usr/local/bin/mcdash
# The emulator writes its own code as it goes, which the real units forbid.
for u in mcdash mcdash-agent; do mkdir -p /etc/systemd/system/$u.service.d; printf "[Service]\nMemoryDenyWriteExecute=no\nSystemCallFilter=\nSystemCallArchitectures=\nMemoryMax=infinity\nMemoryHigh=infinity\nTasksMax=infinity\n" > /etc/systemd/system/$u.service.d/emulate.conf; done
systemctl daemon-reload; systemctl start mcdash-agent.socket mcdash.socket mcdash-agent mcdash; sleep 3
systemctl is-active mcdash mcdash-agent; ps -eo args | grep -c "[q]emu-aarch64 /usr/local/bin/mcdash-arm64"'
