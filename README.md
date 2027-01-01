<a href="https://vihaan02.github.io/FreeMC/"><picture><source media="(max-width: 600px)" srcset="docs/hero-phone.png"><img src="docs/hero.png" alt="FreeMC. Your own 24/7 Minecraft server for free. A modded server on Google Cloud's free trial, a dashboard to run it, and an installer that gives your friends every mod with one press. Your coding agent sets it up with you."></picture></a>

## Try the demos

They run in your browser, with a made-up server behind them. Press anything you like.

<p>
<a href="https://vihaan02.github.io/FreeMC/dashboard/"><img src="docs/try-dashboard.png" width="273" alt="Dashboard: on and off, console, players, mods, worlds, files and backups. Open the demo."></a>
<a href="https://vihaan02.github.io/FreeMC/installer/"><img src="docs/try-installer.png" width="273" alt="Installer: one button for Windows and Mac. The same button updates it later. Open the demo."></a>
<a href="https://vihaan02.github.io/FreeMC/page/"><img src="docs/try-page.png" width="273" alt="Friends' page: the one link you send, with each step drawn out. Open the demo."></a>
</p>

## Set it up with your agent

Copy this and send it to an agent that can run commands on your computer, such as Claude Code:

```text
Help me set up my own Minecraft server with FreeMC: https://github.com/vihAan02/FreeMC

First read HANDOFF.md in that repository to the end. Then take me through it one step at
a time. Run what you can yourself, and check each step before the next one.

Ask me before you create a machine, open a port, install something on my computer or
delete anything. Bank cards, passwords, the terms of Google and Minecraft, and the
secret line that starts with mcd1. are mine alone and stay out of this chat. Tell me
when it's my turn.
```

You need a Google account that's new to Google Cloud, a bank card for its sign-up, free accounts at GitHub and Vercel, and Minecraft: Java Edition.

<picture><source media="(max-width: 600px)" srcset="docs/steps-phone.png"><img src="docs/steps.png" alt="What happens after you send it. 1, you send the prompt, and it asks for a name, a seed, where you live and how many play. 2, you sign up at Google. 3, the agent builds the server, and asks before it makes a machine or opens a port. 4, you accept Minecraft's EULA. 5, you put two pages online at Vercel, and the agent checks them. 6, your friends open one page, press Install, and play."></picture>

Prefer to do it yourself? [HANDOFF.md](HANDOFF.md) has the same steps for a person, with every command.

## Run it from any browser

<a href="https://vihaan02.github.io/FreeMC/dashboard/"><img src="docs/dashboard.png" alt="The dashboard's Overview page: three players online, 99.37% uptime, and graphs of the processor, memory and players"></a>

Search for a mod and press **Install**. The server gets the ones it runs, your friends get the ones they need, and each mod's own requirements come along.

## Choose your world

<picture><source media="(max-width: 600px)" srcset="docs/world-phone.png"><img src="docs/world.png" alt="Three steps in the dashboard. Pick a seed: the window Start with a new world has a box for the seed, and under it Make the map ahead with Chunky, set to 3,000 blocks each way, which is recommended. Turn on Chunky: it makes the map ahead of time, before your friends play. Start over, any time: Regenerate makes a new world, and the old one stays in the list as world before 2026-12-26."></picture>

## The 12 mods you start with

<picture><source media="(max-width: 600px)" srcset="docs/mods-phone.png"><img src="docs/mods.png" alt="The 12 recommended mods, in three groups. Server only: Chunky makes the map ahead of time. Server and players: Fabric API, which most Fabric mods build on, Lithium, FerriteCore and Clumps. Players only: Sodium, Sodium Extra, ImmediatelyFast, Entity Culling, Dynamic FPS, Mod Menu and Text Placeholder API. So the server runs 5, and players get 11."></picture>

## One press for your friends

<p>
<a href="https://vihaan02.github.io/FreeMC/installer/"><img src="docs/installer.png" width="415" alt="The installer goes from Ready to install to All set"></a>
<a href="https://vihaan02.github.io/FreeMC/page/"><img src="docs/page.png" width="415" alt="The friends' page, with one download button for Windows and one for Mac"></a>
</p>

It adds your server to the normal Minecraft Launcher, with Fabric and every mod. Their own worlds and mods stay as they are, and mods they already use keep their settings. When you change the mods, the same installer says **Update**.

## How it fits together

<picture><source media="(max-width: 600px)" srcset="docs/how-phone.png"><img src="docs/how.png" alt="You open the dashboard on Vercel, and it runs Minecraft on Google Cloud. Install in the dashboard sends the mods to GitHub, which builds the installer. Your friends get it from one link, and Play takes them into the world."></picture>

More about each part: [installer](installer/README.md), [dashboard](dashboard/README.md) and [server](server/README.md).

## What it costs

<picture><source media="(max-width: 600px)" srcset="docs/cost-phone.png"><img src="docs/cost.png" alt="US$0 during Google's trial of 90 days, and you pay only if you choose to upgrade. It uses about 80 US dollars a month of the 300 that Google gives you. GitHub's and Vercel's free plans are enough."></picture>

**The trial runs for 90 days, then you choose.** To keep playing, upgrade and pay Google, or move the world to another machine. You can also keep the world as a file. Choose before day 90: Google switches the machine off then, and clears it 30 days later. The handoff plans for that day at the start, and [the Google guide](server/GOOGLE-CLOUD.md#before-the-trial-ends) shows how.

## Licence

**FreeMC is open source, under the [MIT License](LICENSE).** Anyone can use it, change it and share it. The font Geist is under the SIL Open Font License, and the icons from Lucide are under the ISC License. Their licences are in [dashboard/licenses](dashboard/licenses). The mods come straight from Modrinth, each under its own licence.

Security reports are welcome: [send one privately](https://github.com/vihAan02/FreeMC/security/advisories/new).

Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.
