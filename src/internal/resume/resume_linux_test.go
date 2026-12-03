package resume

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Fooxboy/Finambernic/src/internal/pin"
)

func TestKeyring(t *testing.T) {
	if os.Getenv("FINAMBERNIC_TEST_KEYRING") != "1" {
		t.Skip("set FINAMBERNIC_TEST_KEYRING=1 to test with a temporary kernel key")
	}
	const prefix = "finambernic:test:resume:"
	const fixture = "synthetic-token"
	if os.Getenv("FINAMBERNIC_TEST_CHILD") == "1" {
		description = prefix + strconv.Itoa(os.Getppid())
		if err := Save(fixture); err != nil {
			t.Fatal("child save:", err)
		}
		return
	}
	description = prefix + strconv.Itoa(os.Getpid())
	t.Cleanup(func() {
		if err := Forget(); err != nil {
			t.Error("cleanup:", err)
		}
	})
	if !Supported() {
		t.Fatal("user keyring unavailable")
	}
	check := func(want string) {
		t.Helper()
		if got, err := Load(); err != nil || got != want {
			t.Fatal("unexpected session state, load error:", err)
		}
	}
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	check("")
	for _, invalid := range []string{"", "a\x00b", "a b", "a\n", strings.Repeat("x", maxSize+1)} {
		if err := Save(invalid); err == nil {
			t.Fatal("invalid secret accepted")
		}
		check("")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe, "-test.run=^TestKeyring$")
	child.Env = append(os.Environ(), "FINAMBERNIC_TEST_CHILD=1")
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("writer: %v, %s", err, out)
	}
	check(fixture)
	_, key, err := pin.New(pin.Code{8, 2, 1, 3, 5, 6}, pin.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("x", 4096)
	next, err := key.Seal(token)
	if err != nil || len(next) != maxSize {
		t.Fatal("incorrect envelope size", len(next), err)
	}
	if err := Save(next); err != nil {
		t.Fatal("replace:", err)
	}
	check(next)
	saved, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := key.Open(saved); err != nil || opened != token {
		t.Fatal("cannot reopen protected login", err)
	}
	id, err := find()
	if err != nil || id == 0 {
		t.Fatal("missing replacement key:", err)
	}
	if err := unix.KeyctlSetperm(id, ownerOnly|0x100); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err == nil || got != "" {
		t.Fatal("accepted non-private key")
	}
	if err := unix.KeyctlSetperm(id, ownerOnly); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.KeyctlBuffer(unix.KEYCTL_UPDATE, id, []byte{0}, 0); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err == nil || got != "" {
		t.Fatal("accepted malformed key")
	}
	// Older kernels limit KEYCTL_UPDATE to one page. ADD_KEY can insert a
	// larger fixture, exercising the read-side guard against truncation.
	if _, err := unix.AddKey("user", description, []byte(next+"x"), ring); err != nil {
		t.Fatal("oversized fixture:", err)
	}
	if got, err := Load(); err == nil || got != "" {
		t.Fatal("accepted oversized key")
	}
	for range 2 {
		if err := Forget(); err != nil {
			t.Fatal("forget:", err)
		}
		check("")
	}
}
