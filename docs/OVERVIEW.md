# Dhaara: what's built

*Status on 2026-12-07. Released: v0.2.0, which adds `copy`, `ls`, `link`
and `share` and retires `upload` and `download`.*

Dhaara keeps a folder in step between this computer, Google Drive, other
computers and an Android phone. It also copies single files and folders to
and from Drive. It uses only Go's standard library, so there is no
third-party code.

---

## At a glance

| You want to... | Command |
|---|---|
| Set up a folder once | `dhaara add music ~/UpdateMusic drive:UpdateMusic` |
| Add the phone to it | `dhaara add music phone:/sdcard/UpdateMusic` |
| See what would change everywhere | `dhaara status` (`-v` for every step) |
| Make those changes | `dhaara apply` |
| Upload a file | `dhaara copy ~/report.pdf drive:Work/` |
| Download a file | `dhaara copy drive:Work/report.pdf ~/Downloads/` |
| See what's on Drive | `dhaara ls -l drive:Work` |
| Get a link | `dhaara link drive:Work/report.pdf` |
| Let anyone with the link view it | `dhaara share drive:Work/report.pdf` (`--off` to stop) |
| Full copy of a Drive folder, made on Drive | `dhaara snapshot UpdateMusic` |

---

## 1. Pairings: set up once, then two commands (v0.1.0)

A **pairing** names a folder here and a folder on Drive that are kept in
step, plus any phones that follow Drive. You set it up once per device; it
is saved in `~/.config/dhaara/config.json`.

```
dhaara add music ~/UpdateMusic drive:UpdateMusic             # this laptop: two-way
dhaara add music phone:/sdcard/UpdateMusic                   # the phone follows Drive
dhaara add music ~/UpdateMusic drive:UpdateMusic --follow    # the Vostro: only takes Drive's changes
```

After that, day to day:

```
dhaara status      # checks here, Drive and the phone; changes nothing
dhaara apply       # checks again, shows the plan, asks once, then does it all in order
```

**Your setup today:** the `music` pairing exists on this laptop, with
`~/UpdateMusic`, `drive:UpdateMusic` and `phone:/sdcard/UpdateMusic`. The
Vostro hasn't been set up yet.

**Edits made on the phone** (such as lyrics Geet saves into a song) show as
conflicts and are left alone. Until the two-way phone is built, bring one
over by copying the phone's version to this laptop; the next `apply` sends
it to Drive and the phone then matches.

### How it behaves

- **One plan, in order.** `apply` first brings this laptop and Drive in
  step, then the phone. The phone is planned against Drive *as the first
  step will leave it*, so one `apply` is enough: you never check the phone
  again after a sync.
- **`status` never changes anything.** It always lists removals; `status -v`
  lists every step.
- **Interactive `apply` checks again first** and marks anything new since
  your last `status`, so you always say yes to what will actually happen.
- **`apply --yes`** does exactly what the last `status` showed, without
  asking. Anything that changed since is skipped and listed.
- **A phone that isn't connected** is shown as "not checked" and skipped;
  everything else still happens.
- **Removal guard:** if any stage would remove more than a quarter of a
  place's files (and at least 20), `apply` stops *before doing anything*,
  unless you add `--allow-many-removals`.
- **Pinned to its Drive folder:** a pairing remembers the exact Drive
  folder it was set up with. If the path ever leads to a different folder
  (say, another folder with the same name), `status` stops and says so.
- **`dhaara forget music`** (or `forget music phone:/sdcard/UpdateMusic`)
  removes the setup. No files are touched, and adding it again carries on
  where it was.
- **Scripts:** `status --exit-code` exits with 3 when changes are waiting.

### The rules each place follows

| Place | What happens there |
|---|---|
| This laptop (two-way) | New and changed files go to Drive; deleted ones go to Drive's trash; renames are moves on Drive, not new uploads. Changes made on Drive by another two-way laptop come back. A file changed on both sides is a **conflict** and is left alone. |
| Vostro (`--follow`) and the phone | Only take Drive's changes and never send anything back. A file is removed or replaced only if that exact old version (path and MD5) is on Drive's **removed list**. Anything else that exists only there, such as a phone recording or a file Geet edited, is kept and shown as a conflict. |

Phone files are copied from this laptop's copy, over USB or wireless
debugging; nothing is downloaded from Drive. A file is sent only when the
laptop's copy matches Drive's MD5. Each one lands under a temporary name,
is checked on the phone, and only then is renamed into place.

---

## 2. Single files and folders (v0.2.0)

No pairing needed. Exactly one side starts with `drive:`.

```
dhaara copy ~/report.pdf drive:Work/                upload into Work (made if missing)
dhaara copy ~/report.pdf drive:Work/final.pdf       ... under a new name
dhaara copy ~/a.pdf ~/b.pdf ~/Photos drive:Work/    several things into one folder
dhaara copy drive:Work/report.pdf ~/Downloads/      download into a folder
dhaara copy drive:Backup/Photos ~/Photos-restored   a folder, under a new name
```

- **The trailing `/` rule.** `drive:Work/` means "into Work". `drive:Work/final.pdf`
  means "exactly this name". This depends only on what you type, so the
  same command run twice never creates `Work/Work`. Aiming a file at an
  existing folder without the `/` is an error that tells you to add it.
- **Re-running is safe.** A file that's already there with the same
  contents is skipped.
- **Nothing is overwritten unasked.** If the other copy differs, dhaara
  lists it and asks; `--replace` answers yes. The old copy goes to the
  trash (Drive's, or this computer's), never over the edge.
- **`--dry-run`** shows what would happen.
- **Exclusions** apply inside copied folders, and the files left out are
  listed. A file named on the command line is always copied.
- **New top-level folders come with a warning.** dhaara can only see what
  it created, so a "Work" folder you made on Drive's website is a
  different folder. When dhaara creates one at the top of My Drive, it
  says so.

```
dhaara ls                         # top of My Drive (marks dhaara's own folders)
dhaara ls -l drive:Work           # sizes and modified times
dhaara link drive:Work/report.pdf # its address; stays private
dhaara share drive:Work/report.pdf          # anyone with the link can view it
dhaara share --off drive:Work/report.pdf    # not any more
```

`ls` and `link` print to standard output, so they can be piped or copied.

---

## 3. Faster checks (v0.0.4)

| On the music folder (2,864 files, 51 folders) | Before | Now |
|---|---|---|
| Check here ↔ Drive | 27.2 s | 10.2 s |
| Check the phone | 29.4 s | 10.6 s |
| One full `status` (here, Drive, phone) | about 57 s (two checks) | about 11 s |

How:
- Drive folders are read 8 at a time, and each folder only once per run;
  before, an apply read every folder three times.
- Checksums of local and phone files are remembered by size and modified
  time, so only new or changed files are read again.
- The final check after changes still reads Drive afresh.

---

## 4. Safety

- **Check first, change later.** `status` only reads; `apply` shows the
  plan and asks.
- **Nothing is deleted permanently.**
  - Drive removals go to Drive's trash, which keeps them 30 days.
  - Laptop removals go to the desktop trash.
  - Phone removals happen only after the file's MD5 is checked on the
    phone.
- **Every transfer is checked by MD5.** A bad upload is trashed and sent
  again. Downloads are written under a temporary name and only then moved
  into place.
- **Transfers resume.** Ctrl+C, a Wi-Fi drop or a sleeping laptop costs a
  retry, not the whole file.
- **One run at a time.** `apply`, `copy` (uploading) and `snapshot` lock
  the Drive folder they change. A second run stops at once, changes nothing
  and keeps its plan. This also means a snapshot can't be spoiled by a sync
  halfway through.
- **Limited Drive access.** dhaara asks only for `drive.file`, so it can
  see and change only files it created, never the rest of your Drive.
- **The sign-in no longer expires weekly.** The Google app was published
  on 2026-11-23, so the sign-in lasts unless it's revoked or goes unused
  for 6 months.

---

## 5. What changed from the old commands

| Old (v0.0.x) | Now |
|---|---|
| `dhaara sync ~/UpdateMusic`, then `dhaara phone UpdateMusic` | `dhaara status` |
| `dhaara pending` | `dhaara status -v` |
| `dhaara apply`, after each check | `dhaara apply`, once |
| `dhaara pull UpdateMusic ~/UpdateMusic` (Vostro) | `dhaara add ... --follow` once, then `status` / `apply` |
| `dhaara ~/Reports` / `dhaara upload ~/Reports` | `dhaara copy ~/Reports drive:Reports` |
| `dhaara download Reports ~/x` | `dhaara copy drive:Reports ~/x` |

The old commands now print what to use instead. A mistyped command such as
`dhaara stauts` is an error; before, it would have tried to upload a folder
called "stauts".

---

## 6. Where things live

| What | Where |
|---|---|
| Google sign-in | `~/.config/dhaara/client_secret.json`, `token.json` |
| Pairings | `~/.config/dhaara/config.json` |
| Exclusions for every folder | `~/.config/dhaara/exclude` (one pattern per line; yours has `*.txt`) |
| Pending plans | `~/.local/state/dhaara/plans/` |
| Remembered checksums, resume data | `~/.local/state/dhaara/` |
| Logs | `~/.local/state/dhaara/logs/` |
| The removed list (shared by all devices) | `dhaara data/` in My Drive |

---

## 7. Not built yet

From `docs/PLAN.md`, in order:

1. **History and restore.**
   - Replaced and removed files go to `UpdateMusic history/<date>/`
     instead of Drive's 30-day trash.
   - Each apply writes a small restore point.
   - New commands: `restore`, `prune`, and a `backup --full` that is
     skipped when nothing changed.
2. **Edits on the phone flow back.**
   - A two-way phone, so Geet's lyric edits reach the laptop and Drive.
   - `dhaara resolve music PATH --keep here|drive|phone` settles a
     conflict; the losing copy goes to history.
3. **Even faster checks.** Drive's change feed: a check where nothing has
   changed costs one request.
4. **Streaming to mpv on the phone in full quality.**
   - `dhaara serve` and `dhaara playlist` stream through a service account
     that sees only the folders you share with it.
   - This waits on creating that account.
5. **Polish:** `doctor` and `login`, `--json` output, shell completion.
6. **A runner on Google's side** (deferred), to start a long Drive job and
   shut the laptop.
