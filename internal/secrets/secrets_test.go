package secrets

import (
	"strings"
	"testing"
)

// Test keys are built at run time so that this file itself never contains
// a string that secret scanners (including GitHub push protection) flag.
func fakeKey(prefix string, n int) string {
	const alphabet = "aB3dE5fG7hJ9kL2mN4pQ6rS8tU0vW1xY"
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; i < n; i++ {
		b.WriteByte(alphabet[(i*7+3)%len(alphabet)])
	}
	return b.String()
}

func TestScanFindsProviderKeys(t *testing.T) {
	hf := "hf_" + strings.Repeat("aBcDeFgHiJkLmNoPqR", 2)[:34]
	cases := map[string]string{
		"openai-api-key":    fakeKey("sk-proj-", 48),
		"huggingface-token": hf,
		"github-pat":        fakeKey("ghp_", 36),
		"aws-access-key-id": "AKIA" + "QW3RT5YU7IO9PL2K",
	}
	for id, key := range cases {
		ms := ScanText("export TOKEN=" + key + "\n")
		if len(ms) != 1 {
			t.Fatalf("%s: got %d matches", id, len(ms))
		}
		if ms[0].RuleID != id {
			t.Errorf("rule = %s, want %s", ms[0].RuleID, id)
		}
		if strings.Contains(ms[0].Masked, key[len(key)-6:]) {
			t.Errorf("%s: mask leaks the key: %s", id, ms[0].Masked)
		}
	}
}

func TestPlaceholdersIgnored(t *testing.T) {
	for _, s := range []string{
		"OPENAI_API_KEY=sk-proj-XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
		"key: sk-proj-<your key here>",
		"HF_TOKEN=hf_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	} {
		if ms := ScanText(s); len(ms) != 0 {
			t.Errorf("placeholder flagged: %q -> %+v", s, ms)
		}
	}
}

func TestSpecificBeforeGeneric(t *testing.T) {
	k := "sk-or-v1-" + strings.Repeat("0123456789abcdef", 4)
	ms := ScanText(k)
	if len(ms) != 1 || ms[0].RuleID != "openrouter-api-key" {
		t.Fatalf("got %+v", ms)
	}
}

func TestRedact(t *testing.T) {
	a, b := fakeKey("ghp_", 36), fakeKey("sk-proj-", 40)
	in := "ls\ncurl -H 'Authorization: Bearer " + b + "' -d " + a + "\necho done\n"
	out, n := Redact(in, "[removed]")
	if n != 2 {
		t.Fatalf("redacted %d, want 2", n)
	}
	if strings.Contains(out, a) || strings.Contains(out, b) {
		t.Fatalf("secret left in output: %q", out)
	}
	if !strings.HasPrefix(out, "ls\n") || !strings.HasSuffix(out, "echo done\n") {
		t.Fatalf("other lines changed: %q", out)
	}
}

func TestRedactWholePrivateKeys(t *testing.T) {
	row := strings.Repeat("MIIEowIBAAKCAQEA", 4)
	begin, end := "-----BEGIN RSA PRIVATE KEY-----", "-----END RSA PRIVATE KEY-----"
	cases := map[string][2]string{
		"zsh":              {"ls\ncat <<EOF > k\\\n" + begin + "\\\n" + row + "\\\n" + row + "\\\nAb==\\\n" + end + "\\\nEOF\nmake\n", "ls\ncat <<EOF > k\\\nX\\\nEOF\nmake\n"},
		"bash":             {begin + "\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,AB\n\n" + row + "\n" + end + "\nls\n", "X\nls\n"},
		"windows":          {begin + "\r\n" + row + "\r\n" + end + "\r\nls\r\n", "X\r\nls\r\n"},
		"one line":         {`echo "` + begin + `\n` + row + `\n` + end + `" > k; ls` + "\n", `echo "X" > k; ls` + "\n"},
		"no end":           {begin + "\n" + row + "\n" + row + "\nls\nmake\n", "X\nls\nmake\n"},
		"no end, one line": {`echo "` + begin + `\n` + row + "\nls\n", `echo "X` + "\nls\n"},
		"two keys":         {begin + "\n" + row + "\n" + end + "\n" + begin + "\n" + row + "\n" + end + "\n", "X\nX\n"},
		"only a search":    {`grep "` + begin + `" a` + "\nls\nmake\n" + `grep "` + end + `" b` + "\n", `grep "X" a` + "\nls\nmake\n" + `grep "` + end + `" b` + "\n"},
		"commands between": {`echo '` + begin + `' && scp a b && echo '` + end + "'\n", `echo 'X' && scp a b && echo '` + end + "'\n"},
		"a long path":      {`grep "` + begin + `" a` + "\n/" + strings.Repeat("abcdefgh/", 6) + "run\n", `grep "X" a` + "\n/" + strings.Repeat("abcdefgh/", 6) + "run\n"},
		"short commands":   {`grep "` + begin + `" a` + "\nls\npwd\n" + end + "\n", `grep "X" a` + "\nls\npwd\n" + end + "\n"},
		"key in quotes":    {`k = "` + begin + `\n" "` + row + `" "` + end + `"; ls` + "\n", `k = "X\n" "" "` + end + `"; ls` + "\n"},
		"checksum":         {begin + "\n" + row + "\nAb==\n=x1Yz\n" + end + "\nls\n", "X\nls\n"},
	}
	for name, c := range cases {
		got, n := Redact(c[0], "X")
		if got != c[1] {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c[1])
		}
		if want := len(ScanText(c[0])); n != want {
			t.Errorf("%s: removed %d, and the report said %d", name, n, want)
		}
	}
}
