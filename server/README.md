# The server

`setup.sh` turns a machine with Ubuntu 24.04 into a Fabric server: Java, Fabric, the mods, a whitelist, a `minecraft` command and a backup every night. It is safe to run again.

- **On Google Cloud:** [HANDOFF.md](../HANDOFF.md) has every step in order, and [GOOGLE-CLOUD.md](GOOGLE-CLOUD.md) has the details.
- **Anywhere else:** see [On another machine](#on-another-machine).

An Ubuntu service called `minecraft` starts the server inside tmux. The service is the only thing that restarts it. tmux only holds the live console.

## Commands

They work from any folder, and ask for `sudo` by themselves.

| Command | What it does |
| --- | --- |
| `minecraft status` | Says whether the server is running, with its version, memory and newest backup |
| `minecraft start` | Starts it |
| `minecraft stop` | Saves the world and stops it, until you start it or the machine reboots |
| `minecraft restart` | Saves, stops and starts it, for example after changing mods |
| `minecraft send say hello` | Types a command into the server's console |
| `minecraft console` | Opens the live console. Leave with Ctrl+B, then D |
| `minecraft logs` | Shows the latest 100 log lines. Add `-f` to keep following |
| `minecraft backup` | Backs up now, while people keep playing |
| `minecraft backups` | Lists the backups |
| `minecraft restore FILE` | Backs up the current state, then goes back to that backup |
| `minecraft mods` | Lists the mods and says which are client-only |

Typing `stop` in the console, or pressing Ctrl+C there, only restarts the server. To keep it off, use `minecraft stop`.

## Settings for setup.sh

Put them between `sudo` and `bash`, as in `sudo TIME_ZONE=Europe/Paris bash setup.sh`. It remembers the versions and the backup time for the next run.

| Setting | What it does |
| --- | --- |
| `PACK` | The mod list, `installer/pack/modrinth.index.json`. It brings its own Minecraft and Fabric versions |
| `SERVER_NAME` | The line under the server in Minecraft's list. Only the first run uses it |
| `MAX_PLAYERS` | How many can play at once, 5 if you leave it out. Only the first run uses it |
| `SEED` | The seed of the first world, up to 100 characters on one line. Only the first run uses it |
| `TIME_ZONE`, `BACKUP_TIME` | When the nightly backup runs, `04:00` in UTC if you leave them out |
| `MEMORY_MB` | Memory for Minecraft. Without it, each run works it out from the machine |
| `MC_VERSION`, `LOADER_VERSION` | The versions, when you don't use `PACK` |

**It asks for a seed** when you run it in a terminal yourself, there's no world yet and you left `SEED` out. Type one, or press Enter for a random one. Run by a program, it never asks and takes a random one. For another seed later, use [**Regenerate**](../dashboard/README.md#worlds-and-seeds) on the dashboard.

The rest are at the top of the script. It ends with exit code 0 when it's done, **3 when the EULA is still to be accepted**, and anything else when it failed.

## On another machine

Any machine with Ubuntu 24.04 works, Intel or Arm, with 6 GB of memory or more: a rented server, a cloud, or a computer at home. You need its public address and a login that may use `sudo`.

1. **Open the ports** where the machine lives: TCP `25565` for the game, UDP `24454` for voice chat mods, and TCP `8443` for the dashboard. The script opens Ubuntu's own firewall, but it can't change your provider's or your router's.
2. **Get the files and install.** On the machine:

   ```
   git clone https://github.com/OWNER/REPO freemc
   sudo SERVER_NAME="Our Server" TIME_ZONE=Europe/Paris PACK=freemc/installer/pack/modrinth.index.json bash freemc/server/setup.sh
   ```

   It asks for the seed of the world. Press Enter for a random one.

3. **Accept the EULA yourself.** Read https://aka.ms/MinecraftEULA. If you agree, change `eula=false` to `eula=true`:

   ```
   sudo nano /opt/minecraft/server/eula.txt
   ```

4. **Install the dashboard's helper.** It asks for a password and the machine's public address, then shows the secret line for Vercel. A person has to do this step:

   ```
   sudo bash freemc/dashboard/deploy/install.sh
   ```

5. **Start it,** and wait until it says `running`. Then let yourself in:

   ```
   minecraft start
   minecraft status
   minecraft send whitelist add PLAYER_NAME
   minecraft send op PLAYER_NAME
   ```

6. **Make the map ahead,** before friends play. Chunky works the machine hard until it's done:

   ```
   minecraft send chunky radius 3000
   minecraft send chunky start
   ```

   [The Google guide](GOOGLE-CLOUD.md#a-seed-and-the-map-ahead) has the rest of its commands.

Then go on with [step 4 of the handoff](../HANDOFF.md#step-4-put-the-friends-page-online).

## Backups

One runs every night. It pauses saving, waits for Minecraft to write everything to disk, copies the files and resumes. Nobody is disconnected. The newest 7 of each kind are kept.

`minecraft restore FILE` puts the world, the mods and the settings back as they were. The backups are on the same machine as the server, so copy one to your own computer now and then.

## Changing versions

The dashboard's Mods page is the usual way. By hand, run the script with a new mod list, then restart:

```
git -C freemc pull
sudo PACK=freemc/installer/pack/modrinth.index.json bash freemc/server/setup.sh
minecraft restart
```

It takes out the mods that came from the list before and aren't in the new one, and leaves the ones that you added by hand. After updates in the dashboard it can leave two versions of one mod, so look for doubles with `minecraft mods` and remove the older one.

When the Minecraft version changes, it backs up the world first. It refuses to go to an older version, because Minecraft can't open a world that a newer one has saved.

## Where things are

| What | Where |
| --- | --- |
| Server files | `/opt/minecraft/server` |
| Mods, world, settings | `mods`, `world` and `server.properties` in there |
| Live log | `/opt/minecraft/server/logs/latest.log` |
| Backups | `/opt/backups` |
| Installed versions | `/etc/minecraft/server.conf` |
| Which mods came from the mod list | `/etc/minecraft/pack-mods` |
| Services | `minecraft.service` runs the server, and `mc-backup.timer` starts the backup |
| Starts, stops and crashes | `sudo journalctl -u minecraft` and `sudo journalctl -t minecraft` |

If the `minecraft` command itself is broken:

```
sudo systemctl status minecraft
sudo -u minecraft tmux -S /run/minecraft/tmux.sock attach
```

## For programs

The dashboard's helper uses the same commands, and yours can too. They answer with exit code 0 when they worked, and otherwise with a reason on the error output. `minecraft status --json` prints one line:

```
{"state": "running", "pid": 5979, "since": "2026-01-25T00:20:04Z", "memory_used_mb": 1583, "memory_limit_mb": 8192, "eula_accepted": true, "newest_backup": "nightly-2026-01-25_040000.tar.gz", "minecraft_version": "26.4.1", "loader_version": "0.20.1", "java_version": "25"}
```

- **state** is `running`, `starting`, `stopping`, `restarting`, `stopped` or `failed`. `running` means that players can join. `restarting` means that it ended by itself and comes back within 10 seconds.
- **pid**, **since** and **newest_backup** can be `null`. `since` is in UTC.
- **send** works only while the state is `running`. The answer appears in the log. Pass the command as arguments, never through a shell string.
- **backup** and **restore** return when they are finished, which can take minutes for a big world. A second backup at the same time is refused.
- **stop** and **restart** return when the server has saved and stopped, after at most about 5 minutes.
- `/run/minecraft/ready` exists once players can join, and the whole folder is gone while the server is stopped.
- Change `server.properties` while the server is stopped, because Minecraft can write its own copy back.
- The game can't reach `169.254.169.254`, where a cloud machine hands out keys of its own.
- `minecraft restore` needs `sudo`, so a helper that runs as `minecraft` can't call it.
