# Changelog

Each release is installed with
`go install github.com/snehilshah/dhaara/cmd/dhaara@VERSION`.

## Unreleased

- Maintenance: tests run on GitHub Actions (Go 1.25 and the newest Go),
  code tidied with `go fix` and staticcheck, and `.gitignore` guards the
  secret files.

## v0.2.1 (2026-12-15)

Songs copied to a phone show up in music players right away.

- Since Android 11, Android's media index hides files copied over adb until
  it scans them, so new songs were missing from music players (#1). After
  copying or moving files, `apply` now asks Android once to scan the phone's
  folder, which takes a second or two and changes no file, then checks that
  nothing is still hidden. Files Android still hides are listed as
  `NOT INDEXED`, and the run ends with problems.
- `status` lists files on the phone that Android hides from an earlier copy
  (`index on the phone ...`), and `apply` has them scanned without copying
  them again.
- The `Phone:` summary counts only the moves, removals and copies that
  worked.
- Docs for open-sourcing: a new README, the detailed
  [guide](docs/GUIDE.md), this changelog, a [roadmap](docs/ROADMAP.md) and
  an MIT license.
- `extras/mpv-android`: an mpv script that plays the original file behind
  a shared Google Drive link on Android, at full quality and with seeking.

## v0.2.0 (2026-12-07)

Copy single files and folders, with no pairing needed.

- `dhaara copy SRC... DST`: exactly one side starts with `drive:`.
  - A destination ending in `/` means "into this folder"; without it, the
    destination is the exact new name. Running a command twice never
    creates `Work/Work`.
  - A file with the same contents is skipped. One with different contents
    is listed and asked about (`--replace` says yes), and the old copy goes
    to the trash.
  - Exclusions apply inside copied folders and are listed. A file named on
    the command line is always copied.
  - When `copy` creates a folder at the top of My Drive, it warns that a
    same-named folder made on Drive's website is a different one.
- `dhaara ls [-l]`, `dhaara link`, `dhaara share [--off]`.
- `upload` and `download` are retired; they print the matching `copy`
  command.

## v0.1.0 (2026-11-24)

Pairings: set up a folder once, then `dhaara status` and `dhaara apply`.

- `add` and `forget` set up pairings per device, in
  `~/.config/dhaara/config.json`.
- One `status` checks here, Drive and every phone of a pairing. One `apply`
  does it all in order: here and Drive first, then each phone. The phone
  is planned against Drive as the first stage will leave it, so one
  `apply` is enough.
- `apply` checks again and marks anything new since the last `status`.
  `apply --yes` does exactly what the last `status` saved, without asking.
- The removal guards for every stage are checked before anything runs. A
  phone that isn't connected is skipped; the rest still happens.
- A pairing stays tied to the Drive folder it was set up with.
- Folders that already synced carry on where they were, with no first
  sync and nothing read again.
- `status -v` shows every step. `status --exit-code` exits with 3 when
  changes are pending.
- Unknown commands are errors (`dhaara FOLDER` no longer uploads).
- `sync`, `pull`, `phone` and `pending` are replaced, and running them
  says what to use instead:

| Before | Now |
|---|---|
| `dhaara sync ~/Music`, then `dhaara phone Music` | `dhaara add` once, then `dhaara status` |
| `dhaara pending` | `dhaara status -v` |
| `dhaara apply` after each check | `dhaara apply`, once |
| `dhaara pull Music ~/Music` | `dhaara add music ~/Music drive:Music --follow` once, then `status` / `apply` |

## v0.0.4 (2026-11-23)

Faster checks, and only one run at a time may change a Drive folder.

- Checks are about 2.5× faster. Drive is read up to 8 folders at a time,
  and each folder only once per run; before, an apply read every folder
  three times. The final check after changes still reads Drive afresh.
- On a 51-folder, 2,864-file library, a sync check went from 27 s to 10 s
  and a phone check from 29 s to 11 s.
- `apply`, `upload`, `download` and `snapshot` lock the Drive folder they
  change. A second run stops at once, changes nothing and keeps its plan.
- Plans saved by earlier versions aren't applied; run the check again.

## v0.0.3 (2026-10-26)

Check first, apply later, like `apt update` and `apt upgrade`.

- `sync`, `pull` and `phone` only check and save a pending plan.
- `pending` shows it, and `apply` shows it, asks, and does only the steps
  that still match exactly.
- Without a terminal, `apply` needs `--yes`. A refused or stopped apply
  keeps the plan.

## v0.0.2 (2026-10-26)

First public release.

- `sync` (two-way with Drive), `pull` (follow Drive on another computer),
  `phone` (follow Drive on an Android phone over adb) and `snapshot` (a
  full copy made on Drive).
- `upload` and `download`: resumable, MD5-checked transfers.
- The command moved to `cmd/dhaara`, so the install path changed from
  v0.0.1.
