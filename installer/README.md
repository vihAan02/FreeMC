# The installer and the friends' page

One file for Windows and one for Mac. Each adds your server to the Minecraft Launcher as a version of its own, with Fabric and every mod in it. Press Play and you're in the world. **[Try the installer](https://vihaan02.github.io/FreeMC/installer/)** and **[the friends' page](https://vihaan02.github.io/FreeMC/page/)**.

Friends need one link, the page from `site/`. It shows them every step, with the warnings that Windows and macOS give for an installer that isn't signed.

GitHub builds both files. [`release.yml`](../.github/workflows/release.yml) runs after each change to the mod list and publishes the next version. It publishes nothing until `freemc.json` has a `site`, so a fresh copy of this repository stays quiet.

## Your name on it

```
node setup.mjs --name "Our Server" --repo OWNER/our-server --site https://our-server.vercel.app
node setup.mjs --check
```

| | What it is | Can it change later? |
| --- | --- | --- |
| `name` | What friends see in the window, on the page and in the launcher | Yes |
| `id` | Names the downloads and the game's folder. Made from the name the first time | **No.** Friends would get a second copy |
| `repo` | Your copy on GitHub, where the downloads come from | Yes, then push |
| `site` | Where the friends' page is online. Installers look for updates there | **No.** An installer keeps the address it was built with |

It writes `freemc.json`, the page from `page.html`, the page's short addresses in `site/vercel.json`, and the names in `pack/`. Change the page's words in `page.html` and run it again.

Want another icon? Replace `pack/icon.png`, 128 by 128 pixels, and `site/icon.svg`.

## How an update reaches everyone

1. Each release holds one small `.mrpack` file with the whole pack. The mods themselves are only linked.
2. Every installer looks for the newest one when it opens, so a copy that was downloaded months ago still installs today's pack. Without internet it uses the last one it saw.
3. The pack brings a tiny mod with one line of text in it, under a name that changes with each version. When someone joins, the server asks for the newest version's line. Whoever doesn't have it sees "your modpack is out of date" instead. There is no code in that mod.

These addresses on the friends' page lead to the newest release: `/windows`, `/mac`, `/latest.json` and `/ID.mrpack`.

## The mod list

**The usual way** is the Mods page on the dashboard. Search or upload, then press **Install**, and the new list lands here by itself. **By hand** works only until the dashboard is connected. After that the server's list counts.

One file decides everything: `pack/modrinth.index.json`. It is Modrinth's own modpack format, the same file found inside every `.mrpack`. It starts with the twelve recommended mods:

| For | Mods |
| --- | --- |
| Server and players | Fabric API, Lithium, FerriteCore, Clumps |
| Server only | Chunky, which makes the map ahead of time |
| Players only | Sodium, Sodium Extra, ImmediatelyFast, Entity Culling, Dynamic FPS, Mod Menu, Text Placeholder API |

Take out any that you don't want, but keep what the others need. Mod Menu needs Text Placeholder API, and Sodium Extra needs Sodium. Chunky, Clumps, Dynamic FPS, Entity Culling and Mod Menu need Fabric API.

This is how one mod looks in the file:

```json
{
  "path": "mods/sodium-fabric-0.9.4+mc26.4.jar",
  "hashes": { "sha1": "db5d21e7...", "sha512": "e4dea884..." },
  "env": { "client": "required", "server": "unsupported" },
  "downloads": ["https://cdn.modrinth.com/data/AANobbMI/versions/Q5eO2uNw/sodium-fabric-0.9.4%2Bmc26.4.jar"],
  "fileSize": 2228088
}
```

| Field | What to write |
| --- | --- |
| `versionId` | `"auto"`. The build then numbers each new list 1, 2, 3 and so on |
| `dependencies` | `minecraft` and `fabric-loader`, both needed. Any other loader is refused |
| `files[].path` | `mods/` plus Modrinth's `filename` |
| `files[].hashes` | `sha512` is checked on every download. `sha1` keeps the file valid for other launchers |
| `files[].env.client` | `"unsupported"` for a mod only the server runs, otherwise `"required"` |
| `files[].env.server` | `"unsupported"` for a mod only players run, otherwise `"required"` |
| `files[].downloads` | Modrinth's `url`, exactly as given |
| `files[].fileSize` | Modrinth's `size`, in bytes |

All of these come from `GET https://api.modrinth.com/v2/project/{slug}/version?loaders=["fabric"]&game_versions=["26.4.1"]`: take the version you want, then the entry in `files` with `"primary": true`. Add every entry in `dependencies` marked `required` as a mod too.

If the list has a mistake in it, nothing is published and everyone keeps the version they have.

### Other files in the pack folder

- `installer.json`:
  - `server` is the world that Play goes into, a `name` and an `address`. The dashboard sets the address. With none, the game opens on its title screen. Anyone can read it here.
  - `memoryMB` sets the game's memory on a first install, and 0 keeps the launcher's default.
  - `id`, `updates` and `home` come from `setup.mjs`.
  - `needs` goes up when the pack uses something that older installers can't do. Those then ask for the new installer.
- `overrides/`: files to ship inside the installer, such as `overrides/config/some-mod.toml`. A friend who already has settings for that mod keeps their own. A mod that isn't on Modrinth can go in `overrides/mods/`, if its licence lets you pass it on.
- `fabric-profile.json`: the build fetches this itself when it's missing or for another version.

## What the installer does

1. It stops with a clear message if the Minecraft Launcher is open, or has never been used on that computer.
2. It downloads the mods from Modrinth, four at a time, and checks each one against its SHA-512. Nothing in the game folder changes until every file has passed.
3. It copies the settings that the player already has for these mods, from the `config` folder of their usual game: `%APPDATA%\.minecraft\config` on Windows and `~/Library/Application Support/minecraft/config` on a Mac. A mod without settings there makes new ones when the game first starts. Settings of other mods stay behind, and nothing in the pack's folder is replaced. What can't be copied is left out and the install goes on. The installer then offers another try, also when it's opened again later, until the game has started. Each mod gets this once, also when it joins the pack later.
4. It puts the mods in `modpacks/ID` inside the Minecraft folder. The usual `mods` and `saves` folders are never touched.
5. It adds a version to the launcher, which is Fabric plus "join this server", and the server to that version's multiplayer list. On a first install it carries over the player's keys, sound and video settings.
6. It adds the launcher profile. Other profiles stay, and a copy of the original list is kept beside it.

It works with the official Minecraft Launcher on 64-bit Windows 10 or 11 and on macOS 13 or newer, Apple silicon or Intel.

**The mods are linked and not bundled**, because each has its own licence, and some limit who may pass copies on. Modrinth's rules let a pack link to any file hosted there.

## Building by hand

On Linux, with Go 1.27.5 or newer and `sudo apt-get install -y xorriso hfsprogs`:

```
sh build.sh
```

It reads `pack/` and writes the `.exe`, the `.dmg`, the `.mrpack` and `latest.json` to `dist/`. It makes the Mac file without a Mac. `-pack FOLDER` and `-out FOLDER` use other places. It exits with 0 when it built something or nothing had changed. After any other exit code, the last good files are still in place.

`go test ./...` runs the tests. GitHub runs them before every release. After the first release, start **Try the installers** on the Actions page to run both files on a real Windows and on real Macs.

## Where the code is

| Folder | What it does |
| --- | --- |
| `pack/` | the mod list and the checks on it |
| `internal/install/`, `internal/source/` | the install itself, and finding the newest pack |
| `internal/ui/` | what the window says |
| `cmd/installer/` | the Windows and Mac windows |
| `cmd/build/`, `internal/macapp/` | the build command, the Mac app and the disk image |
| `site/`, `page.html` | the friends' page |

It uses `glaze` and `purego` for the Mac window and `winres` for the Windows icon. The font is Geist, with its licence (SIL Open Font License) beside each copy. `licences.txt` has the licences of everything inside the installer, and goes out with each release.
