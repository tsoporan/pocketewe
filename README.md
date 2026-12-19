<p align="center"><img src="web/public/icon.svg" width="128" alt="A pixel-art sheep peeking out of a yellow pocket."></p>

# pocketewe

**Every coding agent you run, on your phone, over your own network.**

You run a lot of coding agents in [herdr](https://herdr.dev): Claude Code, Codex, Antigravity, Grok and others, often across several accounts. When you step away from the desk, any of them that stops to ask you something just waits until you're back.

Vendor remotes don't fix that. Each one shows only its own agents, and often only for one account. pocketewe is one remote for all of them:

- **Every agent, every vendor, every account, in one list.** It reads herdr, which already treats every agent the same way, so a Codex agent sits next to a Claude one.
- **On your own network.** It joins your [Tailscale](https://tailscale.com) network as its own device. There's no cloud relay, no account to make, and no open port. Only you can reach it, from your phone.
- **Built for answering, not watching.** You get a push when an agent needs you, tap it, answer, and the agent carries on.

<p align="center">
  <img src="docs/screenshots/agents.webp" width="260" alt="The Agents list: under Needs you, three agents waiting on a command or a question and one finished with a pull request ready, then the working and idle agents.">
  <img src="docs/screenshots/answer-sheet.webp" width="260" alt="An answer sheet asking 'Allow this command?' for rm -rf dist && bun run build, with Allow once, Always allow and Don't allow buttons that each say what they'll do.">
  <img src="docs/screenshots/questions.webp" width="260" alt="Claude Code asking two questions: the steps Environment, Window and Review, then 'Which database should I migrate to Postgres 18 first?' with staging, dev and Your own answer.">
</p>
<p align="center">
  <img src="docs/screenshots/review.webp" width="190" alt="The review step: both questions with their answers, then Send answers and Cancel the question.">
  <img src="docs/screenshots/it-asks.webp" width="190" alt="A finished agent's last message about a fixed flaky test, rendered with headings and code, with its question above Go ahead.">
  <img src="docs/screenshots/lined-up.webp" width="190" alt="A working agent with a message lined up for when it's done, and its latest steps.">
  <img src="docs/screenshots/new-task.webp" width="190" alt="New task: describe the task, pick a workspace, the agent kind and a name, then Start agent.">
</p>

<p align="center"><sub>Screenshots from the built-in fake herdr, with made-up projects.</sub></p>

pocketewe (a pocket ewe, from your herd) was called herdr-pocket until December 2026. [Moving an old install over](#moving-from-herdr-pocket) takes a minute.

## Install

**You need** Linux with systemd, [herdr](https://herdr.dev) running, [Go](https://go.dev/dl) 1.27+, [Bun](https://bun.sh) and [just](https://just.systems) on the desktop. You also need a Tailscale account with [HTTPS certificates turned on](https://login.tailscale.com/admin/dns), and the Tailscale app on your phone. The desktop doesn't need Tailscale installed.

**1. Build and start it**

```sh
git clone https://github.com/tsoporan/pocketewe && cd pocketewe
just install
```

This checks the tools first, then builds and starts pocketewe as a systemd user service.

**2. Add it to your tailnet**

```sh
pocketewe login
```

Open the link it prints and approve the device. It then prints a QR code.

**3. Open it on your phone**

Scan the QR code with the camera, add the page to your home screen, and open it from there. Turn on notifications in Settings.

<p align="center">
  <img src="docs/screenshots/install.webp" width="640" alt="A terminal: just install checks Go, Bun, herdr and systemd, builds and starts the service; pocketewe login prints a Tailscale sign-in link, then the app's address as a QR code with three steps for the phone.">
</p>

Something off? `pocketewe status` shows the service, the sign-in and the address, and `just doctor` re-checks the tools. If HTTPS certificates are off for your tailnet, both `status` and `login` say so.

## What it does

- **One calm list.** Agents waiting on you come first, then finished, working and idle. Each row says what's happening in plain words: "Wants to run a command", "Asks: staging or dev first?", "Finished · PR #48 is ready".
- **Approve with the facts in front of you.** For Claude Code, Codex and Antigravity you see the whole command, the diff, the file or the link, then one button per choice that says what it does.
- **Answer their questions.** For Claude Code, one step per question, room for your own answer, and a review before anything is sent. Codex's and Antigravity's questions get a button per choice.
- **Push notifications** when an agent gets blocked, with the app closed and the phone locked. Each one names the agent (`[cdx] Format order dates`) and shows the command or question. A command can be answered right there (Allow once or Don't allow, never Always allow) when all of it fits in the notification; for Antigravity, only once its session confirms the command on screen.
- **One quiet "Finished" notification**, if you turn it on, instead of one per agent. It lists every agent that finished and that you haven't looked at, the ones that ask you something first, and buzzes at most every 15 minutes, or 5 for an agent that asks. While you're at the computer it waits.
- **Read what it said.** The agent's whole last message, at reading size. When it ends by asking for something, with or without a question mark, the ask shows in full with Go ahead and a button per choice it offers; each fills in your reply, to send as is or add to.
- **Send screenshots.** Pick one or more images with the message. Each is saved on the computer, and the message tells the agent where to find it. Claude Code, Codex and Antigravity all read them.
- **Line up the next task.** A message to a busy agent waits on the server and goes out when the agent is done.
- **Start new agents** in any herdr workspace, with a task to begin on.
- **The terminal is a tap away**, even in the middle of a question: as on the desktop, unwrapped (or wrapped, your choice), pinned to the bottom, with a key bar and a field to type into it.
- **Tab names**, if you want them (`--name-tabs`): each herdr tab is named after its agent's session (Claude Code, Codex and Antigravity), with a tag for the agent in front (`[cc]`, `[cdx]`, `[agy]`, `[grk]`), while the tab still has a default name. Tabs you named yourself are left alone.

### When you get a button

The same rule holds for every agent: **an action needs its context**. The app offers a button only when it can show you both whole: the choice, and what it acts on.

| The agent wants | You see | You can tap |
| --- | --- | --- |
| To run a command | The whole command, and where it runs | Allow once, its other choices, Don't allow |
| To change a file, read outside the project, or open a web page | The diff, the path or the URL | The same |
| An answer | The whole question | A button per choice, or your own answer |
| Anything the app can't read whole | The agent's screen | Keys and the terminal |

A notification is smaller, so it gets Allow once and Don't allow only when the whole command fits in it and it's certain which agent asks. A prompt from an agent or a version the app hasn't met starts in the last row, not with a guess.

### Who is asking

An agent can start others, and any of them can ask while the rest work on. For Claude Code, the app shows where a question came from: your prompt, the workflow and its phase, the subagent and its task, what it said just before it asked, and the folder its command runs in. When several ask at once, each gets a row in the list and an alert of its own, and they're answered in the order the agent shows them. A note with Don't allow goes to the subagent that asked.

pocketewe works this out from the prompt on screen and the session's own files. When two agents ask for the same thing, or the files don't have the call yet, that isn't enough, and the app says it can't tell. Claude Code's own hook knows, so there is an integration for it:

```sh
pocketewe integration install     # also: status, uninstall
```

It puts a small script in Claude Code's `hooks/` folder and one `PermissionRequest` entry in its `settings.json`; the rest of the file stays as it is, with a copy beside it. The script tells the pocketewe on this computer which agent asks and for what, over a socket only you can open. It never answers for you, Claude Code doesn't wait for it, and nothing it passes on is written to disk. It also tells the app to look at the screen when herdr still takes the agent for working, which happens in a named session whose subagents ask in the background. Sessions that are open pick it up by themselves. Install it again if you move the `pocketewe` binary.

## How it works

```
 phone (installed web app)  ──HTTPS, inside your tailnet──▶  pocketewe (one Go binary, its own tailnet device)
                                                                │  herdr's socket API
                                                                ▼
                                                           herdr, on the same machine
```

- **One binary**, a Go server with the Svelte app built in, running next to herdr.
- **Its own tailnet device.** It embeds Tailscale ([`tsnet`](https://tailscale.com/kb/1244/tsnet)) and serves `https://pocketewe.<your-tailnet>.ts.net` with Tailscale's certificate. Nothing listens on localhost or your LAN.
- **Identity from Tailscale.** Only the tailnet user who signed the device in can use it, unless you allow others.
- **Reads herdr, not your terminal.** Agent states and screens come from herdr's socket. For Claude Code, Codex and Antigravity it also reads the session files (read-only), for plain-words status, the steps taken, the title and the exact command behind a prompt.

## Configure

| Command | |
| --- | --- |
| `pocketewe status` | The service, the tailnet sign-in, the address, and when the sign-in expires. |
| `pocketewe qr` | The app's address as a QR code, for another phone. |
| `pocketewe login` / `logout` | Sign the device in to your tailnet, or remove it. |
| `pocketewe install -- <flags>` / `uninstall` | Reinstall the service with server flags, or remove it. |

| Server flag | |
| --- | --- |
| `--allow user@example.com` | Another tailnet user (or a `tag:`) who may control agents. |
| `--reader user@example.com` | Someone who may look but not send anything. |
| `--kinds claude,codex,agy,grok` | The agent kinds the app may start. |
| `--claude-config-dir DIR` | Another Claude Code config dir to read transcripts from, for a second account. |
| `--codex-home DIR` | Where Codex keeps its threads (default `$CODEX_HOME`, then `~/.codex`). |
| `--agy-home DIR` | Where Antigravity keeps its sessions (default `~/.gemini/antigravity-cli`). It needs herdr's integration for it: `herdr integration install antigravity-cli`. |
| `--name-tabs` | Name herdr tabs after their agents' sessions, as above. |
| `--usage-log` | Keep a private log of how you use the app, and show a Feedback button on every screen. See below. |
| `--shipped-feed URL` | Show a Shipped tab next to Agents, read from a feed on your computer. See below. |
| `--read-only` | Refuse every input; only read herdr. |

Logs: `journalctl --user -u pocketewe`.

### A log of your own use

`--usage-log` is for improving the app from how you really use it. It is off unless you set it, records only the node's owner, and stays on the computer, in two files in `~/.local/state/pocketewe/` that only you can read:

- **`feedback.jsonl`**: what you write with the Feedback button, which is on every screen. Each note carries what was on that screen, the question it was asking, and your last 30 actions. One written with no connection waits on the phone.
- **`usage.jsonl`**: the screens you open, what you tap, how long you type, and **the messages and answers you send, as written**. What you type into the terminal isn't kept, only its length, since that can be a password. It moves to `usage.1.jsonl` at 20 MB, replacing the last one.

### A Shipped tab

`--shipped-feed http://127.0.0.1:7411/api/shipped` adds a switch to the main screen, `[Agents | Shipped]`. Shipped lists what you merged today, yesterday and over 7 days, and copies a standup. pocketewe doesn't work any of that out: it reads the feed on the computer, checks its shape, and shows it. The phone never talks to the feed. Without the flag there is no switch.

The feed answers `GET` with JSON:

```json
{
  "fetched": "2026-01-15T16:30",
  "error": "",
  "periods": [
    {
      "key": "today",
      "label": "Today",
      "count": 4,
      "groups": [
        {
          "title": "Rate limiting for the public API",
          "note": "2 PRs · In progress",
          "tone": "plan",
          "items": [
            { "title": "Add a token bucket per API key", "ref": "api#412", "url": "https://…/pull/412", "at": "2026-01-15T15:48", "note": null }
          ]
        }
      ]
    }
  ],
  "standup": "Yesterday\n- …\n\nToday\n- …\n\nBlockers\n- None"
}
```

- **Times** (`fetched`, `at`) are the computer's local time to the minute, or RFC 3339 with an offset.
- **`periods`** are the chips, in order; `key` is `today`, `yesterday` or `week` (others are shown too, with dates). `count` is the chip's number.
- **`tone`** is `plan`, `kind` or `reviewed`, and only changes a heading's colour; any other is plain. `note` (group or item) is a short fact, or empty.
- **`url`** must be `http` or `https`; the row opens it.
- **`error`** is empty or null when all is well. Set with periods, it is shown above them, as when the feed's own source is down. A feed that doesn't answer, or answers with something else, gets a plain message and a Try again button.

`just dev` serves a made-up feed (`internal/fakeherdr/testdata/shipped.json`).

### Moving from herdr-pocket

The command, the service, the state folder and the tailnet name all changed. Moving the state folder keeps the sign-in, the audit log and your phone's settings on the server:

```sh
herdr-pocket uninstall
mv ~/.local/state/herdr-pocket ~/.local/state/pocketewe
just install    # in an updated checkout
pocketewe qr
```

If the old service ran with server flags, set them again with `pocketewe install -- <flags>`.

The app's address changes with the name, so add it to your home screen again from the QR code, turn notifications back on, and remove the old one.

## Security

Read this before you `--allow` anyone.

- **Tailnet only.** The app is served only on its tailnet device, and the server refuses to run if Tailscale Funnel is on for it.
- **Every request is checked** against Tailscale's identity for the device that sent it. Only the owner, plus anyone you `--allow`, can send input. Tagged devices are refused unless listed.
- **Sending input to an agent is close to shell access.** The server has no run-a-command method and only calls herdr's typed methods (prompt, answer, send keys, start an agent, and with `--name-tabs`, rename a tab). But typing into an agent, or into a shell pane, can run anything it can. Allow only people you'd hand your terminal to.
- **Answers are checked against the screen.** Before it sends an option, the server re-reads the agent's screen and checks the question is still the one you saw. Your own answer to a question is typed one step at a time, with the screen checked after each.
- **Changes come only from the app's own origin**: over its WebSocket, or the two plain HTTP endpoints that answer from a notification and take an image. Every other endpoint is read-only.
- **Images you send are kept for a week** in `~/.local/state/pocketewe/uploads/`, readable only by you. The app redraws each one before it leaves the phone, so a photo's location and camera details don't go with it. Only PNG and JPEG are taken, up to 10 MB. An agent outside auto mode may ask before reading one, because the folder is outside its project.
- **Push payloads carry a little of what the agent said**: the command it wants to run, the question it asks, or the start of its final message, plus its name and session title. They are encrypted for your phone ([RFC 8291](https://www.rfc-editor.org/rfc/rfc8291)), so the push service sees only their size and timing.
- **Every action is audited** to a private log in `~/.local/state/pocketewe/`: who, when, what and a hash of the text, never the text itself. Only [`--usage-log`](#a-log-of-your-own-use), if you turn it on, keeps what you send.

## Develop

```sh
just          # the recipes
just dev      # a fake herdr with nine made-up agents, the server, and vite on http://127.0.0.1:5173
just test     # Go tests (race) and the web tests
just lint     # go vet and svelte-check
```

`just dev` never touches your real herdr: fake-herdr listens on its own socket and plays a short script of changes, including Claude Code's question dialog.

## Status

Built for and used on an Android phone (Pixel, Chrome). iOS should work as a standard web app but hasn't been tested. Claude Code's pick-several questions and questions with previews, and any dialog the app can't read whole, still fall back to the dialog, the key bar and the terminal. herdr doesn't say which thread a Codex agent is on, so pocketewe finds it by its name in the terminal title; until Codex names the thread, only the screen is read.

The story behind it: [pocketewe: Answering My Coding Agents From My Phone](https://tsoporan.com/blog/herdr-pocket-coding-agents-on-my-phone/).

## Licence

[MIT](LICENSE)
