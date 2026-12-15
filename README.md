# Dhaara

*Dhaara (धारा): a stream, a current; continuous flow, like a river.*

Dhaara keeps a folder in step between your computers, Google Drive and an
Android phone. It also copies single files and folders to and from Drive.
You check first and change later: `dhaara status` shows what would happen
everywhere, and `dhaara apply` does it.

It is a single Go binary with no third-party code (standard library only).

```
$ dhaara status
music  ~/Music <-> drive:Music  (two-way)
  phone:/sdcard/Music  (follows Drive, files from ~/Music)
  here <-> Drive: upload 4
  phone:/sdcard/Music: copy 4
Nothing was changed. Details: dhaara status -v    Apply: dhaara apply
```

## Features

- **Set up once, then two commands.** A *pairing* names a local folder, a
  Drive folder and any phones. `status` checks all of them and changes
  nothing; `apply` checks again, shows the plan, asks once, then does
  everything in order.
- **Two-way or follow-only per computer.** A two-way computer sends its
  changes to Drive and takes Drive's. A follow-only computer only takes
  Drive's changes. Renames are moves on Drive, not new uploads. A file
  changed on both sides is a conflict and is left alone.
- **Android phones over adb.** USB or wireless debugging. Files come from
  the computer's copy, so nothing is downloaded from Drive. Each one is
  checked by MD5 on the phone before it's put in place, and Android is asked
  to index it, so music players list it right away.
- **Copy single files and folders.** `dhaara copy ~/report.pdf drive:Work/`
  works both ways, skips files that are already there, and asks before
  replacing anything. `ls`, `link` and `share` cover the rest.
- **Nothing is lost.** Removals go to Drive's trash or your desktop
  trash. A follower removes a file only if that exact version (path and
  MD5) is on a shared *removed list*, so files that only ever existed on a
  phone are never touched.
- **Built for flaky networks.** Uploads and downloads resume after Ctrl+C,
  a Wi-Fi drop or a sleeping laptop. Every file is checked against Drive's
  MD5, and every run ends with a full verify.
- **Fast checks.** Drive is read 8 folders at a time, and checksums are
  remembered by size and modified time. A full check of a 2,864-file music
  library, covering the laptop, Drive and a phone, takes about 11 s.
- **Least privilege.** It asks only for Drive's `drive.file` permission, so
  it can see and change only files it created, never the rest of your
  Drive.
- **Snapshots on Drive.** `dhaara snapshot Music` copies the whole folder
  on Drive itself. Nothing is downloaded.

## Install

```
go install github.com/snehilshah/dhaara/cmd/dhaara@latest
```

You need Go 1.25 or newer. The binary lands in `$(go env GOPATH)/bin`;
`dhaara --version` shows the release. It runs on Linux and uses
`gio trash` and `systemd-inhibit` when they're available. Phones also need
`adb`.

## Setup (once)

dhaara uses your own Google Cloud project, so your files never pass
through anyone else's app.

1. Create a project at https://console.cloud.google.com/ and enable the
   **Google Drive API**.
2. In **Google Auth Platform**, set up the consent screen (External) and
   **Publish app**. In Testing mode the sign-in expires every 7 days.
3. Create an OAuth client of type **Desktop app**. Download its JSON and
   save it as `~/.config/dhaara/client_secret.json`.

The first run opens a browser to sign in. Google warns that the app is
unverified: click Advanced, then continue. That's expected for a personal
app.

Use the **same** `client_secret.json` on every computer. `drive.file`
access belongs to the app, so a new project can't see files the old one
created. If you hit sign-in errors, see
[Google setup problems](docs/GUIDE.md#google-setup-problems).

## Quick start

```
# This laptop: two-way between ~/Music and Drive
dhaara add music ~/Music drive:Music

# A phone that follows Drive (connected over USB or wireless debugging)
dhaara add music phone:/sdcard/Music

# Another computer that only takes Drive's changes
dhaara add music ~/Music drive:Music --follow

# Day to day, on any of them
dhaara status        # what would change everywhere; changes nothing
dhaara apply         # check again, show the plan, ask, then do it
```

Single files and folders, with no pairing needed:

```
dhaara copy ~/report.pdf drive:Work/            # upload into Work (a trailing / means "into")
dhaara copy ~/report.pdf drive:Work/final.pdf   # upload under a new name
dhaara copy drive:Work/report.pdf ~/Downloads/  # download
dhaara ls -l drive:Work                         # list, with sizes and times
dhaara link drive:Work/report.pdf               # its address (stays private)
dhaara share drive:Work/report.pdf              # anyone with the link can view (--off to undo)
```

## Commands

| Command | What it does |
|---|---|
| `add NAME LOCAL drive:PATH [--follow]` | set up a pairing on this device |
| `add NAME phone:/sdcard/DIR [--serial S]` | add a phone that follows Drive |
| `forget NAME [phone:DIR]` | remove a pairing or a phone; no files are touched |
| `status [NAME] [-v] [--exit-code]` | check everything and save a plan; changes nothing |
| `apply [NAME] [--yes] [--allow-many-removals]` | carry out the plan |
| `copy SRC... DST [--replace] [--dry-run]` | copy files or folders to or from Drive |
| `ls [-l] [drive:PATH]` | list a Drive folder |
| `link drive:PATH` | print a file's Drive address |
| `share [--off] drive:PATH` | turn "anyone with the link can view" on or off |
| `snapshot DRIVE_FOLDER` | full copy of a Drive folder, made on Drive |

Run `dhaara help` for every option. See the [guide](docs/GUIDE.md) for
how each place behaves, the safety rules, exclusions, file locations and
exit codes.

## Watching Drive videos on Android in full quality

This is separate from dhaara. When mpv opens a Drive video link, it
usually gets Drive's lower-quality web copy. The script in
[`extras/mpv-android`](extras/mpv-android) makes mpv on Android play the
original file instead, with every audio and subtitle track and with
seeking. It works for any file shared "anyone with the link": paste the
link into mpv's **Open URL**.

## Roadmap

Next up: version history and restore, phone edits flowing back, Drive's
change feed for near-instant checks, and a playlist for whole shared
folders. See [docs/ROADMAP.md](docs/ROADMAP.md) for the list and
[docs/PLAN.md](docs/PLAN.md) for the design. Changes per release are in
[CHANGELOG.md](CHANGELOG.md).

## Development

```
go build ./cmd/dhaara
go test -race ./...
```

The tests run against an in-process fake Drive. It injects errors, dropped
connections, half-stored chunks, lost replies, stalls, expired sessions
and corrupted checksums.

```
cmd/dhaara/          the command: options, help, exit codes
internal/engine/     pairings (status, apply), sync, follow, phone, copy, ls, link, snapshot
internal/gdrive/     Google sign-in, Drive API calls, retries and pacing
internal/adb/        file operations on an Android phone through adb
internal/exclude/    exclusion patterns
internal/term/       terminal output and the live progress line
internal/platform/   OS bits: sleep inhibit, free space, trash, private files, locks
```

## License

[MIT](LICENSE)
