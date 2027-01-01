# The server on Google Cloud

[HANDOFF.md](../HANDOFF.md) goes through the whole setup in order. This file has what doesn't fit there: every step by clicking, what the machine costs, how to move to a bigger one, and what to do before the trial ends.

## Google's free trial

- **What you get:** US$300 of credit for 90 days. [Google's page](https://docs.cloud.google.com/free/docs/free-cloud-features) has the details.
- **Who gets it:** only someone who is new to Google Cloud, and has never paid for Google Maps Platform or Firebase.
- **The bank card:** Google asks for one, and may hold up to US$1 on it for a moment. It charges nothing during the trial, and nothing after it unless you upgrade the account yourself.
- **When it ends:** Google stops the machine after 90 days, or when the credit is gone. It deletes everything 30 days later. See [Before the trial ends](#before-the-trial-ends).
- **Not in the trial:** more quota, and Windows machines. This setup needs neither.

Google also has a small machine that stays free. It has 1 GB of memory, which is too little for a modded server.

## What it uses

With a 50 GB disk and an address that stays:

| Machine | About, a month | The credit lasts |
| --- | --- | --- |
| **c4a-standard-2**, 2 whole Arm cores, 8 GB | US$80 | all 90 days |
| n4-standard-2, 2 halves of one core, 8 GB | US$81 | all 90 days |
| e2-standard-2, 2 slower processors, 8 GB | US$63 | all 90 days |
| c4a-standard-4, 4 whole Arm cores, 16 GB | US$152 | about 60 days |

- These are for one region in North America, read in December 2026. **Yours can differ.** The page that makes the machine shows its own estimate. Under US$100 a month lasts all 90 days.
- **Traffic to players** comes on top, at about US$0.12 for each GB.
- **Check it** under **Billing** after the first week, and again each month.
- The credit may be shown in your own currency, and the estimate in US dollars.
- **Stopping the machine** saves most of this, but nobody can play, and the disk and the address still count.

## By clicking

### Make the machine

At https://console.cloud.google.com:

1. Open **Compute Engine**, then **VM instances**. The first time, press **Enable** and wait.
2. Press **Create instance** and name it `minecraft`.
3. Pick a region near your players. If the next point isn't offered, try another zone or a region nearby.
4. Series **C4A**, machine type **c4a-standard-2**. Leave **VM provisioning model** on **Standard**, because Google switches Spot machines off when it likes.
5. Under **OS and storage**, press **Change**. Do this **after** you pick the series, because that puts the page back to another system and disk.
   - **System:** **Ubuntu**, then **Ubuntu 24.04 LTS** for **arm64**
   - **Disk:** Hyperdisk Balanced, **50 GB**, **3000** IOPS and **140** throughput. Those speeds are free, and faster ones cost extra.
6. Under **Data protection**, choose **No backups**. They cost extra and don't outlive the trial. The server makes its own each night.
7. Leave **Networking** as it is.
8. Under **Observability**, untick **Install Ops Agent**.
9. Under **Security**, set **Service account** to **No service account**. If the list doesn't offer that, carry on and [take it off](#take-off-the-service-account) later.
10. Under **Advanced**, turn on **deletion protection** if the page shows it.
11. Look at the estimate. It should be near the table above. If it says much more, check the disk's speeds and the backups.
12. Press **Create**, and wait for the green tick.

### Keep the address

**VPC network > IP addresses > External IP addresses.** Open the menu on the machine's row and choose **Promote to static IP address**. Name it `minecraft-ip`.

### Open the ports

**VPC network > Firewall > Create firewall rule**, once for the players and once for the dashboard:

| | Players | Dashboard |
| --- | --- | --- |
| **Name** | `minecraft` | `minecraft-dashboard` |
| **Direction, action** | Ingress, Allow | Ingress, Allow |
| **Targets** | All instances in the network | All instances in the network |
| **Source IPv4 ranges** | `0.0.0.0/0` | `0.0.0.0/0` |
| **TCP** | `25565` | `8443` |
| **UDP** | `24454`, for voice chat mods | |

Leave the rule `default-allow-ssh` alone, because the **SSH** button and `gcloud` need it.

### Use a terminal in the browser

Press **SSH** beside the machine on the VM instances page. In that window, type only the part between the quotation marks after `--command=`. **Upload file** puts files in your home folder, and **Download file** takes a file's path from there.

The browser signs in with the name of the Google account, and `gcloud` with the name of the user on your computer. Both can use `sudo` without a password, and every `minecraft` command works from both. Each has its own home folder.

## If Google refuses the machine

- **"resource pool exhausted":** that zone is full. Try another one, or again later.
- **"quota":** use another type. The disk differs for some:

| Type | Image family | Disk |
| --- | --- | --- |
| c4a-standard-2 | `ubuntu-2404-lts-arm64` | `hyperdisk-balanced` |
| n4-standard-2 | `ubuntu-2404-lts-amd64` | `hyperdisk-balanced` |
| e2-standard-2 | `ubuntu-2404-lts-amd64` | `pd-balanced`, without both `--boot-disk-provisioned` options |

Check that the zone has the type, with `gcloud compute machine-types list --filter="name=n4-standard-2"`. Everything else is the same on all three.

## Take off the service account

A service account is a Google login for the machine itself. Any program on it can ask Google for that login's keys, mods included, and nothing here uses it. This prints nothing when there is none:

```
gcloud compute instances describe minecraft --format="value(serviceAccounts[].email)"
```

If it prints an address, take it off. If Minecraft runs already, stop it first with `minecraft stop`.

```
gcloud compute instances stop minecraft
gcloud compute instances set-service-account minecraft --no-service-account --no-scopes
gcloud compute instances start minecraft
```

Nothing on the machine is lost, but its address changes if you haven't kept it yet. `setup.sh` also blocks the game from asking for those keys, as a second lock.

## A seed, and the map ahead

The first start makes the world. For a certain seed, put `SEED` into the line that runs `setup.sh` for the first time, as in [step 3 of the handoff](../HANDOFF.md#step-3-install-the-server):

```
gcloud compute ssh minecraft --command="sudo SERVER_NAME='Our Server' SEED='12345' MAX_PLAYERS=5 TIME_ZONE=Europe/Paris PACK=freemc/installer/pack/modrinth.index.json bash freemc/server/setup.sh"
```

Without it, the seed is random. Only the first run uses it. For another seed later, press [**Regenerate**](../dashboard/README.md#worlds-and-seeds) on the dashboard, which asks about Chunky too.

**Make the map ahead,** right after the first start and before friends play. Chunky, one of the recommended mods, does it. Wait until the status says `running`, then:

```
gcloud compute ssh minecraft --command="minecraft send chunky radius 3000"
gcloud compute ssh minecraft --command="minecraft send chunky start"
```

That's 3,000 blocks each way from the middle of the overworld. It works the machine hard until it's done. These go in the same place, after `minecraft send`:

| Command | What it does |
| --- | --- |
| `chunky progress` | Says how far it is. The answer is in `minecraft logs` |
| `chunky pause` | Stops for now |
| `chunky continue` | Goes on, also after a restart, which it doesn't do by itself |
| `chunky confirm` | Starts the new map, when `chunky start` says that an earlier one isn't finished |

## Stopping the machine

**Always stop Minecraft first, and then the machine.** Google gives a machine at most two minutes to shut down, and cuts off a save that takes longer.

```
gcloud compute ssh minecraft --command="minecraft stop"
gcloud compute instances stop minecraft
```

Minecraft starts by itself when the machine does.

## Copy the world off

The nightly backups are on the machine's own disk. So copy one to your computer soon after the start, and now and then after that. The dashboard's Backups page does it up to 500 MB. For anything bigger, run this in a folder outside the repository:

```
gcloud compute ssh minecraft --command="minecraft backup manual"
gcloud compute ssh minecraft --command="minecraft backups"
gcloud compute scp minecraft:/opt/backups/FILE .
```

`FILE` is the newest name in the list. That one file holds the world, the mods and the settings. It names your players too, so never put it in the repository.

If the last line says "Permission denied", `setup.sh` was run by the other login. In the browser's SSH window, `sudo cp /opt/backups/FILE ~/ && sudo chown $USER ~/FILE` puts a copy in your home folder for **Download file**.

**On the next machine,** Google or not, get this repository's files there and run `setup.sh` with the versions that `minecraft status` showed on the old one. Leave `PACK` out, because the mods are in the file. If it asks for a seed, press Enter, because the world is in there too. Then put the file back:

```
gcloud compute ssh minecraft --command="sudo MC_VERSION=26.4.1 LOADER_VERSION=0.20.1 bash freemc/server/setup.sh"
gcloud compute scp FILE minecraft:~/
gcloud compute ssh minecraft --command="sudo mv ~/FILE /opt/backups/ && minecraft restore FILE && minecraft start"
```

## Before the trial ends

Count 90 days from the day of the sign-up, and take a week off. **By that day, choose one:**

- **Keep it here.** Upgrade the account yourself. From then on Google charges the card, about as much as the table above says.
- **Move it.** [Copy the world off](#copy-the-world-off) and put it on another machine with Ubuntu 24.04. [The server's guide](README.md#on-another-machine) says how.
- **Stop.** Copy the world off and keep the file. It opens again whenever you want.

If you upgrade within 30 days after the end, Google says only that you might get your data back. Don't count on it.

## Moving to a bigger machine

Do this when the game lags with friends on, and a shorter view distance didn't help. The world, the mods and the settings stay. Nobody can play until it's done.

1. Check that the [address is kept](#keep-the-address).
2. Save and stop the game first, then change the machine:

   ```
   gcloud compute ssh minecraft --command="minecraft backup manual && minecraft stop"
   gcloud compute instances stop minecraft
   gcloud compute instances set-machine-type minecraft --machine-type=c4a-standard-4
   gcloud compute instances start minecraft
   ```

3. Give Minecraft the new memory. Wait a minute, then run the setup again. It keeps everything else:

   ```
   gcloud compute ssh minecraft --command="sudo bash freemc/server/setup.sh && minecraft restart"
   ```

**Moving back down** needs one thing first, while the bigger machine still runs. Otherwise Minecraft asks for more memory than the small one has:

```
gcloud compute ssh minecraft --command="sudo MEMORY_MB=5200 bash freemc/server/setup.sh"
```

This works only within one series: a C4A can become a bigger C4A, and an N4 a bigger N4.

## If something goes wrong

| What you see | What to do |
| --- | --- |
| Google refuses the machine | [If Google refuses the machine](#if-google-refuses-the-machine) |
| `setup.sh` says that a mod didn't download or arrived wrong | Run the same line again. The mods are as they were |
| `gcloud compute ssh` times out | Check that the machine is running, and that the firewall rule `default-allow-ssh` exists |
| Status says `running`, but nobody can connect | The rule for port 25565 is missing, or it's on another network than the machine |
| The game works, but voice chat doesn't | UDP 24454 is missing from that rule |
| "You are not white-listed" | Add the exact player name on the dashboard's Players page |
| It goes back to `starting` again and again | `minecraft logs` names the mod. Remove it, then `minecraft restart` |
| The game lags | While Chunky makes the map, that's normal. Otherwise, on the Properties page, lower `view-distance` to 8 and `simulation-distance` to 6, then restart. If that isn't enough, [move to a bigger machine](#moving-to-a-bigger-machine) |
| The address changed | It wasn't kept. [Keep it](#keep-the-address), then run `install.sh` again, as [the dashboard's guide](../dashboard/README.md#a-new-secret-line) says |
