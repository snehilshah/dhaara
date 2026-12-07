package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snehilshah/dhaara/internal/gdrive"
	"github.com/snehilshah/dhaara/internal/term"
)

type copyEnv struct {
	*env
	dir string // a scratch folder here
	res *bytes.Buffer
}

func newCopyEnv(t *testing.T) *copyEnv {
	e := newEnv(t)
	e.cfg.Trash = testTrash(t)
	ce := &copyEnv{env: e, dir: t.TempDir(), res: &bytes.Buffer{}}
	writeIn(t, ce.dir, "report.pdf", "the report")
	return ce
}

func (ce *copyEnv) copy(change func(*Config), opt CopyOptions, args ...string) error {
	ce.t.Helper()
	cfg := ce.cfg
	if change != nil {
		change(&cfg)
	}
	return Copy(context.Background(), cfg, term.NewPlain(ce.out), ce.res, args[:len(args)-1], args[len(args)-1], opt)
}

func (ce *copyEnv) path(rel string) string { return filepath.Join(ce.dir, rel) }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCopyFileBothWays(t *testing.T) {
	ce := newCopyEnv(t)
	if err := ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"); err != nil {
		t.Fatalf("%v\n%s", err, ce.out)
	}
	if got := ce.fd.treePath(t, "Work"); string(got["report.pdf"]) != "the report" {
		t.Fatalf("Drive's Work folder: %v", got)
	}
	if !strings.Contains(ce.res.String(), "-> drive:Work/report.pdf") || !strings.Contains(ce.out.String(), "top of My Drive") {
		t.Errorf("result or the new-folder warning missing:\n%s\n%s", ce.res, ce.out)
	}

	// The same command again changes nothing.
	before := ce.fd.snapshotCounts()
	if err := ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"); err != nil {
		t.Fatal(err)
	}
	if d := delta(before, ce.fd.snapshotCounts()); d["multipart"]+d["initiate"] != 0 {
		t.Errorf("a second copy uploaded again: %v", d)
	}

	// Without a slash, the destination is the new name.
	if err := ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/final.pdf"); err != nil {
		t.Fatal(err)
	}
	if got := ce.fd.treePath(t, "Work"); len(got) != 2 || string(got["final.pdf"]) != "the report" {
		t.Fatalf("rename on upload: %v", got)
	}

	// And back.
	if err := ce.copy(nil, CopyOptions{}, "drive:Work/final.pdf", ce.path("back")+"/"); err != nil {
		t.Fatalf("%v\n%s", err, ce.out)
	}
	if readFile(t, ce.path("back/final.pdf")) != "the report" {
		t.Error("download into a folder")
	}
	if err := ce.copy(nil, CopyOptions{}, "drive:Work/report.pdf", ce.path("renamed.pdf")); err != nil {
		t.Fatal(err)
	}
	if readFile(t, ce.path("renamed.pdf")) != "the report" {
		t.Error("download under a new name")
	}
}

func TestCopyReplaceAsks(t *testing.T) {
	ce := newCopyEnv(t)
	must(t, ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"))
	writeIn(t, ce.dir, "report.pdf", "the report, second draft")

	err := ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/") // no terminal, no --replace
	var fe *gdrive.FatalError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), "--replace") {
		t.Fatalf("want a stop asking for --replace, got %v", err)
	}
	if got := ce.fd.treePath(t, "Work"); string(got["report.pdf"]) != "the report" {
		t.Fatal("Drive's copy was replaced without asking")
	}
	no := func(c *Config) { c.Confirm = func(string) bool { return false } }
	must(t, ce.copy(no, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"))
	if got := ce.fd.treePath(t, "Work"); string(got["report.pdf"]) != "the report" {
		t.Fatal("Drive's copy was replaced after no")
	}
	before := ce.fd.count("trash")
	must(t, ce.copy(nil, CopyOptions{Replace: true}, ce.path("report.pdf"), "drive:Work/"))
	if got := ce.fd.treePath(t, "Work"); len(got) != 1 || string(got["report.pdf"]) != "the report, second draft" {
		t.Fatalf("after --replace: %v", got)
	}
	if ce.fd.count("trash") != before+1 {
		t.Error("the old copy on Drive didn't go to Drive's trash")
	}

	// Downloading over a different local file asks too.
	writeIn(t, ce.dir, "here/report.pdf", "my local edit")
	must(t, ce.copy(no, CopyOptions{}, "drive:Work/report.pdf", ce.path("here")+"/"))
	if readFile(t, ce.path("here/report.pdf")) != "my local edit" {
		t.Fatal("the local file was replaced after no")
	}
	yes := func(c *Config) { c.Confirm = func(string) bool { return true } }
	must(t, ce.copy(yes, CopyOptions{}, "drive:Work/report.pdf", ce.path("here")+"/"))
	if readFile(t, ce.path("here/report.pdf")) != "the report, second draft" {
		t.Fatal("download after yes")
	}
}

func TestCopyFolderBothWays(t *testing.T) {
	ce := newCopyEnv(t)
	if err := ce.copy(nil, CopyOptions{}, ce.src, "drive:Backup/"); err != nil {
		t.Fatalf("%v\n%s", err, ce.out)
	}
	sameTrees(t, "folder on Drive", ce.fd.treePath(t, "Backup", "UpdateMusic"), ce.localTree())
	before := ce.fd.snapshotCounts()
	must(t, ce.copy(nil, CopyOptions{}, ce.src, "drive:Backup/"))
	if d := delta(before, ce.fd.snapshotCounts()); d["multipart"]+d["initiate"] != 0 {
		t.Errorf("copying the same folder again uploaded: %v", d)
	}
	if err := ce.copy(nil, CopyOptions{}, "drive:Backup/UpdateMusic", ce.path("restored")); err != nil {
		t.Fatalf("%v\n%s", err, ce.out)
	}
	sameTrees(t, "folder back here", readDir(t, ce.path("restored"), nil), ce.localTree())
}

func TestCopyPathRules(t *testing.T) {
	ce := newCopyEnv(t)
	writeIn(t, ce.dir, "b.pdf", "b")
	must(t, ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"))
	must(t, os.MkdirAll(ce.path("adir"), 0o755))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{ce.path("report.pdf"), ce.path("b.pdf"), "drive:Work"}, "end the destination with /"},
		{[]string{ce.path("report.pdf"), "drive:Work"}, "is a folder. To copy into it"},
		{[]string{"drive:Work/report.pdf", ce.path("adir")}, "is a folder. To copy into it"},
		{[]string{"drive:Work/report.pdf", "drive:Other/"}, "both"},
		{[]string{ce.path("report.pdf"), ce.path("x")}, "neither"},
		{[]string{"drive:Nope/missing.pdf", ce.path("x")}, "nothing at drive:Nope/missing.pdf"},
		{[]string{ce.path("missing.pdf"), "drive:Work/"}, "nothing at"},
	} {
		err := ce.copy(nil, CopyOptions{}, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("copy %v: want %q, got %v", tc.args, tc.want, err)
		}
	}
}

func TestListLinkShare(t *testing.T) {
	ce := newCopyEnv(t)
	must(t, ce.copy(nil, CopyOptions{}, ce.path("report.pdf"), "drive:Work/"))
	ctx := context.Background()
	ui := term.NewPlain(ce.out)
	ce.res.Reset()
	must(t, List(ctx, ce.cfg, ui, ce.res, "", false))
	if !strings.Contains(ce.res.String(), "Work/") {
		t.Errorf("ls of My Drive: %q", ce.res)
	}
	ce.res.Reset()
	must(t, List(ctx, ce.cfg, ui, ce.res, "drive:Work", true))
	if !strings.Contains(ce.res.String(), "report.pdf") || !strings.Contains(ce.res.String(), "10 B") {
		t.Errorf("ls -l of Work: %q", ce.res)
	}
	ce.res.Reset()
	must(t, Link(ctx, ce.cfg, ui, ce.res, "drive:Work/report.pdf", false, false))
	if !strings.HasPrefix(ce.res.String(), "https://drive.example/") || ce.fd.count("share") != 0 {
		t.Errorf("link: %q (shares %d)", ce.res, ce.fd.count("share"))
	}
	must(t, Link(ctx, ce.cfg, ui, ce.res, "drive:Work/report.pdf", true, false))
	must(t, Link(ctx, ce.cfg, ui, ce.res, "drive:Work/report.pdf", true, true))
	if ce.fd.count("share") != 1 || ce.fd.count("unshare") != 1 {
		t.Errorf("share then share --off: %d shares, %d unshares", ce.fd.count("share"), ce.fd.count("unshare"))
	}
}

// Exclusions apply inside copied folders and are listed; a file named on
// the command line is copied anyway.
func TestCopyExclusions(t *testing.T) {
	ce := newCopyEnv(t)
	ex := func(c *Config) { c.Exclude = []string{"*.txt"} }
	must(t, ce.copy(ex, CopyOptions{}, ce.src, "drive:Backup/"))
	if _, ok := ce.fd.treePath(t, "Backup", "UpdateMusic")["notes.txt"]; ok {
		t.Error("an excluded file inside the folder was uploaded")
	}
	if !strings.Contains(ce.out.String(), "Excluded in") || !strings.Contains(ce.out.String(), "notes.txt") {
		t.Errorf("the left-out file isn't listed:\n%s", ce.out)
	}
	must(t, ce.copy(ex, CopyOptions{}, filepath.Join(ce.src, "notes.txt"), "drive:Backup/"))
	if _, ok := ce.fd.treePath(t, "Backup")["notes.txt"]; !ok {
		t.Error("a file named on the command line was excluded")
	}
}
