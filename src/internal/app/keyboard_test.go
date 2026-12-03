// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestKeyboardInput(t *testing.T) {
	var k Keyboard
	k.Reset()
	if k.Masked() != KeyPrefix || k.Handle(Help) != None {
		t.Fatal("prefix alone must not trigger authentication")
	}
	for _, key := range []Key{Accept, Right, Refresh, Accept, Up, Accept, Up, Left, Left, Left, Left, Accept} {
		if k.Handle(key) != None {
			t.Fatal("edit triggered a side effect")
		}
	}
	if k.Secret() != KeyPrefix+"aB2_" || k.Masked() != KeyPrefix+"••••" || k.Handle(Help) != Login {
		t.Fatal("unusable key after changing case or wrapping to symbols")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v %v", k, k, &k), "aB2_") {
		t.Fatal("default formatting revealed the secret")
	}
	buf := k.raw
	k.Handle(Toggle)
	if buf[len(buf)-1] != 0 || k.Masked() != KeyPrefix+"•••" {
		t.Fatal("deleted character retained")
	}
	if k.Handle(Back) != Logout || k.raw != nil || k.Masked() != "" {
		t.Fatal("cancel must clear the keyboard")
	}
	for _, b := range buf {
		if b != 0 {
			t.Fatal("key buffer retained data after cancel")
		}
	}
}

func TestKeyboardLayouts(t *testing.T) {
	var k Keyboard
	k.Reset()
	available := ""
	for _, key := range []Key{0, Refresh, Next} {
		k.Handle(key)
		keys := k.Keys()
		if len(keys) != 4*KeyColumns {
			t.Fatal("unequal keyboard dimensions")
		}
		available += keys
		from := k.Selected()
		for range 4 {
			for range KeyColumns {
				k.Handle(Right)
			}
			k.Handle(Down)
		}
		if k.Selected() != from {
			t.Fatal("directional navigation did not wrap")
		}
	}
	for ch := '!'; ch <= '~'; ch++ {
		if !strings.ContainsRune(available, ch) {
			t.Fatalf("unreachable character %q", ch)
		}
	}
	k.Handle(Prev)
	if k.Keys() != upperKeys {
		t.Fatal("switching pages lost letter case")
	}
	k.Handle(Left)
	if k.Keys()[k.Selected()] != 'J' {
		t.Fatal("left did not wrap to row end")
	}
}

func TestKeyboardLengthAndPrefix(t *testing.T) {
	var k Keyboard
	k.Reset()
	for range len(KeyPrefix) + 1 {
		k.Handle(Toggle)
	}
	if k.Len() != 0 || k.Handle(Help) != None {
		t.Fatal("empty editor submitted")
	}
	k.Handle(Accept)
	if k.Secret() != "a" || k.Masked() != "•" {
		t.Fatal("custom token incorrectly masked")
	}
	for range maxKeyBytes {
		k.Handle(Accept)
	}
	if !k.Full() || k.Len() != maxKeyBytes || strings.Contains(k.Masked(), "a") || len([]rune(k.Masked())) > 40 {
		t.Fatal("length or mask limit not respected")
	}
	buf := k.raw
	k.Reset()
	if k.Masked() != KeyPrefix || buf[0] != 0 || buf[len(buf)-1] != 0 {
		t.Fatal("reset reused secret")
	}
	if k.Handle(Close) != Quit || k.Len() != 0 {
		t.Fatal("close retained input")
	}
}
