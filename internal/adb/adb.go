// Package adb runs file operations on an Android phone through adb. Commands
// run in the phone's own shell (toybox); file names go to it on standard
// input, one per line, never inside a command, so no name can be mistaken
// for a command.
package adb

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/snehilshah/dhaara/internal/gdrive"
)

// File is one file on the phone.
type File struct {
	Size    int64
	MtimeNs int64
}

// Move renames From to To (paths inside Root).
type Move struct{ From, To string }

// Push copies Local to Rel on the phone; MD5 is checked on the phone.
type Push struct {
	Local, Rel, MD5 string
}

// Size is the local file's size (0 if it can't be read).
func (p Push) Size() int64 {
	if fi, err := os.Stat(p.Local); err == nil {
		return fi.Size()
	}
	return 0
}

// Device is one phone folder reached through adb.
type Device struct {
	ADB      string // the adb program
	Serial   string // which phone, as "adb devices" lists it; "" when only one is connected
	Root     string // folder on the phone, like /sdcard/Reports
	PartName string // name for a copy in progress, like ".app-push.part"
	// IsPart reports whether a file name is a leftover copy in progress;
	// List leaves those out.
	IsPart func(name string) bool
	// SharedStorage is where Android's media index looks, as a real path.
	// "" means /storage/, as on a phone; tests change it.
	SharedStorage string
}

// Music players and galleries don't read folders: they read Android's media
// index (MediaStore). Since Android 11, a file written over adb is entered
// there as "pending", hidden from apps and with no title or artist, and it
// stays that way until something asks Android to scan it. MediaIndex finds
// such files, and Scan asks Android to scan the folder. A scan reads only
// files that are new or held back, and only their tags; it never changes a
// file.

// MediaIndex is what Android's media index says about the folder.
type MediaIndex struct {
	Skipped string   // why Android can't be asked (an old Android, a folder outside shared storage); "" when it can
	Hidden  []string // files (paths inside Root) that Android holds back from apps
}

// mediaBase returns the folder's real path, which is how Android's media
// index names files (/storage/emulated/0/..., never /sdcard/...). base is
// "" when the folder doesn't exist yet; skipped says why Android can't be
// asked.
func (a *Device) mediaBase(ctx context.Context) (base, skipped string, err error) {
	out, err := a.shell(ctx, "cd "+shellQuote(a.Root)+" 2>/dev/null || exit 0; pwd -P; getprop ro.build.version.sdk 2>/dev/null; true", "")
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	base = strings.TrimSpace(lines[0])
	if base == "" {
		return "", "", nil
	}
	if !strings.HasPrefix(base, cmp.Or(a.SharedStorage, "/storage/")) {
		return "", "the folder isn't in the phone's shared storage, which is all Android's media index covers", nil
	}
	sdk := ""
	if len(lines) > 1 {
		sdk = strings.TrimSpace(lines[1])
	}
	if n, err := strconv.Atoi(sdk); err != nil || n < 30 {
		return "", "the phone runs Android 10 or older (API level " + cmp.Or(sdk, "unknown") + ")", nil
	}
	return base, "", nil
}

// MediaIndex lists the files in the folder that Android's media index holds
// back from apps. It changes nothing.
func (a *Device) MediaIndex(ctx context.Context) (MediaIndex, error) {
	base, skipped, err := a.mediaBase(ctx)
	if err != nil || base == "" {
		return MediaIndex{Skipped: skipped}, err
	}
	// Android lists pending entries only to the app that wrote them, which
	// for files written over adb is the shell running this query.
	where := "is_pending=1 AND _data LIKE " + likePrefix(base+"/")
	out, err := a.shell(ctx, "content query --uri "+shellQuote("content://media/external/file?includePending=1")+
		" --projection _data --where "+shellQuote(where), "")
	if err != nil {
		return MediaIndex{}, err
	}
	hidden, err := parseHidden(out, base)
	return MediaIndex{Hidden: hidden}, err
}

// likePrefix is an SQL LIKE pattern, quoted, matching every path that
// starts with p.
func likePrefix(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `'`, `''`)
	return "'" + r.Replace(p) + `%' ESCAPE '\'`
}

// parseHidden reads the reply to the query in MediaIndex: one
// "Row: N _data=PATH" line per entry, or "No result found.".
func parseHidden(out, base string) ([]string, error) {
	out = strings.TrimSpace(out)
	if out == "No result found." {
		return nil, nil
	}
	if !strings.HasPrefix(out, "Row: ") {
		return nil, errors.New("the phone answered: " + firstLines(out))
	}
	var hidden []string
	for line := range strings.Lines(out) {
		_, p, ok := strings.Cut(strings.TrimRight(line, "\n"), " _data=")
		if !ok || !strings.HasPrefix(line, "Row: ") {
			continue // the rest of a name with a line break in it
		}
		if rel, ok := strings.CutPrefix(p, base+"/"); ok && filepath.IsLocal(rel) {
			hidden = append(hidden, rel)
		}
	}
	slices.Sort(hidden)
	return hidden, nil
}

// Scan asks Android to scan the folder, so its media index lists every file
// in it. skipped says why Android wasn't asked.
func (a *Device) Scan(ctx context.Context) (skipped string, err error) {
	base, skipped, err := a.mediaBase(ctx)
	if err != nil || base == "" {
		return skipped, err
	}
	out, err := a.shell(ctx, "content call --uri content://media --method scan_file --arg "+shellQuote(base), "")
	if err != nil {
		return "", err
	}
	// The reply is "Result: Bundle[...]"; what's inside differs between
	// Android versions, so only the start is checked.
	if !strings.HasPrefix(strings.TrimSpace(out), "Result:") {
		return "", errors.New("the phone answered: " + firstLines(out))
	}
	return "", nil
}

// firstLines shortens an error from the phone (often a Java stack) for the
// user.
func firstLines(s string) string {
	lines := strings.SplitN(strings.TrimSpace(s), "\n", 3)
	s = strings.Join(lines[:min(len(lines), 2)], ": ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return cmp.Or(s, "no reply")
}

// adb runs adb with args, aimed at the chosen phone.
func (a *Device) adb(ctx context.Context, args ...string) *exec.Cmd {
	if a.Serial != "" {
		args = append([]string{"-s", a.Serial}, args...)
	}
	return exec.CommandContext(ctx, a.ADB, args...)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (a *Device) shell(ctx context.Context, script, stdin string) (string, error) {
	cmd := a.adb(ctx, "shell", "-T", script)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("adb shell: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func (a *Device) Check(ctx context.Context) error {
	out, err := a.adb(ctx, "get-state").CombinedOutput()
	state := strings.TrimSpace(string(out))
	if err != nil || state != "device" {
		msg := state
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return gdrive.Fatalf("no phone ready over adb (%s). Unlock the phone and accept \"Allow USB debugging\". "+
			"Over Wi-Fi: turn on Wireless debugging, then adb pair and adb connect. "+
			"With several devices, pick one with ANDROID_SERIAL=<serial>", msg)
	}
	return nil
}

func (a *Device) List(ctx context.Context) (map[string]File, error) {
	script := "cd " + shellQuote(a.Root) + " 2>/dev/null || exit 0; find . -type f -exec stat -c '%s %Y %n' {} +"
	out, err := a.shell(ctx, script, "")
	if err != nil {
		return nil, err
	}
	files := map[string]File{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		f := strings.SplitN(sc.Text(), " ", 3)
		if len(f) != 3 || !strings.HasPrefix(f[2], "./") {
			continue
		}
		size, err1 := strconv.ParseInt(f[0], 10, 64)
		mtime, err2 := strconv.ParseInt(f[1], 10, 64)
		rel := strings.TrimPrefix(f[2], "./")
		if err1 != nil || err2 != nil || !filepath.IsLocal(rel) {
			continue
		}
		if a.IsPart != nil && a.IsPart(path.Base(rel)) {
			continue
		}
		files[rel] = File{Size: size, MtimeNs: mtime * 1e9}
	}
	return files, sc.Err()
}

// lines runs a per-line script and returns one output line per input line.
func (a *Device) lines(ctx context.Context, body string, in []string) ([]string, error) {
	script := "cd " + shellQuote(a.Root) + " || exit 1; tab=$(printf '\\t'); " + body
	out, err := a.shell(ctx, script, strings.Join(in, "\n")+"\n")
	if err != nil {
		return nil, err
	}
	got := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(got) != len(in) {
		return nil, fmt.Errorf("unexpected reply from the phone (%d lines for %d files)", len(got), len(in))
	}
	return got, nil
}

func (a *Device) MD5(ctx context.Context, rels []string) (map[string]string, error) {
	got, err := a.lines(ctx, `while IFS= read -r f; do h=$(md5sum "./$f" 2>/dev/null) && h=${h#\\} && echo "${h%% *}" || echo ERR; done`, rels)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, rel := range rels {
		if len(got[i]) == 32 {
			out[rel] = got[i]
		}
	}
	return out, nil
}

func (a *Device) Remove(ctx context.Context, rels []string, md5s map[string]string) (map[string]bool, error) {
	in := make([]string, len(rels))
	for i, rel := range rels {
		in[i] = md5s[rel] + "\t" + rel
	}
	got, err := a.lines(ctx, `while IFS="$tab" read -r m f; do h=$(md5sum "./$f" 2>/dev/null); h=${h#\\}; `+
		`if [ "${h%% *}" = "$m" ] && rm -f "./$f"; then echo OK; else echo NO; fi; done`, in)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for i, rel := range rels {
		ok[rel] = got[i] == "OK"
	}
	return ok, nil
}

func (a *Device) Move(ctx context.Context, moves []Move) (map[string]bool, error) {
	in := make([]string, len(moves))
	for i, m := range moves {
		in[i] = m.From + "\t" + m.To
	}
	got, err := a.lines(ctx, `while IFS="$tab" read -r a b; do `+
		`if [ ! -e "./$b" ] && mkdir -p "$(dirname "./$b")" && mv "./$a" "./$b"; then echo OK; else echo NO; fi; done`, in)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for i, m := range moves {
		ok[m.From] = got[i] == "OK"
	}
	return ok, nil
}

func (a *Device) Push(ctx context.Context, p Push) error {
	part := path.Join(path.Dir(p.Rel), a.PartName)
	out, err := a.adb(ctx, "push", p.Local, path.Join(a.Root, part)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("adb push: %v: %s", err, strings.TrimSpace(string(out)))
	}
	got, err := a.lines(ctx, `while IFS="$tab" read -r m p t; do h=$(md5sum "./$p" 2>/dev/null); h=${h#\\}; `+
		`if [ "${h%% *}" = "$m" ] && mv -f "./$p" "./$t"; then echo OK; else rm -f "./$p"; echo NO; fi; done`,
		[]string{p.MD5 + "\t" + part + "\t" + p.Rel})
	if err != nil {
		return err
	}
	if got[0] != "OK" {
		return fmt.Errorf("the copy on the phone did not match (MD5); it was removed")
	}
	return nil
}

func (a *Device) RemoveEmptyDirs(ctx context.Context, rels []string) error {
	if len(rels) == 0 {
		return nil
	}
	rels = slices.Clone(rels)
	slices.SortFunc(rels, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b)) })
	rels = slices.Compact(rels) // deepest first, so parents empty out
	_, err := a.lines(ctx, `while IFS= read -r d; do rmdir "./$d" 2>/dev/null; echo .; done`, rels)
	return err
}
