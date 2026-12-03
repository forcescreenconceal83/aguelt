// Package resume keeps a login in the Linux user's kernel keyring. It survives
// process exit, but not a reboot. Other processes under the same UID can read it.
package resume

import (
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	ring      = unix.KEY_SPEC_USER_KEYRING
	ownerOnly = 0x003f0000 // KEY_USR_ALL, no possessor, group or other rights
	// Room for a 4096-byte token plus authenticated encryption and base64.
	maxSize = 5506
)

var description = "com.github.Fooxboy.Finambernic:resume:v1"

func Supported() bool {
	_, err := unix.KeyctlGetKeyringID(ring, true)
	return err == nil
}

func valid(secret []byte) bool {
	if len(secret) == 0 || len(secret) > maxSize {
		return false
	}
	for _, b := range secret {
		if b < '!' || b > '~' {
			return false
		}
	}
	return true
}

func find() (int, error) {
	id, err := unix.KeyctlSearch(ring, "user", description, 0)
	if err == unix.ENOKEY || err == unix.EKEYREVOKED || err == unix.EKEYEXPIRED {
		return 0, nil
	}
	return id, err
}

func Load() (string, error) {
	id, err := find()
	if err != nil || id == 0 {
		return "", err
	}
	meta, err := unix.KeyctlString(unix.KEYCTL_DESCRIBE, id)
	if err != nil {
		return "", err
	}
	fields := strings.SplitN(meta, ";", 5)
	if len(fields) != 5 || fields[1] != strconv.Itoa(unix.Geteuid()) {
		return "", unix.EACCES
	}
	perm, err := strconv.ParseUint(fields[3], 16, 32)
	if err != nil || perm != ownerOnly {
		return "", unix.EACCES
	}
	buf := make([]byte, maxSize)
	defer clear(buf)
	n, err := unix.KeyctlBuffer(unix.KEYCTL_READ, id, buf, 0)
	if err != nil {
		return "", err
	}
	// KEYCTL_READ returns the full length even when the buffer was too small.
	if n <= 0 || n > len(buf) || !valid(buf[:n]) {
		return "", unix.EINVAL
	}
	return string(buf[:n]), nil
}

func Save(secret string) error {
	if !valid([]byte(secret)) {
		return unix.EINVAL
	}
	// Stage a non-secret placeholder on this thread. Only link the finished
	// key into the user's keyring once it has private permissions and data.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const stage = unix.KEY_SPEC_THREAD_KEYRING
	id, err := unix.AddKey("user", description, []byte{0}, stage)
	if err != nil {
		return err
	}
	defer unix.KeyctlInt(unix.KEYCTL_UNLINK, id, stage, 0, 0)
	if err := unix.KeyctlSetperm(id, ownerOnly); err != nil {
		return err
	}
	buf := []byte(secret)
	defer clear(buf)
	// KEYCTL_UPDATE on the stock kernel rejects payloads larger than a
	// page. ADD_KEY updates the same writable "user" key by description.
	updated, err := unix.AddKey("user", description, buf, stage)
	if err != nil {
		return err
	}
	if updated != id {
		unix.KeyctlInt(unix.KEYCTL_REVOKE, updated, 0, 0, 0)
		unix.KeyctlInt(unix.KEYCTL_UNLINK, updated, stage, 0, 0)
		return unix.EACCES
	}
	if _, err := unix.KeyctlInt(unix.KEYCTL_LINK, id, ring, 0, 0); err != nil {
		unix.KeyctlInt(unix.KEYCTL_REVOKE, id, 0, 0, 0)
		return err
	}
	return nil
}

func Forget() error {
	id, err := find()
	if err != nil || id == 0 {
		return err
	}
	// Revocation also invalidates any other links to the key.
	if _, err := unix.KeyctlInt(unix.KEYCTL_REVOKE, id, 0, 0, 0); err != nil && err != unix.EKEYREVOKED && err != unix.ENOKEY {
		return err
	}
	unix.KeyctlInt(unix.KEYCTL_UNLINK, id, ring, 0, 0)
	return nil
}
