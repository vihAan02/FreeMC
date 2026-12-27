#!/usr/bin/env bash
# Sets up a Fabric Minecraft server on Ubuntu, on ARM or x86.
# Run it with: sudo bash setup.sh
#
# You can run it again at any time. It keeps your world, mods, settings
# and accepted EULA, and it never restarts a server that is running.
#
# Exit codes: 0 done, 1 something failed, 3 waiting for you to accept
# Minecraft's EULA.

set -euo pipefail

# ==================== Settings ====================

# The Minecraft version your mods need, such as 1.21.11 or 26.1.2.
# Leave it empty on a later run to keep the installed version.
MC_VERSION="${MC_VERSION:-}"

# A Modrinth modpack whose mods this server should run: the path of its
# modrinth.index.json, or an https address of that file. The pack then
# decides the Minecraft and Fabric Loader versions. Leave it empty to add
# mods yourself, or to leave the mods alone on a later run.
PACK="${PACK:-}"

# The Fabric Loader version, or "latest" for the newest stable one.
# "latest" is looked up on the first run and kept after that.
LOADER_VERSION="${LOADER_VERSION:-latest}"

# The Fabric installer version. "latest" works the same way.
INSTALLER_VERSION="${INSTALLER_VERSION:-latest}"

# Java's major version, or "auto" to pick it from the Minecraft version.
JAVA_VERSION="${JAVA_VERSION:-auto}"

# Memory for the server in MB, or "auto" for two thirds of the machine's
# memory, up to 8192.
MEMORY_MB="${MEMORY_MB:-auto}"

# Used only when server.properties doesn't exist yet. The name is the line
# under the server in Minecraft's own list, and the dashboard shows it too.
# The seed decides the land of the new world. When you leave it out, the
# script asks for one in a terminal, and takes a random one anywhere else.
MAX_PLAYERS="${MAX_PLAYERS:-5}"
SERVER_NAME="${SERVER_NAME:-}"
SEED_GIVEN="${SEED+yes}"
SEED="${SEED:-}"

# Ports to open in Ubuntu's own firewall, if that is on: 25565/tcp for the
# game and 24454/udp for the mod Simple Voice Chat. Put a space between them.
# Google and Oracle have a second firewall, which you change on their website.
OPEN_PORTS="${OPEN_PORTS:-25565/tcp 24454/udp}"

# When the nightly backup runs, and how many of each kind to keep. The time
# zone is a name such as Europe/Paris. What you choose is kept on later runs.
# Until then it's 4 in the morning, UTC, and 7 backups.
BACKUP_TIME="${BACKUP_TIME:-}"
TIME_ZONE="${TIME_ZONE:-}"
KEEP_BACKUPS="${KEEP_BACKUPS:-}"

# Where Fabric's versions come from. Change it only for testing.
FABRIC_META="${FABRIC_META:-https://meta.fabricmc.net}"

# ================ End of settings =================

MC_USER=minecraft
HOME_DIR=/opt/minecraft
SERVER_DIR=$HOME_DIR/server
BACKUP_DIR=/opt/backups
CONF_DIR=/etc/minecraft
CONF=$CONF_DIR/server.conf
LIB_DIR=/usr/local/lib/minecraft
JAR=fabric-server-launch.jar

say() { printf '\n==> %s\n' "$*"; }
note() { printf '    %s\n' "$*"; }
die() { printf '\nStopped: %s\n' "$*" >&2; exit 1; }

# Reads one value from the settings saved by the last run.
installed() {
[ -r "$CONF" ] || return 0
sed -n "s/^$1=//p" "$CONF" | tr -d '"' | tail -n 1
}

fetch() { curl -fsSL --retry 3 --connect-timeout 20 "$@"; }

# True when version $1 is older than version $2.
older() {
[ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n 1)" = "$1" ]
}

# True when $1 is one line of up to $2 characters. The locale makes it count
# characters and not bytes, whatever the login's own is.
one_line() {
local LC_ALL=C.UTF-8
[[ ${#1} -le $2 && $1 =~ ^[[:print:]]*$ ]]
}

java_for() {
local version=$1
[[ $version =~ ^[0-9]+(\.[0-9]+){1,2}$ ]] ||
die "I can't tell which Java Minecraft $version needs. Set JAVA_VERSION as well."
if ! older "$version" 26; then echo 25
elif ! older "$version" 1.20.5; then echo 21
elif ! older "$version" 1.17; then echo 17
else echo 8
fi
}

# Writes stdin to a root-owned file, but only when the content differs.
# Sets CHANGED=1 when it wrote something.
CHANGED=0
install_file() {
local mode=$1 path=$2 tmp
tmp=$(mktemp)
cat > "$tmp"
if ! cmp -s "$tmp" "$path"; then
install -D -o root -g root -m "$mode" "$tmp" "$path"
CHANGED=1
fi
rm -f "$tmp"
}

# Everything that has to do with PACK's list. It checks the whole list each
# time, whatever it's asked to do:
# versions: print the Minecraft and Fabric Loader versions
# missing: print the name and address of each mod that isn't here yet
# check: compare the downloads with the list
# place: move the downloads in, take the pack's older mods out, and print
# what changed
PACK_FILE=""
PACK_DIR=""
pack_tool() {
python3 -I - "$1" "$PACK_FILE" "$PACK_DIR" "$SERVER_DIR/mods" "$CONF_DIR/pack-mods" "$MC_USER" <<'PYTHON'
import hashlib, json, os, re, shutil, stat, sys
step, pack_file, downloads, mods, list_file, owner = sys.argv[1:]
folder = None
# The same names that the dashboard takes. None of them can leave the folder.
NAME = re.compile(r"[A-Za-z0-9\[(][A-Za-z0-9 ._+,'!&~()\[\]-]{0,180}\.jar")
ADDRESS = re.compile(r"https://cdn\.modrinth\.com/[!-~]+")

def stop(why):
    sys.exit("    " + why)

def read_pack():
    try:
        with open(pack_file, encoding="utf-8-sig") as f:
            pack = json.load(f)
        versions = [pack["dependencies"]["minecraft"], pack["dependencies"]["fabric-loader"]]
        if not all(re.fullmatch(r"[A-Za-z0-9._-]+", v) for v in versions):
            stop("The pack's versions have a character that doesn't belong there.")
        wanted = {}
        for f in pack["files"]:
            if (f.get("env") or {}).get("server") == "unsupported":
                continue
            path, size, sha = f["path"], f["fileSize"], f["hashes"]["sha512"].lower()
            name = path[len("mods/"):]
            if not path.startswith("mods/") or ".." in path or not NAME.fullmatch(name):
                stop(f"The pack wants a file at {path!a}. I only take jars directly in mods/.")
            address = next((a for a in f["downloads"] if ADDRESS.fullmatch(a)), None)
            if not address:
                stop(f"{name} has no address at https://cdn.modrinth.com/, the only place I download from.")
            if type(size) is not int or size < 1 or not re.fullmatch(r"[0-9a-f]{128}", sha):
                stop(f"The pack doesn't say what {name} should be, so I couldn't check it.")
            if name in wanted:
                stop(f"The pack has {name} twice.")
            wanted[name] = (sha, size, address)
    except (KeyError, TypeError, ValueError, AttributeError):
        stop("PACK isn't a modrinth.index.json for Fabric, or it's damaged.")
    return versions, wanted

# The game's user could put a link in place of the mods folder at any moment.
# So the folder is opened once, without following one, and every name of a mod
# below is looked up in there.
def open_mods():
    server = os.open(os.path.dirname(mods), os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    return os.open(os.path.basename(mods), os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=server)

def is_there(name):
    try:
        os.lstat(name, dir_fd=folder)
        return True
    except FileNotFoundError:
        return False

# Empty when there is no such file.
def sha512(path):
    if not is_there(path) or not stat.S_ISREG(os.lstat(path, dir_fd=folder).st_mode):
        return ""
    total = hashlib.sha512()
    with open(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder), "rb") as f:
        while part := f.read(1 << 20):
            total.update(part)
    return total.hexdigest()

# The dashboard adds .disabled to a mod that you turn off. It stays off until
# the pack brings another version of it.
def places(name):
    return [name, name + ".disabled"]

def is_here(name, sha):
    return any(sha512(path) == sha for path in places(name))

# The pack's mods in the mods folder, one hash and name per line. The hash
# tells the pack's file from one of yours with the same name.
def read_list():
    if not os.path.exists(list_file):
        return set()
    with open(list_file, encoding="ascii") as f:
        lines = [line.rstrip("\n").split("  ", 1) for line in f]
    return {(sha, name) for sha, name in lines if NAME.fullmatch(name)}

def write_list(entries):
    with open(list_file + ".new", "w", encoding="ascii") as f:
        f.writelines(f"{sha}  {name}\n" for sha, name in sorted(entries, key=lambda e: e[1]))
    os.chmod(list_file + ".new", 0o644)
    os.replace(list_file + ".new", list_file)

def check(names):
    for name in names:
        sha, size, _ = wanted[name]
        path = os.path.join(downloads, name)
        if not os.path.isfile(path):
            stop(f"{name} didn't arrive.")
        if os.path.getsize(path) != size:
            stop(f"{name} has {os.path.getsize(path)} bytes, but the pack says {size}.")
        if sha512(path) != sha:
            stop(f"{name} isn't the file that the pack describes.")

def place(names):
    for name in names:
        path = os.path.join(downloads, name)
        shutil.chown(path, owner, owner)
        os.chmod(path, 0o664)
    ours = read_list()
    pack = {(wanted[name][0], name) for name in wanted}
    added = {(wanted[name][0], name) for name in names}
    # Written before anything moves, so that a power cut can't make the
    # script forget a mod that it added.
    if not added <= ours:
        write_list(ours | added)
    # A rename leaves the old file open for a server that is still running.
    for name in names:
        if is_there(name) and (sha512(name), name) not in ours:
            os.replace(name, name + ".replaced", src_dir_fd=folder, dst_dir_fd=folder)
            print(f"Kept your own {name} as {name}.replaced")
        os.replace(os.path.join(downloads, name), name, dst_dir_fd=folder)
        print(f"Added {name}")
    for sha, name in sorted(ours - pack, key=lambda e: e[1]):
        for path in places(name):
            if sha512(path) == sha:
                os.remove(path, dir_fd=folder)
                print(f"Took out {name}")
    # The whole pack is here now. A mod that already was, such as an update from
    # the dashboard, goes on the list too, so that the next pack can replace it.
    if ours | added != pack:
        write_list(pack)

versions, wanted = read_pack()
try:
    if step == "versions":
        print(*versions)
        sys.exit()
    folder = open_mods()
    missing = [name for name in wanted if not is_here(name, wanted[name][0])]
    if step == "missing":
        for name in missing:
            print(name, wanted[name][2], sep="\t")
    else:
        check(missing)
        if step == "place":
            place(missing)
except (OSError, ValueError) as problem:
    stop(str(problem))
PYTHON
}

# ---------------- Checks ----------------

[ "$(id -u)" -eq 0 ] || die "run this with sudo: sudo bash setup.sh"
command -v apt-get >/dev/null || die "this script is for Ubuntu."
[ -d /run/systemd/system ] || die "this system doesn't run systemd, which starts the server on boot."

# The pack decides the versions, so it's read before anything changes. The
# script works from a copy, in case the file changes meanwhile.
if [ -n "$PACK" ]; then
command -v python3 >/dev/null || die "I need python3 to read PACK. Install it and run this again:
sudo apt-get update && sudo apt-get install -y python3"
trap 'rm -rf -- "$PACK_FILE" ${PACK_DIR:+"$PACK_DIR"}' EXIT
PACK_FILE=$(mktemp)
case $PACK in
https://*) fetch --proto '=https' -o "$PACK_FILE" "$PACK" || die "the pack's list didn't download. Check the address in PACK, or run this again." ;;
*://*) die "PACK must be a file on this machine or an address that starts with https://" ;;
*) cat -- "$PACK" > "$PACK_FILE" || die "I can't read the file in PACK: $PACK" ;;
esac
PACK_VERSIONS=$(pack_tool versions) || die "I can't use this pack. Nothing was changed."
PACK_MC=${PACK_VERSIONS% *}
PACK_LOADER=${PACK_VERSIONS#* }
[ -z "$MC_VERSION" ] || [ "$MC_VERSION" = "$PACK_MC" ] ||
die "MC_VERSION is $MC_VERSION, but the pack is for Minecraft $PACK_MC. Leave MC_VERSION out and the pack decides."
[ "$LOADER_VERSION" = latest ] || [ "$LOADER_VERSION" = "$PACK_LOADER" ] ||
die "LOADER_VERSION is $LOADER_VERSION, but the pack is for Fabric Loader $PACK_LOADER. Leave LOADER_VERSION out and the pack decides."
MC_VERSION=$PACK_MC
LOADER_VERSION=$PACK_LOADER
fi

WORLD=$(sed -n 's/^level-name=//p' "$SERVER_DIR/server.properties" 2>/dev/null | tr -d '\r' | tail -n 1 || true)
WORLD=$SERVER_DIR/${WORLD:-world}
OLD_MC_VERSION=$(installed MC_VERSION)
MC_VERSION=${MC_VERSION:-$OLD_MC_VERSION}
[ -n "$MC_VERSION" ] || die "set MC_VERSION first. Your mods decide it. Example:
sudo MC_VERSION=1.21.11 bash setup.sh"
[[ $MC_VERSION =~ ^[A-Za-z0-9._-]+$ ]] || die "MC_VERSION has a character that doesn't belong there: $MC_VERSION"
BACKUP_TIME=${BACKUP_TIME:-$(installed BACKUP_TIME)}
BACKUP_TIME=${BACKUP_TIME:-04:00}
TIME_ZONE=${TIME_ZONE:-$(installed TIME_ZONE)}
TIME_ZONE=${TIME_ZONE:-UTC}
KEEP_BACKUPS=${KEEP_BACKUPS:-$(installed KEEP_BACKUPS)}
KEEP_BACKUPS=${KEEP_BACKUPS:-7}
[[ $MAX_PLAYERS =~ ^[1-9][0-9]{0,3}$ ]] || die "MAX_PLAYERS must be a whole number of 1 or more."
one_line "$SERVER_NAME" 60 || die "SERVER_NAME can be one line of up to 60 letters."
one_line "$SEED" 100 || die "SEED can be one line of up to 100 characters."
[[ $BACKUP_TIME =~ ^([01][0-9]|2[0-3]):[0-5][0-9]$ ]] || die "BACKUP_TIME must look like 04:00."
[[ $TIME_ZONE =~ ^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$ ]] && systemd-analyze calendar "*-*-* $BACKUP_TIME:00 $TIME_ZONE" >/dev/null 2>&1 ||
die "TIME_ZONE must be a name such as Europe/Paris or America/New_York, and this machine doesn't know \"$TIME_ZONE\"."
[[ $KEEP_BACKUPS =~ ^[1-9][0-9]*$ ]] || die "KEEP_BACKUPS must be a whole number of 1 or more."

# Minecraft can't open a world that a newer version has already saved. After
# you restore an older backup, ALLOW_OLDER=yes lets you go back with it.
if [ "${ALLOW_OLDER:-no}" != yes ] && [ -n "$OLD_MC_VERSION" ] && [ -d "$WORLD" ] && older "$MC_VERSION" "$OLD_MC_VERSION"; then
die "your world was made in Minecraft $OLD_MC_VERSION, and $MC_VERSION is older. Going back would damage it.
If you restored a backup from $MC_VERSION, add ALLOW_OLDER=yes."
fi

[ "$JAVA_VERSION" != auto ] || JAVA_VERSION=$(java_for "$MC_VERSION")

TOTAL_MB=$(awk '/^MemTotal:/ {print int($2 / 1024)}' /proc/meminfo)
if [ "$MEMORY_MB" = auto ]; then
MEMORY_MB=$((TOTAL_MB * 2 / 3))
[ "$MEMORY_MB" -le 8192 ] || MEMORY_MB=8192
fi
[[ $MEMORY_MB =~ ^[0-9]+$ ]] || die "MEMORY_MB must be a whole number."
[ "$MEMORY_MB" -ge 1024 ] || die "this machine has $TOTAL_MB MB of memory, which is too little."
[ "$MEMORY_MB" -lt "$TOTAL_MB" ] || die "MEMORY_MB is $MEMORY_MB, but the machine only has $TOTAL_MB MB."

# ---------------- The seed ----------------

# Asked here, so that nobody has to wait for the question.
if [ -z "$SEED$SEED_GIVEN" ] && [ ! -e "$SERVER_DIR/server.properties" ] && [ ! -e "$WORLD/level.dat" ] && [ -t 0 ] && [ -t 2 ]; then
say "Choosing the seed of the new world"
note "It decides the land. The same seed in the same version gives the same land."
while :; do
read -r -p "    Type a seed, or press Enter for a random one: " SEED || echo
! one_line "$SEED" 100 || break
note "A seed can be one line of up to 100 characters."
done
fi

# ---------------- Packages ----------------

say "Installing Java $JAVA_VERSION and tmux"
export DEBIAN_FRONTEND=noninteractive
JAVA_PACKAGE=openjdk-$JAVA_VERSION-jre-headless
PACKAGES=("$JAVA_PACKAGE" tmux curl ca-certificates python3 util-linux procps)
MISSING=()
for package in "${PACKAGES[@]}"; do
dpkg-query -W -f '${Status}' "$package" 2>/dev/null | grep -q 'ok installed' || MISSING+=("$package")
done
if [ "${#MISSING[@]}" -gt 0 ]; then
# A new machine updates itself right after its first boot, so wait for that.
for attempt in 1 2 3 4 5 6; do
apt-get update -q && break
[ "$attempt" -lt 6 ] || die "Ubuntu's package list didn't download. Run this again in a few minutes."
sleep 15
done
NEEDRESTART_MODE=l apt-get install -y -q -o DPkg::Lock::Timeout=600 "${MISSING[@]}"
else
note "Already installed."
fi
ARCH=$(dpkg --print-architecture)
JAVA=$(find "/usr/lib/jvm/java-$JAVA_VERSION-openjdk-$ARCH/" -path '*/bin/java' 2>/dev/null | head -n 1)
[ -x "$JAVA" ] || die "I installed $JAVA_PACKAGE but can't find its java program."

# ---------------- Swap ----------------

# The game takes most of the memory and keeps it. If the rest ever runs out,
# swap lets Linux move what nobody is using to the disk, where it would
# otherwise have to end a program. The server runs without it too, so
# nothing in here stops the setup.
SWAP_FILE=/minecraft.swap
make_swap() {
local free_mb
if ! grep -q "^$SWAP_FILE " /proc/swaps 2>/dev/null; then
if [ ! -e "$SWAP_FILE" ]; then
free_mb=$(df -Pm / | awk 'NR == 2 {print $4}')
if [ "${free_mb:-0}" -lt 6144 ]; then
note "Left out, because the disk has less than 6 GB free."
return
fi
# Only root may read it, since it holds pieces of memory. It gets its real
# name when it's complete.
rm -f "$SWAP_FILE.new"
if ! (umask 077 && fallocate -l 2G "$SWAP_FILE.new" && mkswap "$SWAP_FILE.new" && mv "$SWAP_FILE.new" "$SWAP_FILE") >/dev/null 2>&1; then
rm -f "$SWAP_FILE.new"
note "Left out, because this disk can't hold a swap file."
return
fi
fi
if ! swapon "$SWAP_FILE" 2>/dev/null; then
# An earlier run may have added the file to fstab.
sed -i "\|^$SWAP_FILE[[:space:]]|d" /etc/fstab
rm -f "$SWAP_FILE"
note "Left out, because this system can't use a swap file."
return
fi
fi
# nofail lets the machine start without the file.
if ! grep -q "^$SWAP_FILE[[:space:]]" /etc/fstab 2>/dev/null; then
[ -z "$(tail -c 1 /etc/fstab 2>/dev/null)" ] || echo >> /etc/fstab
echo "$SWAP_FILE none swap sw,nofail 0 0" >> /etc/fstab
fi
# A low number keeps the game itself in memory for as long as possible.
echo "vm.swappiness = 10" > /etc/sysctl.d/60-minecraft-swap.conf
sysctl -q -p /etc/sysctl.d/60-minecraft-swap.conf 2>/dev/null || true
note "2 GB in $SWAP_FILE"
}
say "Checking for swap, which helps when memory runs short"
if awk -v ours="$SWAP_FILE" 'NR > 1 && $1 != ours {found = 1} END {exit !found}' /proc/swaps 2>/dev/null; then
note "This machine already has some."
else
make_swap || note "That didn't work. The server runs without it."
fi

# ---------------- User and folders ----------------

say "Preparing the minecraft user and folders"
if ! id "$MC_USER" >/dev/null 2>&1; then
getent group "$MC_USER" >/dev/null || groupadd --system "$MC_USER"
useradd --system --gid "$MC_USER" --create-home --home-dir "$HOME_DIR" --shell /usr/sbin/nologin "$MC_USER"
fi
install -d -o "$MC_USER" -g "$MC_USER" -m 2775 "$HOME_DIR"
# The game's user can put a link in place of anything in there, and root would
# follow it anywhere on this machine. So root only hands over what's there,
# which follows no links, and everything else is done as that user.
as_game() { (cd / && runuser -u "$MC_USER" -- "$@"); }
no_link() { [ ! -L "$1" ] || die "$1 is a link to another place, and I don't follow those. Look at what put it there, then move it away and run this again."; }
# Writes stdin to a file of the game's.
game_file() {
no_link "$1"
as_game sh -c 'umask 002; cat > "$1"' - "$1" || die "I couldn't write $1."
}
no_link "$SERVER_DIR"
[ ! -e "$SERVER_DIR" ] || chown -R -h "$MC_USER:$MC_USER" "$SERVER_DIR"
for folder in "$SERVER_DIR" "$SERVER_DIR/mods"; do
no_link "$folder"
as_game install -d -m 2775 "$folder" || die "$folder should be a folder, and it isn't one."
done
install -d -o root -g "$MC_USER" -m 0750 "$BACKUP_DIR"
install -d -o root -g root -m 0755 "$CONF_DIR" "$LIB_DIR"

# Your own login joins the group, so you can copy files to the mods
# folder. Mods never run with your login's rights.
LOGIN_USER=${SUDO_USER:-}
if [ -n "$LOGIN_USER" ] && [ "$LOGIN_USER" != root ]; then
if ! id -nG "$LOGIN_USER" | tr ' ' '\n' | grep -qx "$MC_USER"; then
usermod -aG "$MC_USER" "$LOGIN_USER"
note "$LOGIN_USER can now change the server's files, from the next login on."
fi
fi

# ---------------- The minecraft command ----------------

say "Installing the minecraft command and the service"

install_file 0755 /usr/local/bin/minecraft <<'COMMAND'
#!/usr/bin/env bash
# Controls the Minecraft server. Run "minecraft help" for the commands.
set -euo pipefail

CONF=/etc/minecraft/server.conf
MC_USER=minecraft
SERVER_DIR=/opt/minecraft/server
BACKUP_DIR=/opt/backups
LOG=$SERVER_DIR/logs/latest.log
PANE='=minecraft:=server'
SOCKET=/run/minecraft/tmux.sock

usage() {
cat <<'HELP'
minecraft status [--json]   Say whether the server is running
minecraft start             Start the server
minecraft stop              Save the world and stop until you start it again
minecraft restart           Save the world, stop and start again
minecraft send COMMAND      Type a command into the server's console
minecraft console           Open the live console. Leave with Ctrl+B, then D
minecraft logs [-f]         Show the latest log lines. -f keeps following
minecraft backup            Back up now, while people keep playing
minecraft backups           List the backups
minecraft restore FILE      Go back to a backup. Backs up the current state first
minecraft mods              List the mods and say which are client-only
HELP
}

die() { echo "minecraft: $*" >&2; exit 1; }

case ${1:-help} in
help | -h | --help) usage; exit 0 ;;
esac

[ "$(id -u)" -eq 0 ] || exec sudo -- "$0" "$@"
[ -r "$CONF" ] || die "the server isn't set up yet. Run setup.sh first."

setting() { sed -n "s/^$1=//p" "$CONF" | tr -d '"' | tail -n 1; }

as_server() {
runuser -u "$MC_USER" -- env -i HOME=/opt/minecraft PATH=/usr/bin:/bin LANG=C.UTF-8 TERM="${TERM:-xterm-256color}" "$@"
}

java_pid() { pgrep -u "$MC_USER" -x java | head -n 1 || true; }

eula_accepted() { /usr/local/lib/minecraft/check-eula; }

# Prints running, starting, stopping, restarting, failed or stopped.
state() {
local sub pid
sub=$(systemctl show -p SubState --value minecraft.service)
pid=$(java_pid)
case $sub in
running) if [ -n "$pid" ] && [ -e /run/minecraft/ready ]; then echo running; else echo starting; fi ;;
start*) echo starting ;;
stop* | final*) echo stopping ;;
auto-restart*) echo restarting ;;
failed) echo failed ;;
*) echo stopped ;;
esac
}

# Types one line into the console. If someone left the console scrolled
# up, tmux would swallow the keys, so leave that mode first. Ctrl+U clears
# anything half typed.
type_line() {
if [ "$(as_server tmux -S "$SOCKET" display-message -p -t "$PANE" '#{pane_in_mode}')" != 0 ]; then
as_server tmux -S "$SOCKET" send-keys -t "$PANE" -X cancel
fi
as_server tmux -S "$SOCKET" send-keys -t "$PANE" C-u
as_server tmux -S "$SOCKET" send-keys -t "$PANE" -l -- "$1"
as_server tmux -S "$SOCKET" send-keys -t "$PANE" Enter
}

show_status() {
local state pid since="" memory=0 accepted=false newest
state=$(state)
pid=$(java_pid)
if [ -n "$pid" ]; then
since=$(date -u -d "@$(($(date +%s) - $(ps -o etimes= -p "$pid")))" +%FT%TZ)
memory=$(($(ps -o rss= -p "$pid") / 1024))
fi
if eula_accepted; then accepted=true; fi
newest=$(find "$BACKUP_DIR" -name '*.tar.gz' -printf '%T@ %f\n' | sort -n | tail -n 1 | cut -d ' ' -f 2-)
if [ "${1:-}" = --json ]; then
python3 -I - "$state" "${pid:-0}" "$since" "$memory" "$accepted" "$newest" \
"$(setting MC_VERSION)" "$(setting LOADER_VERSION)" "$(setting JAVA_VERSION)" "$(setting MEMORY_MB)" <<'PYTHON'
import json, sys
a = sys.argv[1:]
print(json.dumps({
"state": a[0],
"pid": int(a[1]) or None,
"since": a[2] or None,
"memory_used_mb": int(a[3]),
"memory_limit_mb": int(a[9]),
"eula_accepted": a[4] == "true",
"newest_backup": a[5] or None,
"minecraft_version": a[6],
"loader_version": a[7],
"java_version": a[8],
}))
PYTHON
return
fi
echo "Server:        $state${since:+, since $since}"
echo "Minecraft:     $(setting MC_VERSION) with Fabric Loader $(setting LOADER_VERSION)"
echo "Memory:        $memory MB used, $(setting MEMORY_MB) MB for the game"
echo "Newest backup: ${newest:-none yet}"
$accepted || echo "The EULA isn't accepted yet, so the server can't start."
}

start_server() {
eula_accepted || die "accept Minecraft's EULA first: set eula=true in $SERVER_DIR/eula.txt"
systemctl start minecraft.service
echo "Starting."
}

send_command() {
[ "$#" -gt 0 ] || die "add the command to send, such as: minecraft send say hello"
local line="$*"
[[ $line != *[[:cntrl:]]* ]] || die "the command must be one plain line."
[ "$(state)" = running ] || die "the server isn't running yet (it is $(state))."
type_line "$line"
}

# Waits for a line that the server itself logged after byte $1 of the log.
# At midnight the log starts over, so a shorter file is read from its top.
wait_for_log() {
local from=$1 pattern=$2 seconds=$3 size
while [ "$seconds" -gt 0 ]; do
[ -n "$(java_pid)" ] || return 1
size=$(stat -c %s "$LOG" 2>/dev/null || echo 0)
[ "$size" -ge "$from" ] || from=0
if tail -c "+$((from + 1))" "$LOG" 2>/dev/null | grep -Ec -- "$pattern" >/dev/null; then return 0; fi
sleep 1
seconds=$((seconds - 1))
done
return 1
}

SAVING_PAUSED=0
PARTIAL=""
end_backup() {
if [ "$SAVING_PAUSED" = 1 ] && [ -n "$(java_pid)" ]; then type_line save-on || true; fi
[ -z "$PARTIAL" ] || rm -f "$PARTIAL"
}

# Pauses saving, writes everything to disk, copies it, then resumes. The
# server keeps running. Each kind of backup is counted by itself.
make_backup() {
local kind=${1:-manual} waited=0 from=0 name status=0 old
[[ $kind =~ ^[a-z-]+$ ]] || die "a backup's kind can only have small letters and dashes."
exec 9> /run/lock/mc-backup.lock
flock -n 9 || die "another backup is still running."
rm -f "$BACKUP_DIR"/.*.partial
[ ! -L "$SERVER_DIR" ] || die "$SERVER_DIR is a link to another place, so there is nothing to back up in it."
trap end_backup EXIT
trap 'exit 1' INT TERM
while [ "$(state)" = starting ] && [ "$waited" -lt 300 ]; do sleep 2; waited=$((waited + 2)); done
if [ "$(state)" = running ]; then
from=$(stat -c %s "$LOG" 2>/dev/null || echo 0)
SAVING_PAUSED=1
type_line save-off
type_line "save-all flush"
if ! wait_for_log "$from" '\](: | \([^)]*\):? )Saved the game' 300; then
echo "Warning: the server didn't confirm its save, so this copy may miss the last few minutes." >&2
fi
fi
name=$kind-$(date +%F_%H%M%S).tar.gz
PARTIAL=$BACKUP_DIR/.$name.partial
tar -C /opt/minecraft --exclude=server/logs --exclude=server/libraries --exclude=server/versions \
--exclude=server/.fabric --exclude=server/crash-reports --warning=no-file-changed -czf "$PARTIAL" server || status=$?
# tar answers 1 when a file changed while it was read, which is fine here.
[ "$status" -le 1 ] || die "the backup failed. Check the free space with: df -h $BACKUP_DIR"
chown root:"$MC_USER" "$PARTIAL"
chmod 0640 "$PARTIAL"
mv "$PARTIAL" "$BACKUP_DIR/$name"
PARTIAL=""
find "$BACKUP_DIR" -maxdepth 1 -name "$kind-[0-9]*.tar.gz" | sort -r | tail -n "+$(($(setting KEEP_BACKUPS) + 1))" |
while IFS= read -r old; do rm -f -- "$old"; done
echo "Saved $BACKUP_DIR/$name ($(du -h "$BACKUP_DIR/$name" | cut -f 1))"
}

# Goes back to one of the backups. The new files are unpacked in full
# before the current ones are replaced, so a damaged backup changes nothing.
# The game's user does all of it, because that user could put links in the way.
restore_backup() {
[ "$#" -eq 1 ] || die "name one backup from: minecraft backups"
local name=$1 file=$BACKUP_DIR/$1 was_on=no work part from
[[ $name =~ ^[a-z-]+-[0-9_-]+\.tar\.gz$ ]] && [ -f "$file" ] || die "there is no backup called $name."
[ "$(state)" = stopped ] || was_on=yes
make_backup before-restore
cd /
work=$(as_server mktemp -d /opt/minecraft/.restore-XXXXXX)
if ! as_server tar -C "$work" --delay-directory-restore -xzf - < "$file" || [ -L "$work/server" ] || [ ! -d "$work/server" ]; then
as_server rm -rf -- "$work"
die "that backup is damaged, so nothing was changed."
fi
systemctl stop minecraft.service
/usr/local/lib/minecraft/fix-permissions
# Backups leave out what Fabric can download again and the logs. Keep those.
for part in .fabric libraries versions logs; do
[ ! -e "$SERVER_DIR/$part" ] || [ -e "$work/server/$part" ] || as_server mv -T "$SERVER_DIR/$part" "$work/server/$part"
done
as_server mv -T "$SERVER_DIR" "$work/replaced"
as_server mv -T "$work/server" "$SERVER_DIR"
# The settings came back too. What the dashboard still kept for the next start
# belongs to the ones that are gone.
as_server rm -f -- /opt/minecraft/.mcdash/pending.json
as_server rm -rf -- "$work"
/usr/local/lib/minecraft/fix-permissions
echo "Restored $name"
from=$(as_server cat "$SERVER_DIR/.minecraft-version" 2>/dev/null || true)
[[ $from =~ ^[A-Za-z0-9._-]+$ ]] || from=""
if [ -n "$from" ] && [ "$from" != "$(setting MC_VERSION)" ]; then
echo "This backup is from Minecraft $from, so the server stays off until you run:"
echo "sudo MC_VERSION=$from ALLOW_OLDER=yes bash setup.sh"
return
fi
if [ "$was_on" = yes ]; then start_server; fi
}

list_mods() {
python3 -I - "$SERVER_DIR/mods" <<'PYTHON'
import json, pathlib, sys, zipfile
jars = sorted(pathlib.Path(sys.argv[1]).glob("*.jar"))
if not jars:
    print("No mods yet.")
for jar in jars:
    try:
        with zipfile.ZipFile(jar) as z:
            info = json.loads(z.read("fabric.mod.json").decode("utf-8-sig"), strict=False)
        side = {"client": "CLIENT-ONLY, leave it off the server", "server": "server-only"}.get(info.get("environment", "*"), "ok")
        print(f"{side}: {jar.name} ({info.get('id')} {info.get('version')})")
    except KeyError:
        print(f"NOT A FABRIC MOD: {jar.name}")
    except (ValueError, zipfile.BadZipFile):
        print(f"UNREADABLE, copy it again: {jar.name}")
PYTHON
}

command=$1
shift
case $command in
status) show_status "$@" ;;
start) start_server ;;
stop) systemctl stop minecraft.service; echo "Stopped. It stays off until you start it or the machine reboots." ;;
restart)
eula_accepted || die "accept Minecraft's EULA first: set eula=true in $SERVER_DIR/eula.txt"
systemctl restart minecraft.service
echo "Restarting."
;;
send) send_command "$@" ;;
console)
as_server tmux -S "$SOCKET" has-session -t =minecraft 2>/dev/null || die "the server isn't running, so there is no console."
as_server tmux -S "$SOCKET" attach-session -t =minecraft
;;
logs) if [ "${1:-}" = -f ]; then tail -n 50 -F "$LOG"; else tail -n 100 "$LOG"; fi ;;
backup) make_backup "$@" ;;
backups) find "$BACKUP_DIR" -maxdepth 1 -name '*.tar.gz' -printf '%f  %k KB\n' | sort ;;
restore) restore_backup "$@" ;;
mods) list_mods ;;
*) usage >&2; exit 2 ;;
esac
COMMAND

install_file 0755 "$LIB_DIR/check-eula" <<'EULA'
#!/bin/sh
grep -Eqi '^[[:space:]]*eula[[:space:]]*=[[:space:]]*true' /opt/minecraft/server/eula.txt 2>/dev/null
EULA

# Files you upload belong to your own login. This hands them to the
# server before each start. The game can leave links in there, and chmod as
# root would follow the first one, so only chown runs as root: with -h it
# follows none.
install_file 0755 "$LIB_DIR/fix-permissions" <<'PERMISSIONS'
#!/bin/sh
set -e
if [ -L /opt/minecraft/server ]; then
echo "/opt/minecraft/server is a link to another place, so the server stays off. Look at what put it there." >&2
exit 1
fi
chown -R -h minecraft:minecraft /opt/minecraft/server
cd /
# A file that someone uploads at this very moment isn't the game's yet. That's
# no reason to keep the server off.
setpriv --reuid=minecraft --regid=minecraft --init-groups sh -c '
chmod -R u+rwX,g+rwX /opt/minecraft/server
find /opt/minecraft/server -type d ! -perm -2000 -exec chmod g+s {} +' || true
PERMISSIONS

# Runs inside tmux. It never restarts the server itself: when Java ends,
# it closes tmux, and the service, which is the only thing that restarts
# the server, starts everything again.
install_file 0755 "$LIB_DIR/run-server" <<'RUN'
#!/usr/bin/env bash
set -uo pipefail
. /etc/minecraft/server.conf
cd /opt/minecraft/server || exit 1

# In the console, Ctrl+S would freeze the server, Ctrl+Z would pause it and
# Ctrl+D would cut off its commands. Turn all three off.
stty -ixon susp undef eof undef

# Ctrl+C still stops Java cleanly. This script has to outlive it.
trap : INT

# Give each run a log of its own.
mkdir -p logs
if [ -f logs/latest.log ]; then
old=logs/$(date -r logs/latest.log +%F_%H%M%S).log
mv logs/latest.log "$old" && gzip -f "$old"
fi

# Note when the server is ready for players.
(
trap '' INT
until grep -Eqs '\](: | \([^)]*\):? )Done \(' logs/latest.log; do sleep 1; done
touch /run/minecraft/ready
) &
watcher=$!

# shellcheck disable=SC2086
"$JAVA" -Xms"${START_MB}M" -Xmx"${MEMORY_MB}M" $JAVA_FLAGS -jar fabric-server-launch.jar nogui
code=$?
kill "$watcher" 2>/dev/null
logger -t minecraft "The server ended with exit code $code."
tmux kill-server
RUN

# Asks the server to save and stop, then waits for it.
install_file 0755 "$LIB_DIR/stop-server" <<'STOP'
#!/usr/bin/env bash
pane='=minecraft:=server'
tmux() { command tmux -S /run/minecraft/tmux.sock "$@"; }
running() { pgrep -u minecraft -x java >/dev/null; }
running || exit 0
# With no tmux session, Java has already been told to stop.
if tmux has-session -t =minecraft 2>/dev/null; then
[ "$(tmux display-message -p -t "$pane" '#{pane_in_mode}')" = 0 ] || tmux send-keys -t "$pane" -X cancel
tmux send-keys -t "$pane" C-u
tmux send-keys -t "$pane" -l stop
tmux send-keys -t "$pane" Enter
fi
for _ in $(seq 150); do
running || exit 0
sleep 1
done
echo "The server didn't stop within 150 seconds, so it gets a stop signal now." >&2
STOP

# The console session has only the keys that are safe here: leave and
# scroll. No key can close the window or open another one. The minecraft
# user has no login shell, so tmux is told which shell to use.
install_file 0644 "$LIB_DIR/tmux.conf" <<'TMUX'
set -g default-shell /bin/sh
set -g default-terminal "tmux-256color"
set -g history-limit 10000
set -g mouse on
set -g status-left "Minecraft server  "
set -g status-right "Leave: Ctrl+B, then D"
set -g status-right-length 40
unbind -a
unbind -a -T root
bind d detach-client
bind [ copy-mode
bind PPage copy-mode -u
bind -n WheelUpPane if-shell -F "#{pane_in_mode}" "send-keys -M" "copy-mode -e"
TMUX

# Google's and Oracle's machines answer at this address with details and
# keys of their own, for any program that asks. The game and its mods have no
# use for those, so the service can't reach it. This is only a second lock: a
# mod that sets out to break in could get around it. What counts is that a
# Google machine has no service account, so there are no keys. Some systems
# also look up names at this address, and then the server needs it.
KEYS_ADDRESS="169.254.169.254 fd20:ce::254"
if grep -Eqs '^[[:space:]]*nameserver[[:space:]]+(169\.254\.169\.254|fd20:ce::254)' /etc/resolv.conf; then
KEYS_ADDRESS=""
fi

# When memory runs out, Linux ends the program with the highest score, which
# would be the game, since it uses the most. OOMScoreAdjust takes a lot off
# its score, so that another big program goes first.
install_file 0644 /etc/systemd/system/minecraft.service <<UNIT
[Unit]
Description=Minecraft server in tmux
Wants=network-online.target
After=network-online.target
StartLimitIntervalSec=0

[Service]
Type=forking
User=$MC_USER
Group=$MC_USER
UMask=0002
WorkingDirectory=$SERVER_DIR
RuntimeDirectory=minecraft
Environment=LANG=C.UTF-8
ExecCondition=$LIB_DIR/check-eula
ExecStartPre=+$LIB_DIR/fix-permissions
ExecStart=/usr/bin/tmux -S /run/minecraft/tmux.sock -f $LIB_DIR/tmux.conf new-session -d -s minecraft -n server -x 200 -y 50 $LIB_DIR/run-server
ExecStop=$LIB_DIR/stop-server
TimeoutStartSec=300
TimeoutStopSec=180
Restart=always
RestartSec=10
OOMPolicy=continue
OOMScoreAdjust=-500
NoNewPrivileges=yes
IPAddressDeny=$KEYS_ADDRESS

[Install]
WantedBy=multi-user.target
UNIT

install_file 0644 /etc/systemd/system/mc-backup.service <<'UNIT'
[Unit]
Description=Nightly Minecraft backup

[Service]
Type=oneshot
ExecStart=/usr/local/bin/minecraft backup nightly
Nice=10
IOSchedulingClass=idle
UNIT

install_file 0644 /etc/systemd/system/mc-backup.timer <<UNIT
[Unit]
Description=Nightly Minecraft backup

[Timer]
OnCalendar=*-*-* $BACKUP_TIME:00 $TIME_ZONE
Persistent=true

[Install]
WantedBy=timers.target
UNIT

# Ubuntu restarts services after some automatic updates. Leave this one
# alone, so nobody is thrown out of the game for it.
if [ -d /etc/needrestart/conf.d ]; then
install_file 0644 /etc/needrestart/conf.d/minecraft.conf <<'RESTART'
$nrconf{override_rc}{qr(^minecraft\.service$)} = 0;
RESTART
fi

# ---------------- Fabric ----------------

say "Checking Fabric for Minecraft $MC_VERSION"
OLD_LOADER=$(installed LOADER_VERSION)
OLD_INSTALLER=$(installed INSTALLER_VERSION)
if [ "$MC_VERSION" = "$OLD_MC_VERSION" ]; then
[ "$LOADER_VERSION" != latest ] || LOADER_VERSION=${OLD_LOADER:-latest}
[ "$INSTALLER_VERSION" != latest ] || INSTALLER_VERSION=${OLD_INSTALLER:-latest}
fi

# Prints the newest stable version in a list from Fabric.
newest_stable() {
python3 -I -c '
import json, sys
items = [i.get("loader", i) for i in json.load(sys.stdin)]
stable = [i["version"] for i in items if i.get("stable")] or [i["version"] for i in items]
print(stable[0] if stable else "")'
}
if [ "$LOADER_VERSION" = latest ]; then
LOADER_VERSION=$(fetch "$FABRIC_META/v2/versions/loader/$MC_VERSION" | newest_stable) || die "I couldn't read Fabric's loader versions."
[ -n "$LOADER_VERSION" ] || die "Fabric has no loader for Minecraft $MC_VERSION. Check the version."
fi
if [ "$INSTALLER_VERSION" = latest ]; then
INSTALLER_VERSION=$(fetch "$FABRIC_META/v2/versions/installer" | newest_stable) || die "I couldn't read Fabric's installer versions."
[ -n "$INSTALLER_VERSION" ] || die "Fabric listed no installer version."
fi
note "Fabric Loader $LOADER_VERSION, installer $INSTALLER_VERSION"

# The pack's mods are downloaded and checked before Fabric changes. If one of
# them fails, the server still has the Fabric and the mods that fit together.
if [ -n "$PACK" ]; then
MISSING_MODS=$(pack_tool missing) || die "I couldn't compare the pack with the mods folder."
# The folder is beside $HOME_DIR and not in it. Mods can change what's in
# there, so a bad one could put links in the way of these downloads. A run
# that was cut off can leave such a folder behind, so old ones go first.
rm -rf -- "$HOME_DIR".pack-*
PACK_DIR=$(mktemp -d "$HOME_DIR.pack-XXXXXX")
if [ -n "$MISSING_MODS" ]; then
note "Downloading the pack's mods: $(grep -c . <<< "$MISSING_MODS")"
while IFS=$'\t' read -r name address; do
fetch --globoff --proto '=https' --max-redirs 0 -o "$PACK_DIR/$name" "$address" ||
die "$name didn't download, so I left the mods and Fabric as they were. Run this again."
done <<< "$MISSING_MODS"
pack_tool check || die "a mod arrived wrong, so I left the mods and Fabric as they were. Run this again."
fi
fi

if [ ! -s "$SERVER_DIR/$JAR" ] || [ "$MC_VERSION/$LOADER_VERSION/$INSTALLER_VERSION" != "$OLD_MC_VERSION/$OLD_LOADER/$OLD_INSTALLER" ]; then
NEW_JAR=$(mktemp)
fetch -o "$NEW_JAR" "$FABRIC_META/v2/versions/loader/$MC_VERSION/$LOADER_VERSION/$INSTALLER_VERSION/server/jar" ||
die "Fabric's server file didn't download."
python3 -I -m zipfile -t "$NEW_JAR" >/dev/null || die "Fabric's server file arrived damaged. Run this again."
if [ -n "$OLD_MC_VERSION" ] && [ "$MC_VERSION" != "$OLD_MC_VERSION" ] && [ -d "$WORLD" ]; then
note "Backing up before the change from Minecraft $OLD_MC_VERSION to $MC_VERSION."
/usr/local/bin/minecraft backup before-update
fi
# A rename leaves the old file open for a server that is still running.
as_game rm -f "$SERVER_DIR/.$JAR.new"
game_file "$SERVER_DIR/.$JAR.new" < "$NEW_JAR"
as_game mv -f -T "$SERVER_DIR/.$JAR.new" "$SERVER_DIR/$JAR" || die "I couldn't put Fabric's server file in place."
rm -f "$NEW_JAR"
CHANGED=1
note "Installed the Fabric server."
else
note "Already installed."
fi

if [ -n "$PACK" ]; then
say "Putting the pack's mods in place"
MOVED=$(pack_tool place) || die "not every mod is in its place yet. Run this again before you restart the server."
if [ -n "$MOVED" ]; then
CHANGED=1
while IFS= read -r line; do note "$line"; done <<< "$MOVED"
else
note "They are all there already."
fi
fi

# On a server of its own, Java takes the memory at once and keeps it. Oracle
# can take back a free server that looks idle, and memory in use counts
# against that.
#
# G1 cleans up memory mostly while the game goes on. On a machine whose two
# processors share one core, Java would choose Serial by itself, which stops
# the whole game each time it cleans. Every Java from 8 on knows both flags.
# Java doesn't start with a flag that it doesn't know, so add none lightly.
JAVA_FLAGS="-XX:+UseG1GC -XX:+AlwaysPreTouch"
install_file 0644 "$CONF" <<SETTINGS
# Written by setup.sh. Change the settings there and run it again.
MC_VERSION="$MC_VERSION"
LOADER_VERSION="$LOADER_VERSION"
INSTALLER_VERSION="$INSTALLER_VERSION"
JAVA_VERSION="$JAVA_VERSION"
JAVA="$JAVA"
JAVA_FLAGS="$JAVA_FLAGS"
START_MB="$MEMORY_MB"
MEMORY_MB="$MEMORY_MB"
KEEP_BACKUPS="$KEEP_BACKUPS"
BACKUP_TIME="$BACKUP_TIME"
TIME_ZONE="$TIME_ZONE"
SETTINGS

# ---------------- First settings ----------------

if [ ! -e "$SERVER_DIR/server.properties" ]; then
# Properties files write other letters as \u and four digits.
escaped() {
python3 -Ic 'import sys; print("".join(c if " " <= c <= "~" and c != "\\" else "".join(f"\\u{b:04x}" for b in memoryview(c.encode("utf-16-le")).cast("H")) for c in sys.argv[1]))' "$1"
}
MOTD=$(escaped "$SERVER_NAME")
LEVEL_SEED=$(escaped "$SEED")
game_file "$SERVER_DIR/server.properties" <<PROPERTIES
max-players=$MAX_PLAYERS
white-list=true
enforce-whitelist=true
level-seed=$LEVEL_SEED
${MOTD:+motd=$MOTD}
PROPERTIES
note "Only players on the whitelist can join."
elif [ -n "$SEED" ]; then
note "SEED wasn't used, because server.properties was here already."
fi
if [ ! -e "$SERVER_DIR/eula.txt" ]; then
game_file "$SERVER_DIR/eula.txt" <<'EULA'
# Read Minecraft's EULA at https://aka.ms/MinecraftEULA
# If you agree to it, change false to true on the next line.
eula=false
EULA
fi
game_file "$SERVER_DIR/.minecraft-version" <<< "$MC_VERSION"
"$LIB_DIR/fix-permissions"

# ---------------- Firewall ----------------

say "Opening the server's ports in Ubuntu's firewall"
if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q '^Status: active'; then
for port in $OPEN_PORTS; do ufw allow "$port" >/dev/null; done
note "Opened in ufw: $OPEN_PORTS"
elif command -v iptables >/dev/null && iptables -S INPUT 2>/dev/null | grep -Eq '^-P INPUT DROP|-j (REJECT|DROP)'; then
for port in $OPEN_PORTS; do
rule=(-p "${port#*/}" --dport "${port%/*}" -j ACCEPT)
iptables -C INPUT "${rule[@]}" 2>/dev/null || iptables -I INPUT "${rule[@]}"
done
if command -v netfilter-persistent >/dev/null; then
netfilter-persistent save >/dev/null 2>&1
note "Opened and saved: $OPEN_PORTS"
elif [ -f /etc/iptables/rules.v4 ]; then
iptables-save > /etc/iptables/rules.v4
note "Opened and saved: $OPEN_PORTS"
else
note "Opened until the next reboot: $OPEN_PORTS. Install iptables-persistent to keep it."
fi
else
note "Ubuntu's firewall isn't blocking anything, so there is nothing to open."
fi

# ---------------- Google's keys ----------------

# Asks a Google machine which service accounts it has. Fails anywhere else.
ASK_GOOGLE=(curl -fs --noproxy '*' -m 3 -H 'Metadata-Flavor: Google' http://169.254.169.254/computeMetadata/v1/instance/service-accounts/)
if ACCOUNTS=$("${ASK_GOOGLE[@]}"); then
say "Keeping mods away from this Google machine's keys"
# curl answers 7 or 28 when it couldn't get through.
BLOCKED=0
systemd-run --quiet --wait --collect -p User="$MC_USER" -p IPAddressDeny="$KEYS_ADDRESS" "${ASK_GOOGLE[@]}" >/dev/null 2>&1 || BLOCKED=$?
case $BLOCKED in
7 | 28) note "The server is blocked from asking for them." ;;
*) note "I couldn't block them on this system, so the next line matters more." ;;
esac
if [ -n "$ACCOUNTS" ]; then
note "The machine still has a service account, which it doesn't need. Take it"
note "off before you add mods. GOOGLE-CLOUD.md says how."
else
note "The machine has no service account, so there are no keys to take."
fi
fi

# ---------------- Start ----------------

systemctl daemon-reload
systemctl enable --quiet minecraft.service
systemctl enable --quiet --now mc-backup.timer
[ "$CHANGED" = 0 ] || systemctl restart mc-backup.timer

# Making the map ahead is best done before anyone plays in a new world.
map_ahead() {
[ -e "$WORLD/level.dat" ] || ! compgen -G "$SERVER_DIR/mods/[Cc]hunky*.jar" >/dev/null || cat <<NEXT
$1When it says running, let Chunky make the map ahead, before friends play.
   This is recommended, and keeps the machine busy until it's done:
   minecraft send chunky radius 3000
   minecraft send chunky start
NEXT
}

if ! "$LIB_DIR/check-eula"; then
cat <<'NEXT'

One step is yours before the server can start.

1. Read Minecraft's EULA: https://aka.ms/MinecraftEULA
2. If you agree, open the file:  sudo nano /opt/minecraft/server/eula.txt
   Change eula=false to eula=true, then press Ctrl+O, Enter and Ctrl+X.
3. Start the server:  minecraft start
   See how it is doing:  minecraft status
NEXT
map_ahead "4. "
exit 3
fi

if systemctl is-active --quiet minecraft.service; then
if [ "$CHANGED" = 1 ]; then
say "Done. The server is still running the old setup. Use the new one with: minecraft restart"
else
say "Done. Nothing changed, and the server is still running."
fi
else
ADVICE=$(map_ahead "   ")
systemctl start minecraft.service
say "Done. The server is starting. See how it is doing with: minecraft status"
[ -z "$ADVICE" ] || echo "$ADVICE"
fi
