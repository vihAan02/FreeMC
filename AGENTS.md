# For coding agents

**Setting up a server with a person?** Read [HANDOFF.md](HANDOFF.md) to the end first. If `handoff.local.md` exists, read it too, and go on from the step it names.

**These hold for everything you do here:**

- The dashboard's password, the secret line that starts with `mcd1.`, and `GITHUB_PACK_TOKEN` belong to the person. Never ask for them, show them, save them or copy them. Never run `mcdash passwd`, `mcdash link` or `install.sh --relink`, and never open `/var/lib/mcdash`.
- Bank cards, sign-ins, terms and Minecraft's EULA are the person's too. Never edit `eula.txt`.
- Ask before you create, open, stop or delete anything at Google, and before you push.
- No IP address, key, password or token goes in this repository. It may be public. The one exception is the game's address, which the owner sets in the dashboard.

**Changing the code:**

| Folder | What it is | Check it with |
| --- | --- | --- |
| `server/` | `setup.sh`, which installs the server | `bash -n server/setup.sh` |
| `dashboard/` | the helper in Go, and the page in `web/` | `go vet ./... && go test ./...`, `node --test test/publish.mjs`, and `npm run build` in `web/` |
| `installer/` | the players' installer in Go, and the friends' page | `go test ./...` on Linux with `xorriso` and `hfsprogs` |
| `demo/` | the demos on GitHub Pages, made from the real files | `node demo/build.mjs`, after the page is built |
| `docs/` | the README's pictures | `node docs/art/render.mjs`, which needs Chrome |

- Names and addresses come from `freemc.json`. Change them with `node setup.mjs`, and never by hand in the files it writes. `node setup.mjs --check` says whether they still fit.
- `installer/site/index.html` is made from `installer/page.html`. Change that one.
- Once a dashboard is connected, `installer/pack` belongs to it. Change mods on its Mods page.
- Write for people: short sentences, plain words, and what to press.
