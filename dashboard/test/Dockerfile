FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends systemd systemd-sysv dbus polkitd tmux openjdk-21-jre-headless util-linux curl ca-certificates sudo procps iproute2 python3 cron xorriso hfsprogs && apt-get clean && systemctl mask systemd-udevd systemd-resolved getty@ console-getty systemd-logind
CMD ["/sbin/init"]
