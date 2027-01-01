# The dashboard

A page on Vercel that runs your Minecraft server: on and off, live console, logs, players, mods, worlds, properties, files, backups, and graphs with uptime. **[Try the demo](https://vihaan02.github.io/FreeMC/dashboard/)**, with a made-up server.

[HANDOFF.md](../HANDOFF.md#step-5-connect-the-dashboard) connects it to yours.

## How it fits together

```
your browser  ->  page on Vercel  ->  helper on the server  ->  Minecraft
```

- **The page** (`web/`) is static files plus a few small functions that pass requests on. It holds no data. With a key to your repository, it also sends your friends' mod list to GitHub.
- **The helper** (the `.go` files, built into `deploy/bin/`) does the work and records the graphs once a minute for 90 days. It uses about 26 MB of memory. Minecraft runs on its own, so it keeps going if the page or the helper stops.
- **Two locks:** Vercel only shows the page to your own Vercel account, and the helper asks for a password that only it knows.
- **One port, 8443.** The page and the helper check each other's certificate, so the helper refuses anyone else before they can ask it anything. No domain is needed.
- **Players' heads** come straight from Mojang, through `web/api/heads.js`, and only for someone who is signed in. Vercel keeps each for an hour. When there is none, the page draws a pattern from the name.

Until a server is connected, the page shows sample data and says so.

## Settings on Vercel

| Name | What it is | Secret |
| --- | --- | --- |
| `MC_HELPER` | The line that starts with `mcd1.`, which `install.sh` shows once. It has the server's address and the page's certificate | **yes** |
| `GITHUB_PACK_TOKEN` | A GitHub key for only your repository, with **Contents: Read and write**. **Install** needs it to send the mod list to friends | **yes** |
| `PACK_REPO` | Your repository, such as `OWNER/our-server`. Without it, the page asks Vercel which repository it came from, which works only if your project shares that | no |

Redeploy after you change one.

## Mods: add one, and it goes where it belongs

Search on the Mods page, or upload `.jar` files, several at once if you like. The helper reads each jar, asks Modrinth about it and sorts it:

| A mod that | goes to | and your friends |
| --- | --- | --- |
| only the server runs, like spark | the server | don't get it |
| both sides run, like Waystones | the server | get it with the next **Install** |
| only players run, like a minimap | the players-only list, and never the server | get it with the next **Install** |

- **Mods it can't run without** come along by themselves, each to its own place. If one can't be found, nothing is added.
- **It asks first** when another version of the same mod is there, or when Modrinth says a file is for another Minecraft version.
- **Your friends' installers download from Modrinth**, so a mod that isn't there can't reach them. The server still takes one that it can run itself, and the page names it. A players-only one is refused.
- **Your own choice stays.** A mod that your list keeps to the server stays there through updates, even if its author says that players can have it too.
- **Friends keep players-only mods.** If one of them was on the server for a while, because another mod needed it, removing it there puts it back on the players-only list. Remove it from that list to take it away from friends too.
- **A mod that's switched off isn't used.** If a new mod needs it, the page asks you to switch it on first.

Then press **Install**. It restarts the server if its mods changed, and sends the list to GitHub, which makes the next installer in a few minutes. Friends open the installer they already have and press **Update**.

### The mod list

**The list on the server is the real one.** `install.sh` takes it over from `installer/pack` once, the first time it runs. After that, change mods on this page, because the next **Install** would undo a change made on GitHub by hand.

If the page holds back **Install** because the server doesn't know your players-only mods, or if you did change the list on GitHub, take it over again:

```
gcloud compute ssh minecraft --command="git -C freemc pull && sudo bash freemc/dashboard/deploy/install.sh --pack freemc/installer/pack"
```

## Worlds and seeds

The seed decides a world's land, so it has to be there before the world is made. The page asks for it each time, and an empty **Seed** means a random one:

| When | What it makes |
| --- | --- |
| You switch the server on, and it has no world yet | the first world |
| **New world** on the Worlds page | one more, and the server goes over to it |
| **Regenerate** beside the world in use | that world again. Everyone starts over with an empty inventory |

- **Regenerate never deletes the old world.** It gets the name `NAME before 2026-12-26`, with the day you did it, and stays until someone deletes it on the Worlds page. **Use this world** goes back to it.
- **Old worlds make backups bigger.** The nightly backup holds every world in the server's folder, not only the one in use. When you're sure that you don't need one any more, press **Delete** beside it. **Download** saves it as a `.zip` first, if it's under 1 GB.
- **The whitelist, the mods and the settings stay** when the world changes.

### Make the map ahead

Minecraft makes the land when someone gets there for the first time, which is slow work for the server. Chunky, one of the recommended mods, does it ahead of time. Turn it on right when you choose the seed: **Make the map ahead with Chunky** is under it, and 3,000 blocks each way is recommended. If the server is off, that starts it.

- **It works the machine hard until it's done,** so the best moment is before friends play.
- **In the Console,** `chunky progress` says how far it is, and `chunky pause` stops it for now.
- **After a restart it doesn't go on by itself.** Type `chunky continue` in the Console.
- **Without Chunky on the server** there's nothing to choose. Add it on the Mods page first, and press **Install**.

## If it doesn't connect

| What you see | What to do |
| --- | --- |
| Still sample data | `MC_HELPER` isn't there for Production, or the page wasn't redeployed after it was saved |
| "isn't the whole line" | [Make a new line](#a-new-secret-line), and paste it into the same variable |
| "The link in Vercel's settings is an old one" | The same: a new line, then redeploy |
| "Your server can't be reached" | Test the port from your computer: `nc -vz ADDRESS 8443`, or in PowerShell `Test-NetConnection ADDRESS -Port 8443`. If that fails, the firewall rule is missing or the machine is stopped. If it works, look at `sudo journalctl -u mcdash -n 30 --no-pager` on the machine |
| `mcdash` isn't `active` | The same `journalctl` command says why |
| The machine has a new address | [Keep it](../server/GOOGLE-CLOUD.md#keep-the-address), then run `sudo sh -c 'bash /home/*/freemc/dashboard/deploy/install.sh'` on the machine. A person runs it, because it shows a new line |

### A new secret line

A person does this one, in a terminal of their own on the machine:

```
sudo sh -c 'bash /home/*/freemc/dashboard/deploy/install.sh --relink'
```

It ends the old line. Paste the new one into `MC_HELPER` and redeploy. Do this too if the line ever gets out.

## Good to know

- **New password:** `sudo mcdash passwd`, by the person. It signs every browser out.
- **Update the helper:** `git -C freemc pull`, then run `install.sh` again. The password, the secret line and the history stay, and it doesn't ask for them.
- **Get FreeMC's own updates:** your copy doesn't follow this repository by itself. Ask your agent to compare the two and bring over what's new, and keep your `freemc.json` and `installer/pack`.
- **Remove it:** `sudo sh -c 'bash /home/*/freemc/dashboard/deploy/install.sh --remove'`. Minecraft isn't touched. Then delete the firewall rule and `MC_HELPER`.
- **Big files:** uploads go up to 1 GB and downloads up to 500 MB, because Vercel's free plan has a monthly limit on traffic. Copy anything bigger with `gcloud compute scp` or `scp`.
- **After a restart of the machine**, the server and the helper start by themselves.
- **Settings** are in `/etc/mcdash/mcdash.env`. Nothing secret is in there.
- **Installers without GitHub:** `install.sh --installer FOLDER` builds the players' installers on the server itself. The normal setup doesn't need it.

## How it's kept safe

- The helper is two programs. The one on the internet checks passwords and can only start, stop and restart Minecraft, back up and build the installer. It can't open the game's files. The one that can open files runs as the `minecraft` user and isn't reachable from the internet.
- Files, uploads and zips can't lead outside the server's folder.
- On Google, the helper can't ask for the machine's own Google keys.
- Run by a program and not by a person at a window, `install.sh` never asks for the password and never shows the secret line.
- Wrong passwords are slowed down more each time. Sessions end after 7 days without use, and after 30 days at the latest.
- Stopping with players online, removing a mod, making a world again, deleting and restoring all ask first.
- **A mod can do whatever the `minecraft` user can**, so only add mods you trust.

## Working on it

- **The page** (`web/`): `npm install && npm run dev` opens it with sample data. It's plain JavaScript in `web/src`, with Geist from the `geist` package and icons from Lucide. Licences are in `licenses/`.
- **The helper:** Go 1.25 or newer, standard library only. `sh build.sh` builds it for Intel and Arm into `deploy/bin`, which isn't in the repository. `install.sh` builds it on the machine when that folder is missing.
- **Quick tests:** `go test ./...` here, and `node --test test/publish.mjs`.
- **Tests on a whole machine** need Linux with Docker, Go, Java 21 and Python 3, and use a stand-in for Minecraft. `test/fresh.sh t1 4001` makes a machine with the real `server/setup.sh`, and `GOOGLE=1` makes one that plays a Google machine, for `test/google.py`. Make `t1` to `t4` on ports 4001 to 4004, and `test/all.sh` runs the four suites.
- **The click-through** needs `npm install --prefix /tmp/uitest jsdom` and a built page. Then run `BOX=t1 PART=1 BASE=http://127.0.0.1:4001 node test/ui.mjs`, with a new machine for each part.
