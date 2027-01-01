#!/bin/bash
# Puts the dashboard's helper on an Ubuntu server that already runs Minecraft
# as a systemd service. Safe to run again: it updates the program and keeps
# your settings, password and history. It never touches the game's files.
#
# Install or update:
# sudo ./install.sh
# Take it off again:
# sudo ./install.sh --remove
#
# Take over a mod list, with the mods that only players run. The one in
# installer/pack beside this folder is taken over by itself, once:
# sudo ./install.sh --pack DIR
#
# GitHub builds the players' installer. To build it on this server as well,
# after each change to the mods:
# sudo ./install.sh --installer ../../installer
#
# It asks for a password and shows a secret line, so run it in a window of
# your own. Run by a program, it does the rest and leaves those two to you.
# Two more options:
# --address NAME[:PORT]: the address the page can reach this server at
# --relink: make a new link, which ends the old one
set -euo pipefail
umask 022
from=$PWD
cd "$(dirname "$(readlink -f "$0")")"
[ "$(id -u)" = 0 ] || { echo "Run this with sudo."; exit 1; }
units=(mcdash.socket mcdash.service mcdash-agent.socket mcdash-agent.service)
jobs=(mcdash-backup.service mcdash-installer.service)

remove='' installer='' address='' relink='' pack_from='' first=''
place=${MCDASH_PLACE:-}
case "$(cat /sys/class/dmi/id/product_name 2>/dev/null)" in Google*) place=google ;; esac
while [ $# -gt 0 ]; do
  case "$1" in
    --remove) remove=1 ;;
    --installer) installer=${2:?Name the installer folder too}; shift ;;
    --pack) pack_from=$(cd "$from" && readlink -f "${2:?Name the pack folder too}") || pack_from=$2; shift ;;
    --address) address=${2:?Name the address too}; shift ;;
    --relink) relink=1 ;;
    *) echo "There's no option $1."; exit 1 ;;
  esac
  shift
done

list=../../installer/pack
[ -n "$pack_from" ] || [ ! -f "$list/modrinth.index.json" ] || { pack_from=$(readlink -f "$list"); first=--first; }
[ -z "$pack_from" ] || [ -f "$pack_from/modrinth.index.json" ] || { echo "$pack_from has no modrinth.index.json."; exit 1; }

if [ -n "$remove" ]; then
  # One by one, because a name that isn't there would stop the rest.
  for u in "${units[@]}"; do systemctl disable --now "$u" 2>/dev/null || true; done
  for u in "${units[@]}" "${jobs[@]}"; do rm -rf "/etc/systemd/system/$u" "/etc/systemd/system/$u.d"; done
  rm -rf /opt/mcdash-installer
  rm -f /etc/polkit-1/rules.d/50-mcdash.rules /usr/local/bin/mcdash
  systemctl daemon-reload
  echo "Removed. Your Minecraft server is untouched. The password and history are still in /var/lib/mcdash."
  exit 0
fi

case "$(uname -m)" in
  aarch64) bin=bin/mcdash-arm64 ;;
  x86_64) bin=bin/mcdash-amd64 ;;
  *) echo "There's no build for $(uname -m)."; exit 1 ;;
esac
# The repo holds no built programs, so they are built here from the code.
if [ -f ../go.mod ] && { [ ! -f "$bin" ] || [ -n "$(find .. -maxdepth 1 -name '*.go' -newer "$bin")" ]; }; then
  command -v go >/dev/null || PATH="$PATH:/usr/local/go/bin"
  command -v go >/dev/null || { apt-get update -q && apt-get install -y -q -o DPkg::Lock::Timeout=600 golang-go; }
  echo "Building the helper. This takes a minute or two the first time."
  GOTOOLCHAIN=auto sh ../build.sh "${bin#bin/mcdash-}"
fi
[ -f "$bin" ] || { echo "$bin is missing. Copy the whole dashboard folder over."; exit 1; }
need=()
command -v tmux >/dev/null || need+=(tmux)
[ -d /usr/share/polkit-1 ] || need+=(polkitd)
if [ ${#need[@]} -gt 0 ]; then apt-get update -q && apt-get install -y -q -o DPkg::Lock::Timeout=600 "${need[@]}"; fi

id mcdash >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin mcdash
install -d -m 0755 /etc/mcdash
[ -f /etc/mcdash/mcdash.env ] || install -m 0644 mcdash.env /etc/mcdash/mcdash.env
sed -i '/^MCDASH_PLACE=/d' /etc/mcdash/mcdash.env
[ -z "$place" ] || echo "MCDASH_PLACE=$place" >> /etc/mcdash/mcdash.env
# The setup script knows best where it keeps backups and the console.
for pair in MCDASH_BACKUP_DIR=BACKUP_DIR MCDASH_TMUX_SOCKET=SOCKET; do
  value=$(sed -n "s|^${pair#*=}=\(/[A-Za-z0-9/._-]*\)$|\1|p" /usr/local/bin/minecraft 2>/dev/null | tail -n 1)
  [ -z "$value" ] || { sed -i "/^${pair%%=*}=/d" /etc/mcdash/mcdash.env; echo "${pair%%=*}=$value" >> /etc/mcdash/mcdash.env; }
done
set -a; . /etc/mcdash/mcdash.env; set +a
service=${MCDASH_SERVICE:-minecraft.service}
server=${MCDASH_SERVER_DIR:-/opt/minecraft/server}
systemctl cat "$service" >/dev/null 2>&1 || { echo "There's no $service yet. Set up the Minecraft server first, or fix the names in /etc/mcdash/mcdash.env."; exit 1; }
[ -x /usr/local/bin/minecraft ] || { echo "The minecraft command is missing. Run server/setup.sh first."; exit 1; }
[ -d "$server" ] || { echo "There's no $server. Fix MCDASH_SERVER_DIR in /etc/mcdash/mcdash.env."; exit 1; }
owner=$(stat -c %U "$server")
[ "$owner" != root ] || { echo "$server belongs to root. The game should run as its own user."; exit 1; }

# The game's user can put a link in place of its own folders, and root would
# follow it anywhere. So these are made as that user.
as_owner() { (cd / && runuser -u "$owner" -- "$@"); }
own_dir() {
  as_owner install -d -m "$1" "$2" 2>/dev/null && return
  # Only for a folder that this user can't make things in. Neither of these follows a link.
  mkdir -m "$1" "$2" && chown -h "$owner:$(id -gn "$owner")" "$2" && return
  echo "$2 should be a folder of $owner's own, and it isn't. Look at what's there before you run this again."
  exit 1
}
own_dir 0700 "$(dirname "$server")/.mcdash"
pack=${MCDASH_PACK_DIR:-/opt/minecraft/pack}
own_dir 0755 "$pack"
write="$(dirname "$server")"
install -m 0755 "$bin" /usr/local/bin/mcdash.new && mv /usr/local/bin/mcdash.new /usr/local/bin/mcdash
for u in "${units[@]}"; do
  sed -e "s|@WRITE@|$write|" -e "s|^User=minecraft|User=$owner|" -e "s|^Group=minecraft|Group=$(id -gn "$owner")|" "$u" > "/etc/systemd/system/$u"
  chmod 0644 "/etc/systemd/system/$u"
done
install -m 0644 mcdash-backup.service /etc/systemd/system/mcdash-backup.service
if [ -n "$installer" ]; then
  src=$(readlink -f "$installer")
  [ -f "$src/build.sh" ] || { echo "$src has no build.sh."; exit 1; }
  need=()
  command -v go >/dev/null || [ -x /usr/local/go/bin/go ] || need+=(golang-go)
  command -v xorriso >/dev/null || need+=(xorriso)
  command -v fsck.hfsplus >/dev/null || need+=(hfsprogs)
  if [ ${#need[@]} -gt 0 ]; then apt-get update -q && apt-get install -y -q -o DPkg::Lock::Timeout=600 "${need[@]}"; fi
  id mcbuild >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin mcbuild
  rm -rf /opt/mcdash-installer.new && cp -r "$src" /opt/mcdash-installer.new
  rm -rf /opt/mcdash-installer.new/installers /opt/mcdash-installer.new/dist
  chown -R root:root /opt/mcdash-installer.new && chmod -R u=rwX,go=rX /opt/mcdash-installer.new
  rm -rf /opt/mcdash-installer && mv /opt/mcdash-installer.new /opt/mcdash-installer
  for f in installer.json icon.png; do
    [ -e "$pack/$f" ] || [ ! -f "$src/pack/$f" ] || as_owner sh -c 'cat > "$1"' - "$pack/$f" < "$src/pack/$f"
  done
  sed -e "s|@PACK@|$pack|" mcdash-installer.service > /etc/systemd/system/mcdash-installer.service
  chmod 0644 /etc/systemd/system/mcdash-installer.service
fi
sed -e "s|@SERVICE@|$service|" -e "s|@BACKUP@|mcdash-backup.service|" -e "s|@BUILD@|mcdash-installer.service|" \
  50-mcdash.rules > /etc/polkit-1/rules.d/50-mcdash.rules
chmod 0644 /etc/polkit-1/rules.d/50-mcdash.rules

systemctl daemon-reload

# Ubuntu's own firewall, the way server/setup.sh opens the game's port. Oracle's
# images refuse everything but SSH until told otherwise.
if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q '^Status: active'; then
  ufw allow 8443/tcp >/dev/null
elif command -v iptables >/dev/null && iptables -S INPUT 2>/dev/null | grep -Eq '^-P INPUT DROP|-j (REJECT|DROP)'; then
  iptables -C INPUT -p tcp --dport 8443 -j ACCEPT 2>/dev/null || iptables -I INPUT -p tcp --dport 8443 -j ACCEPT
  if command -v netfilter-persistent >/dev/null; then
    netfilter-persistent save >/dev/null 2>&1
  elif [ -f /etc/iptables/rules.v4 ]; then
    iptables-save > /etc/iptables/rules.v4
  else
    echo "Port 8443 is open until the next restart of this machine. Install iptables-persistent and run this again to keep it."
  fi
fi

known=$(cat /var/lib/mcdash/address 2>/dev/null || true)
if [ "$place" = google ] && [ -z "$address" ]; then
  # Google tells its machines the address they have on the internet. It's the
  # part before the port, and it may have changed if it was never made static.
  found=$(curl -sf --noproxy '*' -m 5 -H 'Metadata-Flavor: Google' http://metadata.google.internal/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip || true)
  if [[ $found =~ ^[0-9]+(\.[0-9]+){3}$ ]] && { [ -z "$known" ] || [[ ${known%:*} =~ ^[0-9.]+$ && ${known%:*} != "$found" ]]; }; then
    address=$found
    [ -z "$known" ] || { echo; echo "Google has given this machine a new address, so the page needs a new link."; }
  fi
fi
link=''
if [ ! -s /var/lib/mcdash/server.key ] || [ -n "$relink" ] || { [ -n "$address" ] && [ "$address" != "$known" ] && [ "$address:8443" != "$known" ]; }; then link=1; fi
# A program that runs this never gets to see the password or the link.
if ! { [ -t 0 ] && [ -t 1 ]; } && { [ ! -s /var/lib/mcdash/password ] || [ -n "$link" ]; }; then
  echo; echo "The program is in place. The password and the secret line for Vercel are left for the owner alone."
  echo "The owner opens a window on this server and runs:"
  echo; echo "  sudo bash $PWD/install.sh"
  exit 0
fi
if [ ! -s /var/lib/mcdash/password ]; then
  echo; echo "Choose the dashboard's password."
  mcdash passwd
fi
if [ -n "$link" ]; then
  [ -n "$address" ] || address=$known
  [ -n "$address" ] || read -rp "This server's public IP address (the one you connect to): " address
  echo; echo "Copy the next line into Vercel as MC_HELPER. It's shown once."; echo
  MCDASH_INSTALLING=1 mcdash link "$address"
fi
systemctl enable -q "${units[@]}"
copy=''
if [ -n "$pack_from" ]; then
  # The game's user keeps the list, and can't look into anyone's home folder.
  copy=$(mktemp -d)
  chmod 0755 "$copy"
  for f in modrinth.index.json installer.json; do [ ! -f "$pack_from/$f" ] || install -m 0644 "$pack_from/$f" "$copy/$f"; done
fi
start_all() {
  systemctl start mcdash-agent.socket
  systemctl start mcdash.socket
  systemctl start mcdash-agent.service mcdash.service
}
# All of it stops first. A door can't be put back while the program behind it
# runs, and an open page may knock at any moment. Whatever happens in between,
# it starts again.
trap start_all EXIT
systemctl stop "${units[@]}" 2>/dev/null
systemctl reset-failed "${units[@]}" 2>/dev/null || true
pack_failed=''
if [ -n "$copy" ]; then
  as_owner /usr/local/bin/mcdash pack-import $first "$copy" || pack_failed=1
  rm -rf -- "$copy"
fi
trap - EXIT
start_all
sleep 1
systemctl is-active -q mcdash.service mcdash-agent.service || { echo; echo "The helper didn't start. This says why: sudo journalctl -u mcdash -n 30 --no-pager"; exit 1; }
echo
if [ -n "$link" ]; then
  echo "The helper is running. Once that line is in Vercel and the page is redeployed, open the page and sign in."
else
  echo "The helper is running. Open the page on Vercel and sign in."
fi
if [ -n "$pack_failed" ]; then
  echo; echo "But the mod list wasn't taken over. The line above that starts with \"mcdash pack-import\" says why. Run this again once that's fixed."
  exit 1
fi
