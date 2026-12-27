# Handoff: set up FreeMC with a person

This file is for a coding agent, such as Claude Code, that sets up a Minecraft server together with a person. A person can follow it alone too.

At the end they have:

- a modded Fabric server on Google Cloud's free trial, with a backup every night
- a dashboard on Vercel, behind their own login and a password
- a download page and an installer that give their friends all the mods with one press

It takes about an hour. Most of that is the person signing up at Google and waiting for things to install.

## The prompt

What the person sends to start this:

```text
Help me set up my own Minecraft server with FreeMC: https://github.com/vihAan02/FreeMC

First read HANDOFF.md in that repository to the end. Then take me through it one step at
a time. Run what you can yourself, and check each step before the next one.

Ask me before you create a machine, open a port, install something on my computer or
delete anything. Bank cards, passwords, the terms of Google and Minecraft, and the
secret line that starts with mcd1. are mine alone. Tell me when it's my turn, and never
ask me to paste any of those here.
```

## Rules for the agent

Read these before you do anything.

**Only the person does these.** Say what to press, then wait.

- Signing up and signing in at Google, GitHub and Vercel, with every password, bank card, code and set of terms.
- Any **Upgrade** or **Activate full account** button at Google. Charges can start only after that.
- Minecraft's EULA. Never edit `eula.txt`.
- The dashboard's password, the secret line that starts with `mcd1.`, and the key called `GITHUB_PACK_TOKEN`. Never ask for them, and never show, save or copy them.

**So never run any of these yourself:** `mcdash passwd`, `mcdash link`, `install.sh --relink`, or `gcloud compute ssh` with `-t` and `install.sh`. Never open `/var/lib/mcdash` on the machine, and never open or print a private key.

**Ask first, and wait for a yes,** before you install something on their computer, create the machine, open a port, stop or delete anything, or push to GitHub for the first time.

**Never put any of these in the repository:** an IP address, a key, a password, a token or an `mcd1.` line. The copy is public. There is one exception, and it isn't yours to make: in step 5 the person sets the game's address in the dashboard, which writes it to `installer/pack/installer.json`.

**Say what you saw,** not what should have happened. When a step fails, read the message before you try again. If something here doesn't match what's on the screen, trust the screen and say so.

**Don't promise that it stays free.** The trial has US$300 of credit and ends after 90 days, or when the credit is gone. After that it costs money, or it moves. Say this at the start.

## Keep notes for the next session

Setups get interrupted. Keep a file called `handoff.local.md` in the copy of the repository. Git ignores it, so it stays on this computer. Update it after every step:

```markdown
# Where we are
Step: 3, waiting for the EULA
Server name and id: Our Server, our-server
Repository: OWNER/REPO, cloned at PATH
Google: project PROJECT, zone ZONE, machine minecraft, type c4a-standard-2
Trial signed up: DATE, ends: DATE
World: seed SEED or random. Chunky: started, done or not wanted
Friends' page: https://...    Dashboard: https://...
Done and checked: 0, 1, 2
Open questions: ...
```

No passwords, keys or `mcd1.` lines go in there either. A new session reads this file and that one, checks the last step that's marked done, and goes on from there. To hand over, the person sends: "Go on with my FreeMC setup. Read HANDOFF.md and handoff.local.md first."

## The steps

| | Step | Who | Done when |
| --- | --- | --- | --- |
| 0 | [Ask a few questions](#step-0-ask-a-few-questions) | both | the answers are in `handoff.local.md` |
| 1 | [Make their own copy](#step-1-make-their-own-copy) | agent | `node setup.mjs --check` passes in it |
| 2 | [Google Cloud and the machine](#step-2-google-cloud-and-the-machine) | person, then agent | the agent can run a command on the machine |
| 3 | [Install the server](#step-3-install-the-server) | agent, and the person for the EULA | `minecraft status` says `running` |
| 4 | [Put the friends' page online](#step-4-put-the-friends-page-online) | person, then agent | the page opens, and its download works |
| 5 | [Connect the dashboard](#step-5-connect-the-dashboard) | both | the person signs in and sees the real server |
| 6 | [Let friends in](#step-6-let-friends-in) | person | a friend is in the world |
| 7 | [Before you say it's done](#step-7-before-you-say-its-done) | agent | the end of the trial is planned for |

Commands work on Mac, Linux and Windows. Words in capitals, such as `ZONE`, are yours to fill in. If a page has changed, the [Google guide](server/GOOGLE-CLOUD.md) has every step by clicking too.

---

### Step 0: ask a few questions

Ask these together, in plain words:

1. **What should the server be called?** Friends see the name everywhere. Up to 40 letters, no emoji.
2. **Where do most players live?** That decides where the machine stands.
3. **How many play at once?** The small machine is meant for about 5.
4. **Which time zone?** Backups run at 4 in the morning there. Take a name such as `Europe/Paris`.
5. **Have they used Google Cloud before,** or paid for Google Maps or Firebase? Only new customers get the trial. If they have, stop here and look at [another machine](server/README.md#on-another-machine).
6. **Do they have accounts at GitHub and Vercel?** Both are free. Signing up at Vercel with GitHub is the shortest way.
7. **Do they know which mods they want?** The 12 recommended ones are in here: Lithium, FerriteCore, Clumps, Sodium, ImmediatelyFast, Entity Culling and Dynamic FPS against lag, Sodium Extra for more video settings, Mod Menu, which lists the mods, Chunky, which makes the map ahead of time, and two that others need, Fabric API and Text Placeholder API. They can add more or take some out in the dashboard later.
8. **A certain world, or a random one?** A certain one needs its seed. The same seed in the same Minecraft version gives the same land. They can change it later: **Regenerate** on the dashboard's Worlds page makes the world again with another seed, and keeps the old one.

Then tell them what it costs: nothing during the trial, but Google asks for a bank card at sign-up.

**Check the tools** on their computer: `git --version`, `node --version` (20.11 or newer), `gh --version` and `gcloud --version`. For each one that's missing, ask before you install it: [Git](https://git-scm.com/downloads), [Node](https://nodejs.org/en/download), [GitHub's gh](https://cli.github.com), [Google's gcloud](https://cloud.google.com/sdk/docs/install).

### Step 1: make their own copy

The person signs in with `gh auth login` in a terminal of their own. Then, after a yes, because this makes a public repository:

```
gh repo create our-server --template vihAan02/FreeMC --public --clone
cd our-server
```

It has to be public, because friends' installers download from it. If the folder is empty, GitHub was still copying: wait a few seconds and run `git pull origin main`.

Without `gh`: press **Use this template** on https://github.com/vihAan02/FreeMC, choose **Public**, and clone the result.

Now give it its name:

```
node setup.mjs --name "Our Server" --repo OWNER/our-server
node setup.mjs --check
```

This writes the name into the installer, its page and the mod list. It also makes an `id` from it, which names the downloads and the game's folder. Show the person the id. **It can't change once friends have installed,** or they get a second copy.

Commit and push. Nothing is published yet, because the friends' page has no address.

**Other mods?** If the person already has a list, change `installer/pack/modrinth.index.json` now. [The installer's guide](installer/README.md#the-mod-list) explains the file. All mods have to be for Fabric, on Modrinth, and for the same Minecraft version. Otherwise leave it, because the dashboard makes this much easier.

### Step 2: Google Cloud and the machine

**The person signs up** at https://cloud.google.com/free, with a Google account that's new to Google Cloud. Google may hold up to US$1 on the card for a moment. Write down the date. The trial ends 90 days later.

They also press **Enable** once under **Compute Engine > VM instances** in https://console.cloud.google.com.

**The person signs in to `gcloud`** with `gcloud auth login`, which opens the browser. Then the agent looks up the project and sets it:

```
gcloud projects list
gcloud config set project PROJECT
```

**Pick the place.** This lists every zone that has the best type for the money, a machine with two whole Arm cores and 8 GB of memory:

```
gcloud compute machine-types list --filter="name=c4a-standard-2" --format="value(zone)"
```

Take a zone near the players. A zone is a region plus a letter: `europe-west3-a` is in the region `europe-west3`. Then set both:

```
gcloud config set compute/region REGION
gcloud config set compute/zone ZONE
```

**Say what it costs, then ask for a yes.** About US$80 a month with its disk and address, a little more in some places. That is under US$100, so the credit lasts for all 90 days. [What it uses](server/GOOGLE-CLOUD.md#what-it-uses) has the other sizes.

**Create it:**

```
gcloud compute instances create minecraft --machine-type=c4a-standard-2 --image-family=ubuntu-2404-lts-arm64 --image-project=ubuntu-os-cloud --boot-disk-size=50GB --boot-disk-type=hyperdisk-balanced --boot-disk-provisioned-iops=3000 --boot-disk-provisioned-throughput=140 --no-service-account --no-scopes --deletion-protection
```

If Google says that the zone is full, try another zone. If it refuses over quota, use a type from [the list of others](server/GOOGLE-CLOUD.md#if-google-refuses-the-machine). A trial can't ask for more quota.

**Keep its address,** or it changes whenever the machine stops:

```
gcloud compute instances describe minecraft --format="value(networkInterfaces[0].accessConfigs[0].natIP)"
gcloud compute addresses create minecraft-ip --addresses=ADDRESS
```

**Open the ports,** after a yes. The game uses TCP 25565, voice chat mods use UDP 24454, and the dashboard uses TCP 8443:

```
gcloud compute firewall-rules create minecraft --direction=INGRESS --allow="tcp:25565,udp:24454" --source-ranges=0.0.0.0/0 --description="Minecraft players"
gcloud compute firewall-rules create minecraft-dashboard --direction=INGRESS --allow=tcp:8443 --source-ranges=0.0.0.0/0 --description="Dashboard helper"
```

Anyone can knock on the game's port, but only players on the whitelist get in. The dashboard's port is open to every address because Vercel calls from changing ones. It turns away anyone without the right certificate.

**Check it.** `--quiet` makes a key without a passphrase the first time, so nothing waits for typing:

```
gcloud compute ssh minecraft --quiet --command="whoami && lsb_release -ds && free -h"
gcloud compute instances describe minecraft --format="value(serviceAccounts[].email)"
```

The first shows a name, Ubuntu 24.04 and about 8 GB. The second should print nothing. If it prints an address, [take the service account off](server/GOOGLE-CLOUD.md#take-off-the-service-account), because any mod could use it. If the connection fails right after the machine was made, wait a minute.

### Step 3: install the server

**Get the files onto the machine,** straight from the person's copy:

```
gcloud compute ssh minecraft --command="git clone https://github.com/OWNER/our-server freemc"
```

**Install it.** Put in the answers from step 0:

```
gcloud compute ssh minecraft --command="sudo SERVER_NAME='Our Server' SEED='12345' MAX_PLAYERS=5 TIME_ZONE=Europe/Paris PACK=freemc/installer/pack/modrinth.index.json bash freemc/server/setup.sh"
```

For a random world, leave `SEED` out. Only the first run uses the name and the seed.

Neither can have a quote, a backtick, a `\`, a `$` or a `!` in it here, because terminals change those. Leave that one out then, and set it on the dashboard later. The name is `motd` on the Properties page. **Regenerate** on the Worlds page takes any seed and asks about Chunky too, so skip Chunky below.

It installs Java, Fabric and the mods, and then stops with **exit code 3**. That's right: the EULA is next. Exit code 1 means that something failed, and the last lines say what. It is safe to run again.

**Install the dashboard's helper now,** before Minecraft takes most of the memory:

```
gcloud compute ssh minecraft --command="sudo bash freemc/dashboard/deploy/install.sh"
```

It builds a small program, which takes a few minutes. At the end it leaves the password and the secret line to the person, and prints a command that starts with `sudo bash /home/`. Note that command for step 5.

**The person accepts the EULA.** They read https://aka.ms/MinecraftEULA. If they agree, they open **Compute Engine > VM instances**, press **SSH** beside the machine, and type:

```
sudo nano /opt/minecraft/server/eula.txt
```

They change `eula=false` to `eula=true`, and press Ctrl+O, Enter and Ctrl+X.

**Start it,** and ask for the status until it says `running`. The first start downloads Minecraft and makes the world, so give it a few minutes:

```
gcloud compute ssh minecraft --command="minecraft start"
gcloud compute ssh minecraft --command="minecraft status"
```

If it never gets there, `minecraft logs` says why, and usually names a mod.

**Recommend Chunky now, and ask for a yes.** Making new land is hard work for a server, and Chunky does it before friends come. This makes the map 3,000 blocks out from the middle:

```
gcloud compute ssh minecraft --command="minecraft send chunky radius 3000"
gcloud compute ssh minecraft --command="minecraft send chunky start"
```

The machine is busy until it's done, but you can go on with the next steps. This shows how far it is, in the last lines:

```
gcloud compute ssh minecraft --command="minecraft send chunky progress"
gcloud compute ssh minecraft --command="minecraft logs"
```

Don't restart the server or the machine before it's done. If you have to, Chunky waits afterwards until you send `chunky continue` the same way.

**Add the person to the whitelist,** with their exact Minecraft name, and make them an operator:

```
gcloud compute ssh minecraft --command="minecraft send whitelist add PLAYER_NAME"
gcloud compute ssh minecraft --command="minecraft send op PLAYER_NAME"
```

### Step 4: put the friends' page online

**The person makes a project at Vercel:**

1. Open https://vercel.com/new and import their copy from GitHub.
2. Name it like the server, such as `our-server`. The name becomes the address.
3. Set **Root Directory** to `installer/site`, and leave the framework on **Other**.
4. Press **Deploy**, then read out the address, such as `https://our-server.vercel.app`.

**This address can't change later.** Every installer looks for updates there.

**The agent puts it in, and pushes:**

```
node setup.mjs --site https://our-server.vercel.app
git commit -am "Set the friends' page"
git push
```

GitHub now builds the first Windows and Mac installers. It takes about five minutes. Watch it on the repository's **Actions** page, or take the number of the newest run and wait for that one:

```
gh run list --workflow=release.yml --limit=1
gh run watch NUMBER --exit-status
```

**Check it** from the terminal, where nobody is signed in to Vercel. In PowerShell, write `curl.exe`:

```
curl -sI https://our-server.vercel.app
curl -sIL https://our-server.vercel.app/windows
curl -s -L https://our-server.vercel.app/latest.json
```

The first and second should end in `200`, and the third should show `"version": "1"`. A `401` or a page about signing in means that the page is locked. The person then opens the project's **Settings > Deployment Protection** and sets it to **Standard Protection**, which leaves the main address open.

**Bring the machine's copy up to date,** so the server knows the page's address. Without it, players never hear about updates in the chat. Step 5 takes it over:

```
gcloud compute ssh minecraft --command="git -C freemc pull"
```

### Step 5: connect the dashboard

**The person makes a second project at Vercel,** from the same repository:

1. Open https://vercel.com/new and import the copy again. Name it something like `our-server-dashboard`.
2. Set **Root Directory** to `dashboard/web`, and leave the rest.
3. Under **Environment Variables**, add `PACK_REPO` with the value `OWNER/our-server`. That one isn't a secret.
4. Press **Deploy**. The page opens with sample data, which is right for now.
5. In **Settings > Deployment Protection**, set **Vercel Authentication** to **All Deployments**. Only their own Vercel account can open the page then. The password is a second lock.
6. In **Settings > Functions**, pick the region closest to the machine, so the page answers quickly.

**The person makes the password and the secret line.** Stay out of this one:

1. In Google's console, open **Compute Engine > VM instances**, press **SSH** beside the machine, and make that window as wide as it goes.
2. Paste the command from step 3 that starts with `sudo bash /home/`. If it says that the file isn't there, use `sudo sh -c 'bash /home/*/freemc/dashboard/deploy/install.sh'`.
3. Choose a password of 12 letters or more and type it twice. Nothing shows while they type.
4. One long line appears that starts with `mcd1.`. Select all of it, to its last letter. Line breaks in the copy don't matter.
5. In the dashboard's project on Vercel, open **Settings > Environment Variables**. Add `MC_HELPER` with that line as its value, for **Production**, and choose the type **Secret** (some pages call it **Sensitive**).
6. Close the SSH window, because the line is still on it.

**The person makes the key for the mod list.** With it, **Install** in the dashboard can send mods to friends:

1. Open https://github.com/settings/personal-access-tokens/new.
2. **Repository access:** only the copy. **Permissions > Contents:** Read and write. Nothing else.
3. Pick when it ends. The dashboard says so when it has.
4. Add it at Vercel the same way, as `GITHUB_PACK_TOKEN`, also as a **Secret**.

**Then redeploy:** **Deployments**, the menu on the newest one, **Redeploy**.

**Check it.** The agent looks at the machine:

```
gcloud compute ssh minecraft --command="systemctl is-active mcdash mcdash-agent"
```

It should say `active` twice. The person opens the dashboard and signs in with the password. It worked if the note about sample data is gone and their own server is there. Then they try three things: say hello in **Console**, press **Back up now** in **Backups**, and switch the server off and on while nobody plays. If Chunky wasn't done, they type `chunky continue` in **Console** after that. [If it doesn't connect](dashboard/README.md#if-it-doesnt-connect) lists what can go wrong.

**Send the address to the installers.** On the **Mods** page:

Tell the person first: this makes the address public, in the repository and in every installer. That's normal for a game server, and the whitelist keeps strangers out.

1. Under **How friends join**, press **Set the address**. It's the machine's address from step 2.
2. Press **Check from outside**. It should say that friends can get in.
3. Press **Install** at the top. GitHub makes version 2 in about five minutes, and Play now goes straight into the world.

From now on the list on the server is the real one. Change mods on this page, not in the repository.

### Step 6: let friends in

1. The person installs first, from the friends' page, and joins. The page shows every step, including the warnings on Windows and Mac, which are normal for an installer that isn't signed.
2. Add each friend on the dashboard's **Players** page, by their exact Minecraft name.
3. Send friends one link: the friends' page. Nobody has to see GitHub. If a friend already uses some of these mods, the installer copies their settings over the first time.

With new mods, friends get a line in the chat that says so. They open the installer they already have and press **Update**.

### Step 7: before you say it's done

1. **Prove that it comes back by itself.** With nobody online and Chunky done, run `gcloud compute ssh minecraft --command="sudo reboot"`. It ends with a lost connection. Two minutes later, `minecraft status` should say `running`. If Chunky can't be done today, reboot anyway and send `chunky continue` after it.
2. **Emails about the credit** (person): **Billing > Budgets & alerts > Create budget** in Google's console. Take the trial's own dates, the whole credit as the amount, alerts at 25, 50, 75 and 90%, and untick **Promotions** under savings. They only warn, and stop nothing.
3. **Copy one backup off the machine,** as [the guide shows](server/GOOGLE-CLOUD.md#copy-the-world-off). The nightly ones are on the same disk as the server.
4. **Put the end of the trial in the person's calendar:** a week before day 90. By then the world has to be copied off, or the account upgraded. Google stops the machine on the last day and deletes it after 30 more.
5. **Check that nothing secret is in the repository:** `git status` is clean, and `git grep -nE "mcd1\.|github_pat_|PRIVATE KEY"` finds only guides and code.
6. **Fill in `handoff.local.md`** one last time, and tell the person what they have: both addresses, how to add a mod and a friend, and the date the trial ends. Say plainly what wasn't tested.

## When something breaks later

| What | Where |
| --- | --- |
| The server doesn't start, or lags | [Google guide, If something goes wrong](server/GOOGLE-CLOUD.md#if-something-goes-wrong) |
| The dashboard can't reach the server | [Dashboard guide, If it doesn't connect](dashboard/README.md#if-it-doesnt-connect) |
| An installer isn't built | the repository's **Actions** page. If the mod list has a mistake, friends keep the version they have |
| Every command on the machine | [Server guide](server/README.md#commands) |
