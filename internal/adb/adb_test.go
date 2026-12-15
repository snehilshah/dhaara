package adb

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakePhone makes an adb that runs the phone-side scripts in this machine's
// shell, with stand-ins for Android's getprop and content. The content
// stand-in answers queries with the paths in the file $HIDDEN, the way
// Android does, and a scan empties that file.
func fakePhone(t *testing.T) (adb, dir string) {
	for _, tool := range []string{"sh", "printf"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	bin, dir := t.TempDir(), t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("adb", `case "$1" in
shell) shift; [ "$1" = "-T" ] && shift; exec sh -c "$*" ;;
*) echo "unknown $1" >&2; exit 1 ;;
esac
`)
	write("getprop", `echo "${FAKE_SDK:-37}"`+"\n")
	write("content", `if [ -n "$FAKE_ERR" ]; then echo "Error while accessing provider:media"; echo "java.lang.IllegalArgumentException: Invalid token"; exit 0; fi
cmd=$1
while [ $# -gt 0 ]; do
	case "$1" in --where) printf '%s' "$2" > "$FAKE_DIR/where" ;; --arg) printf '%s' "$2" > "$FAKE_DIR/scanned" ;; esac
	shift
done
case "$cmd" in
query)
	if [ -s "$FAKE_DIR/hidden" ]; then i=0; while IFS= read -r f; do echo "Row: $i _data=$f"; i=$((i+1)); done < "$FAKE_DIR/hidden"
	else echo "No result found."; fi ;;
call) : > "$FAKE_DIR/hidden"; echo "Result: Bundle[{android.intent.extra.STREAM=Supplier{VAL_PARCELABLE@64+140}}]" ;;
esac
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DIR", dir)
	return filepath.Join(bin, "adb"), dir
}

func TestMediaIndexAndScan(t *testing.T) {
	adb, fake := fakePhone(t)
	ctx := context.Background()
	shared := t.TempDir()
	if real, err := filepath.EvalSymlinks(shared); err == nil {
		shared = real
	}
	root := filepath.Join(shared, `it's 50% my_music`)
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	dev := &Device{ADB: adb, Root: root, SharedStorage: shared + "/"}
	hidden := root + "/a dir/x.mp3\n" + root + "/b.mp3\n" + root + "-other/c.mp3\n"
	if err := os.WriteFile(filepath.Join(fake, "hidden"), []byte(hidden), 0o644); err != nil {
		t.Fatal(err)
	}

	ix, err := dev.MediaIndex(ctx)
	if err != nil || ix.Skipped != "" || !slices.Equal(ix.Hidden, []string{"a dir/x.mp3", "b.mp3"}) {
		t.Fatalf("MediaIndex: %+v, %v", ix, err)
	}
	where, _ := os.ReadFile(filepath.Join(fake, "where"))
	esc := strings.NewReplacer(`'`, `''`, `%`, `\%`, `_`, `\_`).Replace(root)
	if want := `is_pending=1 AND _data LIKE '` + esc + `/%' ESCAPE '\'`; string(where) != want {
		t.Errorf("query\n got %s\nwant %s", where, want)
	}

	if skipped, err := dev.Scan(ctx); err != nil || skipped != "" {
		t.Fatalf("Scan: %q, %v", skipped, err)
	}
	if scanned, _ := os.ReadFile(filepath.Join(fake, "scanned")); string(scanned) != root {
		t.Errorf("scanned %q, want %q", scanned, root)
	}
	if ix, err := dev.MediaIndex(ctx); err != nil || len(ix.Hidden) != 0 {
		t.Errorf("after the scan: %+v, %v", ix, err)
	}

	t.Setenv("FAKE_ERR", "1")
	if _, err := dev.MediaIndex(ctx); err == nil || !strings.Contains(err.Error(), "Invalid token") {
		t.Errorf("an error from Android wasn't reported: %v", err)
	}
	if _, err := dev.Scan(ctx); err == nil {
		t.Error("a failed scan wasn't reported")
	}
	t.Setenv("FAKE_ERR", "")

	t.Setenv("FAKE_SDK", "29")
	if ix, err := dev.MediaIndex(ctx); err != nil || !strings.Contains(ix.Skipped, "Android 10") {
		t.Errorf("Android 10: %+v, %v", ix, err)
	}
	t.Setenv("FAKE_SDK", "")

	dev.SharedStorage = "/storage/"
	if skipped, err := dev.Scan(ctx); err != nil || !strings.Contains(skipped, "shared storage") {
		t.Errorf("outside shared storage: %q, %v", skipped, err)
	}

	dev.Root = filepath.Join(shared, "not made yet")
	if ix, err := dev.MediaIndex(ctx); err != nil || ix.Skipped != "" || len(ix.Hidden) != 0 {
		t.Errorf("missing folder: %+v, %v", ix, err)
	}
}
