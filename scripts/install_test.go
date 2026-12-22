//go:build !windows

package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The tests run install.sh with a pretend curl that serves files from a
// folder, so they need no network and no release.
const fakeCurl = `#!/bin/sh
out=""; url=""
while [ $# -gt 0 ]; do
  case "$1" in -o) out=$2; shift ;; -*) ;; *) url=$1 ;; esac
  shift
done
case "$url" in
  */releases/latest) src=latest.json ;;
  https://github.com/threeum-cloud/fineprint/releases/download/v9.8.7/*) src=${url##*/} ;;
  *) echo "unexpected address: $url" >&2; exit 22 ;;
esac
[ -f "$RELEASE/$src" ] || exit 22
if [ -n "$out" ]; then cp "$RELEASE/$src" "$out"; else cat "$RELEASE/$src"; fi
`

type setup struct{ release, tools, bin string }

func newSetup(t *testing.T) setup {
	t.Helper()
	d := t.TempDir()
	s := setup{filepath.Join(d, "release"), filepath.Join(d, "tools"), filepath.Join(d, "my bin")}
	for _, p := range []string{s.release, s.tools} {
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	program := "#!/bin/sh\necho installed-ok\n"
	if err := tw.WriteHeader(&tar.Header{Name: "fineprint", Mode: 0o755, Size: int64(len(program))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(program)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := fmt.Sprintf("fineprint_9.8.7_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	s.file(t, s.release, archive, buf.String(), 0o600)
	s.file(t, s.release, "checksums.txt", fmt.Sprintf("%x  %s\n", sha256.Sum256(buf.Bytes()), archive), 0o600)
	s.file(t, s.release, "checksums.txt.sigstore.json", "{}", 0o600)
	s.file(t, s.release, "latest.json", `{"tag_name": "v9.8.7", "name": "9.8.7"}`, 0o600)
	s.file(t, s.tools, "curl", fakeCurl, 0o700)
	return s
}

func (s setup) file(t *testing.T, dir, name, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func (s setup) install(script string) (string, error) {
	cmd := exec.Command("sh", script)
	cmd.Env = []string{"PATH=" + s.tools + ":/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + s.bin, "RELEASE=" + s.release, "FINEPRINT_BIN_DIR=" + s.bin}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s setup) installed() bool {
	_, err := os.Stat(filepath.Join(s.bin, "fineprint"))
	return err == nil
}

func TestInstall(t *testing.T) {
	s := newSetup(t)
	out, err := s.install("install.sh")
	if err != nil || !strings.Contains(out, "Checksum verified") {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := exec.Command(filepath.Join(s.bin, "fineprint")).Output()
	if err != nil || string(got) != "installed-ok\n" {
		t.Fatalf("%v %q", err, got)
	}
}

func TestInstallRefusesAChangedDownload(t *testing.T) {
	s := newSetup(t)
	sums, err := os.ReadFile(filepath.Join(s.release, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s.file(t, s.release, "checksums.txt", strings.Repeat("0", 64)+string(sums[64:]), 0o600)
	out, err := s.install("install.sh")
	if err == nil || !strings.Contains(out, "checksum mismatch") || s.installed() {
		t.Fatalf("%v\n%s", err, out)
	}
}

// GitHub signs with the name "Threeum-Cloud", with capitals. The pattern in
// the script must accept that name and no other.
func TestInstallChecksTheSignature(t *testing.T) {
	const cosign = `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = --certificate-identity-regexp ]; then pattern=$2; fi
  shift
done
printf '%s' "$pattern" > "$RELEASE/pattern"
exit ${COSIGN_EXIT:-0}
`
	s := newSetup(t)
	s.file(t, s.tools, "cosign", cosign, 0o700)
	if out, err := s.install("install.sh"); err != nil || !strings.Contains(out, "Signature verified") {
		t.Fatalf("%v\n%s", err, out)
	}
	pattern, err := os.ReadFile(filepath.Join(s.release, "pattern"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(string(pattern))
	const workflow = "/fineprint/.github/workflows/release.yml@refs/heads/main"
	if !re.MatchString("https://github.com/Threeum-Cloud" + workflow) {
		t.Errorf("%s refuses our own signature", pattern)
	}
	if re.MatchString("https://github.com/someone-else" + workflow) {
		t.Errorf("%s accepts a stranger", pattern)
	}

	s = newSetup(t)
	s.file(t, s.tools, "cosign", strings.Replace(cosign, "${COSIGN_EXIT:-0}", "1", 1), 0o700)
	if out, err := s.install("install.sh"); err == nil || s.installed() {
		t.Fatalf("a bad signature was accepted\n%s", out)
	}
}

// A download that stops halfway must not run any part of the script.
func TestHalfAScriptDoesNothing(t *testing.T) {
	s := newSetup(t)
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []int{4, 3, 2} {
		s.file(t, s.release, "half.sh", string(script[:len(script)-len(script)/part]), 0o600)
		out, err := s.install(filepath.Join(s.release, "half.sh"))
		if s.installed() || strings.Contains(out, "Downloading") {
			t.Fatalf("part %d ran: %v\n%s", part, err, out)
		}
	}
}
