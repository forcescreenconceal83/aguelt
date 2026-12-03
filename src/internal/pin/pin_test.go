// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package pin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestButtonCode(t *testing.T) {
	code := Code{8, 8, 3, 5, 2, 1}
	for _, format := range []string{"%v", "%#v", "%+v", "%s", "%x", "%d"} {
		if fmt.Sprintf(format, code) != "[masked]" {
			t.Fatalf("format %s leaked button data", format)
		}
	}
	if _, err := json.Marshal(code); err == nil {
		t.Fatal("allowed JSON encoding a code")
	}
	for _, c := range []Code{{}, {0, 1, 1, 2, 3, 6}, {1, 4, 5, 2, 7, 9}} {
		if _, _, err := New(c, Settings{}); err == nil {
			t.Error("accepted incomplete or unsupported code")
		}
	}
	if _, _, err := New(code, Settings{IdleMinutes: 2}); err == nil {
		t.Error("accepted unsupported idle timeout")
	}
	for _, r := range []Record{{}, {Skipped: true}} {
		if key, ok := r.Unlock(code); ok || key != (Key{}) {
			t.Error("matched code without a verifier")
		}
	}
}

func TestButtonLockRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs", "pin.json")
	if got, err := Load(path); err != nil || got != (Record{}) {
		t.Fatal("first launch", err)
	}
	code := Code{8, 8, 3, 5, 2, 1}
	r, key, err := New(code, Settings{Sleep: true, IdleMinutes: 5})
	if err != nil {
		t.Fatal(err)
	}
	another, otherKey, err := New(code, r.Settings)
	if err != nil || another.salt == r.salt || another.verifier == r.verifier || otherKey == key || key.secret == r.verifier {
		t.Fatal("expected a fresh verifier", err)
	}
	for i, idle := range []int{0, 1, 5, 15} {
		r.Settings.IdleMinutes = idle
		r.Failures = i + 1
		if err := Save(path, r); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(path); err != nil || got != r {
			t.Fatal("lost settings or retry count", err)
		}
	}
	r.Failures = 0
	r.BlockedUntil = time.Unix(1_800_000_000, 555_555).UTC()
	if err := Save(path, r); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !got.Enabled() || got != r {
		t.Fatal("lost lock or cooldown", err)
	}
	unlocked, ok := got.Unlock(code)
	if !ok || unlocked != key || unlocked == (Key{}) {
		t.Fatal("failed to restore login key")
	}
	for _, bad := range []Code{{8, 8, 3, 5, 2, 2}, {}} {
		if wrong, ok := got.Unlock(bad); ok || wrong != (Key{}) {
			t.Fatal("returned login key without correct code")
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, code[:]) || bytes.Contains(data, key.secret[:]) || bytes.Contains(data, []byte("[8,8,3,5,2,1]")) {
		t.Fatal("unexpected code on disk", err)
	}
	if stat, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && stat.Mode().Perm() != 0600 {
		t.Fatal("unexpected lock file permissions", err)
	}
	skipped := Record{Skipped: true}
	if err := Save(path, skipped); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got != skipped {
		t.Fatal("opt-out retained a verifier or retries", err)
	}
}

func TestProtectedLogin(t *testing.T) {
	key := Key{secret: [32]byte{1}}
	other := Key{secret: [32]byte{2}}
	if fmt.Sprintf("%#v", key) != "[private]" {
		t.Fatal("key format failed to redact")
	}
	if _, err := json.Marshal(key); err == nil {
		t.Fatal("serialized a login key")
	}
	const input = "sample-login-value"
	sealed, err := key.Seal(input)
	if err != nil || !IsSealed(sealed) || strings.Contains(sealed, input) || IsSealed(input) {
		t.Fatal("unexpected envelope", err)
	}
	second, err := key.Seal(input)
	if err != nil || second == sealed {
		t.Fatal("same ciphertext on repeated encryption", err)
	}
	for _, token := range []string{input, strings.Repeat("x", maxTokenSize)} {
		encrypted, err := key.Seal(token)
		if err != nil {
			t.Fatal(err)
		}
		if plain, err := key.Open(encrypted); err != nil || plain != token {
			t.Fatal("protected login did not round-trip", err)
		}
	}
	for _, invalid := range []string{"", "\x00", "x y", "x\r", "x\n", "аб", strings.Repeat("x", maxTokenSize+1), sealed} {
		if got, err := key.Seal(invalid); err == nil || got != "" {
			t.Fatal("accepted invalid token")
		}
	}
	if got, err := (Key{}).Seal(input); err == nil || got != "" {
		t.Fatal("sealed under a zero key")
	}
	for _, invalid := range []Key{{}, other} {
		if got, err := invalid.Open(sealed); err == nil || got != "" {
			t.Fatal("accepted wrong key")
		}
	}
	corrupt := []byte(sealed)
	corrupt[len(prefix)+3] ^= 1
	for _, invalid := range []string{
		"", input, prefix, prefix + "!!", "fbpin2." + sealed[len(prefix):],
		sealed[:len(sealed)-1], sealed + "=", sealed + "\n", string(corrupt),
		prefix + strings.Repeat("A", 6000),
	} {
		if got, err := key.Open(invalid); err == nil || got != "" {
			t.Fatal("accepted malformed envelope")
		}
	}
}

func TestInvalidRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pin.json")
	for name, input := range map[string]string{
		"empty": "", "null": "null", "object": "{}", "truncated": `{"version":1`,
		"version": `{"version":2}`, "incomplete": `{"version":1,"skipped":true}`,
		"too large": strings.Repeat(" ", maxRecordSize) + "{}",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatal("invalid lock accepted")
			}
		})
	}
	r := Record{salt: [16]byte{1}, verifier: [32]byte{1}}
	data, err := r.encode()
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range [][2]string{
		{`"skipped":false`, `"skipped":true`},
		{`"failures":0`, `"failures":-1`},
		{`"failures":0`, `"failures":5`},
		{`"failures":0`, `"failures":4,"failures":0`},
		{`"failures":0`, `"failures":null`},
		{`"idle_minutes":0`, `"idle_minutes":-1`},
		{`"sleep":false,`, ""},
		{`"salt":`, `"extra":`},
		{`"verifier":`, `"extra":`},
	} {
		wrong := strings.Replace(string(data), edit[0], edit[1], 1)
		if err := os.WriteFile(path, []byte(wrong), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("accepted malformed field %s", edit[0])
		}
	}
}

func TestSaveFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pin.json")
	r := Record{Skipped: true}
	if err := Save(path, r); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Record{{}, {Skipped: true, Failures: 1}, {Failures: 1}} {
		if Save(path, bad) == nil {
			t.Fatal("accepted inconsistent state")
		}
		if got, err := Load(path); err != nil || got != r {
			t.Fatal("damaged existing record", err)
		}
	}
	if _, err := Load(dir); err == nil {
		t.Error("read directory as lock")
	}
	sub := filepath.Join(dir, "folder")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if Save(sub, r) == nil || Save("", r) == nil {
		t.Fatal("ignored invalid destination")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("temporary file left behind", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		if err := os.Symlink(filepath.Join(dir, "absent"), link); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(link); err == nil {
			t.Fatal("dangling link mistaken for first launch")
		}
	}
}
