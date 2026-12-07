package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/snehilshah/dhaara/internal/gdrive"
	"github.com/snehilshah/dhaara/internal/term"
)

// "dhaara copy" moves single files or folders between here and Drive, one
// way, nothing else: no pairing, nothing removed on the other side.
// Exclusions apply inside copied folders (and are listed); a file named on
// the command line is always copied.
//
// Where things land depends only on what was typed, never on what exists,
// so running the same command twice gives the same result:
//   - a destination ending in "/" (or drive: alone, or "." here) means
//     "into this folder, under the source's own name";
//   - otherwise the destination is the exact new path (a rename), and only
//     one source is allowed.
//
// A file already there with the same contents is skipped. One with
// different contents is replaced only after asking (or with --replace); the
// old copy goes to the trash (Drive's or this computer's).

// CopyOptions are the choices of "dhaara copy".
type CopyOptions struct {
	Replace bool
}

// Copy copies srcs to dst; exactly one side starts with "drive:". Results
// go to out, progress and questions to ui.
func Copy(ctx context.Context, cfg Config, ui *term.Console, out io.Writer, srcs []string, dst string, opt CopyOptions) error {
	up := strings.HasPrefix(dst, "drive:")
	for _, s := range srcs {
		if strings.HasPrefix(s, "drive:") == up {
			if up {
				return gdrive.Fatalf("both %s and %s are on Drive; copy goes between here and Drive", s, dst)
			}
			return gdrive.Fatalf("neither %s nor %s is on Drive (start Drive paths with drive:)", s, dst)
		}
	}
	key := sha256.Sum256([]byte("copy\x00" + strings.Join(srcs, "\x00") + "\x00" + dst))
	st, err := openState(filepath.Join(cfg.StateDir, "copy-"+hex.EncodeToString(key[:8])))
	if err != nil {
		return gdrive.Fatalf("cannot create state folder: %v", err)
	}
	defer st.Flush()
	if up {
		return copyUp(ctx, cfg, ui, out, st, srcs, dst, opt)
	}
	return copyDown(ctx, cfg, ui, out, st, srcs, dst, opt)
}

// into reports whether dst means "into this folder".
func into(dst string) bool {
	p := strings.TrimPrefix(dst, "drive:")
	return strings.HasSuffix(p, "/") || p == "" || p == "." || p == ".."
}

func copyUp(ctx context.Context, cfg Config, ui *term.Console, out io.Writer, st *State, srcs []string, dst string, opt CopyOptions) error {
	in := into(dst)
	dstPath := strings.Trim(strings.TrimPrefix(dst, "drive:"), "/")
	if dstPath != "" {
		if _, err := gdrive.SplitDrivePath(dstPath); err != nil {
			return gdrive.Fatalf("%v", err)
		}
	}
	if len(srcs) > 1 && !in {
		return gdrive.Fatalf("to copy several things, end the destination with / (like %s/)", strings.TrimRight(dst, "/"))
	}

	var files []*LocalFile
	dirSet := map[string]bool{}
	if in && dstPath != "" {
		dirSet[dstPath] = true // the folder things go into
	}
	targets := map[string]string{}
	for _, s := range srcs {
		abs, err := filepath.Abs(s)
		if err != nil {
			return err
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return gdrive.Fatalf("nothing at %s", abs)
		}
		target := dstPath
		if in {
			target = path.Join(dstPath, filepath.Base(abs))
		}
		if !gdrive.SafeName(path.Base(target)) {
			return gdrive.Fatalf("%q can't be a name on Drive", path.Base(target))
		}
		if prev, dup := targets[target]; dup {
			return gdrive.Fatalf("%s and %s would both become drive:%s", prev, abs, target)
		}
		targets[target] = abs
		switch {
		case fi.Mode().IsRegular():
			files = append(files, &LocalFile{Rel: target, Path: abs, RelDir: relDirOf(target), Name: path.Base(target),
				Mime: mimeType(path.Base(target)), Size: fi.Size(), MtimeNs: fi.ModTime().UnixNano()})
		case fi.IsDir():
			dirs, fs, dropped, err := scanFolder(abs, cfg.Exclude, nil)
			if err != nil {
				return err
			}
			printExcluded(ui, "in "+abs, dropped)
			dirSet[target] = true
			for _, d := range dirs {
				dirSet[path.Join(target, filepath.ToSlash(d))] = true
			}
			for _, f := range fs {
				f.Rel = path.Join(target, filepath.ToSlash(f.Rel))
				f.RelDir = relDirOf(f.Rel)
				files = append(files, f)
			}
		default:
			return gdrive.Fatalf("%s is not a regular file or folder", abs)
		}
		if target == "" {
			return gdrive.Fatalf("give the folder on Drive a name, like drive:%s", filepath.Base(abs))
		}
	}
	for _, f := range files {
		if f.RelDir != "" {
			dirSet[f.RelDir] = true
		}
	}

	d, about, err := connect(ctx, cfg, ui)
	if err != nil {
		return err
	}
	if !cfg.DryRun {
		release, err := lockFolder(cfg, dstPath, "copy")
		if err != nil {
			return err
		}
		defer release()
	}
	ls := d.NewListings()

	// Folders, parents first. New folders at the top of My Drive get a
	// warning: a folder made on Drive's website is invisible to dhaara.
	dirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if a, b := strings.Count(dirs[i], "/"), strings.Count(dirs[j], "/"); a != b {
			return a < b
		}
		return dirs[i] < dirs[j]
	})
	ids := map[string]string{"": "root"}
	for _, dir := range dirs {
		if !strings.Contains(dir, "/") {
			id, err := gdrive.FindFolder(ctx, ls, "root", dir)
			if err != nil {
				return err
			}
			if id == "" {
				verb := "Will create"
				if !cfg.DryRun {
					verb = "Creating"
				}
				ui.Printf("%s drive:%s at the top of My Drive. (A %q folder made on Drive's website is a different one: dhaara only sees folders it created.)", verb, dir, dir)
			}
		}
		parent := ids[relDirOf(dir)]
		if parent == "" {
			ids[dir] = "" // dry run: the parent doesn't exist yet
			continue
		}
		if ids[dir], err = gdrive.EnsureFolder(ctx, ls, parent, path.Base(dir), !cfg.DryRun); err != nil {
			return err
		}
	}

	var todo, replacing []*LocalFile
	already := 0
	for _, f := range files {
		f.ParentID = ids[f.RelDir]
		if f.ParentID == "" {
			todo = append(todo, f)
			continue
		}
		kids, err := ls.ListChildren(ctx, f.ParentID)
		if err != nil {
			return err
		}
		var same []gdrive.File
		for _, k := range kids {
			if k.Name != f.Name {
				continue
			}
			if k.IsFolder() {
				return gdrive.Fatalf("drive:%s is a folder. To copy into it, end the destination with /", f.Rel)
			}
			same = append(same, k)
		}
		match, err := anyMatch(f, same, st)
		if err != nil {
			return err
		}
		switch {
		case match != nil:
			already++
		case len(same) > 0:
			for _, x := range same {
				f.ReplaceIDs = append(f.ReplaceIDs, x.ID)
			}
			replacing = append(replacing, f)
			todo = append(todo, f)
		default:
			todo = append(todo, f)
		}
	}
	if already > 0 {
		ui.Printf("Already on Drive with the same contents: %d files (skipped).", already)
	}
	if len(replacing) > 0 {
		ok, err := askReplace(cfg, ui, opt, len(replacing), "on Drive", "Drive's trash", func(i int) string { return "drive:" + replacing[i].Rel })
		if err != nil {
			return err
		}
		if !ok {
			todo = without(todo, replacing)
			ui.Printf("Left %d different files on Drive as they are.", len(replacing))
		}
	}
	var need int64
	for _, f := range todo {
		need += f.Size
	}
	if cfg.DryRun {
		for i, f := range todo {
			if i == 100 {
				ui.Printf("  ... and %d more", len(todo)-100)
				break
			}
			ui.Printf("  would upload %s -> drive:%s (%s)", f.Path, f.Rel, term.Size(f.Size))
		}
		ui.Println("Dry run: nothing was changed.")
		return nil
	}
	if len(todo) == 0 {
		ui.Println("Nothing to copy.")
		return nil
	}
	limit, hasLimit := parseInt(about.StorageQuota.Limit)
	usage, _ := parseInt(about.StorageQuota.Usage)
	if hasLimit && need > limit-usage {
		return gdrive.Fatalf("not enough Google Drive space: this needs %s but only %s is free", term.Size(need), term.Size(max(0, limit-usage)))
	}

	started := time.Now()
	uploaded, failures, _, err := uploadAll(ctx, cfg, d, st, todo, ui)
	if err != nil {
		return err
	}
	// Check every copied file on Drive again, read afresh.
	check := d.NewListings()
	var bad []string
	for _, f := range todo {
		if failed(failures, f.Rel) {
			continue
		}
		kids, err := check.ListChildren(ctx, f.ParentID)
		if err != nil {
			return err
		}
		var same []gdrive.File
		for _, k := range kids {
			if !k.IsFolder() && k.Name == f.Name {
				same = append(same, k)
			}
		}
		if m, err := anyMatch(f, same, st); err != nil {
			return err
		} else if m == nil {
			bad = append(bad, f.Rel)
		}
	}
	reportCopy(out, todo, failures, bad, func(f *LocalFile) string { return f.Path + " -> drive:" + f.Rel })
	ui.Printf("Copied %d files (%s) in %s.", uploaded-len(bad), term.Size(need), term.Duration(time.Since(started)))
	if len(failures)+len(bad) > 0 {
		ui.Println("Run the same command again to copy the rest.")
		return ErrProblems
	}
	return nil
}

func relDirOf(p string) string {
	if d := path.Dir(p); d != "." {
		return d
	}
	return ""
}

func failed(list []string, rel string) bool {
	for _, x := range list {
		if x == rel {
			return true
		}
	}
	return false
}

func without[T comparable](all, drop []T) []T {
	skip := map[T]bool{}
	for _, x := range drop {
		skip[x] = true
	}
	var out []T
	for _, x := range all {
		if !skip[x] {
			out = append(out, x)
		}
	}
	return out
}

// askReplace lists the files whose other copy differs and asks before
// replacing them. --replace answers yes; without a terminal the answer is
// a stop, so nothing is replaced unasked.
func askReplace(cfg Config, ui *term.Console, opt CopyOptions, n int, where, trash string, name func(int) string) (bool, error) {
	ui.Printf("Different %s: %d files", where, n)
	for i := range min(n, 20) {
		ui.Printf("  %s", name(i))
	}
	if n > 20 {
		ui.Printf("  ... and %d more", n-20)
	}
	switch {
	case opt.Replace:
		return true, nil
	case cfg.DryRun:
		ui.Println("They would be replaced only with --replace (or after you say yes).")
		return true, nil
	case cfg.Confirm == nil:
		return false, gdrive.Fatalf("nothing was copied: %d files differ %s. Add --replace to replace them (the old copies go to %s)", n, where, trash)
	}
	return cfg.Confirm(fmt.Sprintf("Replace them? The old copies go to %s. [y/N] ", trash)), nil
}

// reportCopy prints each copied file (or a count, for many) to out.
func reportCopy[T any](out io.Writer, done []T, failures, bad []string, line func(T) string) {
	if len(done) > 50 {
		fmt.Fprintf(out, "%d files copied and checked.\n", len(done)-len(failures)-len(bad))
	} else {
		for _, x := range done {
			fmt.Fprintln(out, line(x))
		}
	}
	for _, rel := range failures {
		fmt.Fprintf(out, "FAILED %s\n", rel)
	}
	for _, rel := range bad {
		fmt.Fprintf(out, "NOT VERIFIED %s\n", rel)
	}
}

// findItem finds a file or folder by its Drive path. A folder wins over a
// file of the same name; among files of one name, the oldest.
func findItem(ctx context.Context, fs gdrive.Folders, p string) (item gdrive.File, ok bool, err error) {
	parts, err := gdrive.SplitDrivePath(p)
	if err != nil {
		return item, false, gdrive.Fatalf("%v", err)
	}
	parent := "root"
	if len(parts) > 1 {
		if parent, _, err = gdrive.ResolveFolder(ctx, fs, strings.Join(parts[:len(parts)-1], "/"), false); err != nil || parent == "" {
			return item, false, err
		}
	}
	kids, err := fs.ListChildren(ctx, parent)
	if err != nil {
		return item, false, err
	}
	name := parts[len(parts)-1]
	for _, k := range kids {
		if k.Name == name && k.IsFolder() {
			return k, true, nil
		}
	}
	for _, k := range kids {
		if k.Name == name {
			return k, true, nil
		}
	}
	return item, false, nil
}

func notOnDrive(p string) error {
	return gdrive.Fatalf("nothing at drive:%s that dhaara can see (it only sees files and folders it created)", p)
}

func copyDown(ctx context.Context, cfg Config, ui *term.Console, out io.Writer, st *State, srcs []string, dst string, opt CopyOptions) error {
	in := into(dst)
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	if len(srcs) > 1 && !in {
		return gdrive.Fatalf("to copy several things, end the destination with / (like %s/)", strings.TrimRight(dst, "/"))
	}
	root := dstAbs
	if !in {
		root = filepath.Dir(dstAbs)
		if fi, err := os.Stat(dstAbs); err == nil && fi.IsDir() {
			return gdrive.Fatalf("%s is a folder. To copy into it, end the destination with /", dstAbs)
		}
	}
	d, _, err := connect(ctx, cfg, ui)
	if err != nil {
		return err
	}
	ls := d.NewListings()
	var files []remoteFile
	seen := map[string]string{}
	for _, s := range srcs {
		p := strings.Trim(strings.TrimPrefix(s, "drive:"), "/")
		if p == "" {
			return gdrive.Fatalf("give a file or folder on Drive, like drive:Work/report.pdf")
		}
		item, ok, err := findItem(ctx, ls, p)
		if err != nil {
			return err
		}
		if !ok {
			return notOnDrive(p)
		}
		name := path.Base(p)
		if !in {
			name = filepath.Base(dstAbs)
		}
		if prev, dup := seen[name]; dup {
			return gdrive.Fatalf("drive:%s and drive:%s would both become %s", prev, p, filepath.Join(root, name))
		}
		seen[name] = p
		if item.IsFolder() {
			t, err := listTree(ctx, ls, item.ID)
			if err != nil {
				return err
			}
			for _, sk := range t.skipped {
				ui.Printf("Skipping on Drive: %s", sk)
			}
			kept, dropped := excludeItems(t.files, func(r remoteFile) string { return r.Rel }, cfg.Exclude)
			printExcluded(ui, "in drive:"+p, dropped)
			for _, rf := range kept {
				rf.Rel = filepath.Join(name, rf.Rel)
				files = append(files, rf)
			}
			continue
		}
		size := item.SizeBytes()
		if size < 0 || strings.HasPrefix(item.MimeType, "application/vnd.google-apps.") {
			return gdrive.Fatalf("drive:%s is a Google Docs-type file; dhaara copies only regular files", p)
		}
		mod, _ := time.Parse(time.RFC3339Nano, item.Modified)
		files = append(files, remoteFile{Rel: name, ID: item.ID, Size: size, MD5: item.MD5, Modified: mod})
	}

	var todo, replacing []remoteFile
	already := 0
	for _, rf := range files {
		local := filepath.Join(root, rf.Rel)
		fi, err := os.Stat(local)
		switch {
		case err != nil:
			todo = append(todo, rf)
		case fi.IsDir():
			return gdrive.Fatalf("%s is a folder here; a file from Drive can't replace it", local)
		default:
			same, err := sameAsDrive(st, rf, local, fi)
			if err != nil {
				return err
			}
			if same {
				restoreTime(local, rf, fi)
				already++
				continue
			}
			replacing = append(replacing, rf)
			todo = append(todo, rf)
		}
	}
	if already > 0 {
		ui.Printf("Already here with the same contents: %d files (skipped).", already)
	}
	if len(replacing) > 0 {
		ok, err := askReplace(cfg, ui, opt, len(replacing), "here", "the trash", func(i int) string { return filepath.Join(root, replacing[i].Rel) })
		if err != nil {
			return err
		}
		if !ok {
			todo = withoutRemote(todo, replacing)
			ui.Printf("Left %d different files here as they are.", len(replacing))
			replacing = nil
		}
	}
	var need int64
	for _, rf := range todo {
		need += rf.Size
	}
	if cfg.DryRun {
		for i, rf := range todo {
			if i == 100 {
				ui.Printf("  ... and %d more", len(todo)-100)
				break
			}
			ui.Printf("  would download %s (%s)", filepath.Join(root, rf.Rel), term.Size(rf.Size))
		}
		ui.Println("Dry run: nothing was changed.")
		return nil
	}
	if len(todo) == 0 {
		ui.Println("Nothing to copy.")
		return nil
	}
	if free := freeSpace(existingParent(root)); free >= 0 && need > free {
		return gdrive.Fatalf("not enough disk space: this needs %s but only %s is free", term.Size(need), term.Size(free))
	}
	for _, rf := range todo {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rf.Rel)), 0o755); err != nil {
			return &gdrive.LocalError{Err: err}
		}
	}
	for _, rf := range replacing { // the old version goes to the trash, not over the edge
		if err := cfg.Trash(filepath.Join(root, rf.Rel)); err != nil {
			return gdrive.Fatalf("cannot move %s to the trash: %v", filepath.Join(root, rf.Rel), err)
		}
	}
	started := time.Now()
	done, failures, _, err := downloadAll(ctx, cfg, d, st, root, todo, ui)
	if err != nil {
		return err
	}
	reportCopy(out, todo, failures, nil, func(rf remoteFile) string { return filepath.Join(root, rf.Rel) })
	ui.Printf("Copied %d files (%s) in %s, each checked against Drive's MD5.", done, term.Size(need), term.Duration(time.Since(started)))
	if len(failures) > 0 {
		ui.Println("Run the same command again to copy the rest.")
		return ErrProblems
	}
	return nil
}

func withoutRemote(all, drop []remoteFile) []remoteFile {
	skip := map[string]bool{}
	for _, x := range drop {
		skip[x.Rel] = true
	}
	var out []remoteFile
	for _, x := range all {
		if !skip[x.Rel] {
			out = append(out, x)
		}
	}
	return out
}

// List prints what is in a Drive folder (My Drive when p is ""), folders
// first. long adds sizes and modified times.
func List(ctx context.Context, cfg Config, ui *term.Console, out io.Writer, p string, long bool) error {
	p = strings.Trim(strings.TrimPrefix(p, "drive:"), "/")
	d, _, err := connect(ctx, cfg, term.NewPlain(io.Discard))
	if err != nil {
		return err
	}
	ls := d.NewListings()
	id := "root"
	if p != "" {
		item, ok, err := findItem(ctx, ls, p)
		if err != nil {
			return err
		}
		if !ok {
			return notOnDrive(p)
		}
		if !item.IsFolder() {
			printItem(out, item, long, "")
			return nil
		}
		id = item.ID
	}
	kids, err := ls.ListChildren(ctx, id)
	if err != nil {
		return err
	}
	sort.SliceStable(kids, func(i, j int) bool {
		if kids[i].IsFolder() != kids[j].IsFolder() {
			return kids[i].IsFolder()
		}
		return strings.ToLower(kids[i].Name) < strings.ToLower(kids[j].Name)
	})
	for _, k := range kids {
		note := ""
		switch {
		case p == "" && k.IsFolder() && k.Name == dataFolderName:
			note = "  (dhaara's own bookkeeping)"
		case k.IsFolder() && strings.HasSuffix(k.Name, " snapshots"):
			note = "  (snapshots made by dhaara)"
		}
		printItem(out, k, long, note)
	}
	if len(kids) == 0 {
		ui.Println("Nothing here that dhaara can see (it only sees files and folders it created).")
	}
	return nil
}

func printItem(out io.Writer, k gdrive.File, long bool, note string) {
	name := k.Name
	if k.IsFolder() {
		name += "/"
	}
	if !long {
		fmt.Fprintf(out, "%s%s\n", name, note)
		return
	}
	size := "-"
	if !k.IsFolder() && k.SizeBytes() >= 0 {
		size = term.Size(k.SizeBytes())
	}
	when := ""
	if t, err := time.Parse(time.RFC3339Nano, k.Modified); err == nil {
		when = t.Local().Format("2006-01-02 15:04")
	}
	fmt.Fprintf(out, "%10s  %16s  %s%s\n", size, when, name, note)
}

// Link prints the address of a file or folder on Drive. With share it first
// lets anyone with the link view it; with share and off it takes that away.
func Link(ctx context.Context, cfg Config, ui *term.Console, out io.Writer, p string, share, off bool) error {
	p = strings.Trim(strings.TrimPrefix(p, "drive:"), "/")
	if p == "" {
		return gdrive.Fatalf("give a file or folder on Drive, like drive:Work/report.pdf")
	}
	d, _, err := connect(ctx, cfg, term.NewPlain(io.Discard))
	if err != nil {
		return err
	}
	item, ok, err := findItem(ctx, d.NewListings(), p)
	if err != nil {
		return err
	}
	if !ok {
		return notOnDrive(p)
	}
	if share && off {
		found, err := d.Unshare(ctx, item.ID)
		if err != nil {
			return err
		}
		if found {
			ui.Printf("drive:%s is no longer open to anyone with the link. People it's shared with by name keep access.", p)
		} else {
			ui.Printf("drive:%s wasn't open to anyone with the link; nothing changed.", p)
		}
		return nil
	}
	if share {
		if err := d.ShareAnyone(ctx, item.ID); err != nil {
			return err
		}
	}
	link, err := d.Link(ctx, item.ID)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, link)
	if share {
		ui.Printf("Anyone with this link can now view drive:%s. To stop that: dhaara share --off drive:%s", p, p)
	} else {
		ui.Println("Private: only you, and people it's shared with, can open it. To let anyone with the link view it: dhaara share")
	}
	return nil
}
