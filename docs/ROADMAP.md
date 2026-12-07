# Roadmap

What's planned, roughly in order. The design behind each item is in
[PLAN.md](PLAN.md); what has shipped is in the
[changelog](../CHANGELOG.md).

## 1. History and restore (v0.3.0)

- Files replaced or removed on Drive move to
  `<folder> history/<date>/` instead of Drive's 30-day trash. A move copies
  no bytes.
- Each apply that changes Drive writes a small restore point: path, file
  ID, MD5 and size of every file.
- `dhaara restore NAME [PATH] --at POINT [--to DIR]` brings back an old
  version through a reviewed plan, and normal sync carries it everywhere.
- `dhaara prune NAME --keep 90d|N` clears history no kept restore point
  needs.
- `dhaara backup NAME --full`: today's snapshot, skipped when nothing has
  changed.

## 2. Edits on every device (v0.3.0)

- Every place remembers the last version it agreed on (its *base*), so
  dhaara can tell "changed here" from "changed there" for phones and
  follow-only computers too, not only for two-way computers.
- `--two-way` phones: edits made on the phone (for example lyrics a
  music app saves into a song) come back to the computer and Drive, after
  review.
- `dhaara resolve NAME PATH --keep here|drive|phone` settles a conflict.
  The losing copy goes to history, so it can be restored.
- Conflicts are shown with each copy's size and date.

## 3. Drive's change feed

- Keep an index of the Drive folder and ask Drive only "what changed
  since?". A check where nothing changed costs one or two requests instead
  of about 50.

## 4. Playlists for shared folders

- `dhaara playlist <shared folder link>` writes an `.m3u` with one
  full-quality address per video, for mpv on a phone or a computer. Single
  videos already work with [extras/mpv-android](../extras/mpv-android).

## 5. Polish

- `dhaara doctor` (checks sign-in, Drive access, adb and the phone) and
  `dhaara login`.
- `--json` output for scripts, and shell completion.
- Batched Drive requests, and a warning for names that clash only by case
  on a phone.

## Later

- **A runner on Google's side** for Drive-only jobs (full backups,
  restore, prune). You start a job and close the laptop, then check later
  whether it ran. Jobs are already designed as files of Drive-only steps
  so a runner can pick them up.

## Left out on purpose

- Watch mode: changes would happen without review.
- Keeping both copies on a name collision.
- Phones falling back to downloading from Drive automatically.
