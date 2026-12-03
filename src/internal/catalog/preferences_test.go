// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestPreferences(t *testing.T) {
	var p Preferences
	for _, s := range []string{"SBER@MISX", "SBER@RUSX", "SBER@MISX"} {
		p.Toggle(s)
	}
	if p.Starred("SBER@MISX") || !p.Starred("SBER@RUSX") {
		t.Fatal("starring one venue affected another")
	}
	for i := range 10 {
		p.Remember(fmt.Sprintf("%d@X", i))
	}
	p.Remember("4@X")
	p.Remember("4@X")
	if !slices.Equal(p.Recent, []string{"4@X", "9@X", "8@X", "7@X", "6@X", "5@X", "3@X", "2@X"}) {
		t.Fatalf("unexpected recent order: %v", p.Recent)
	}
	for _, invalid := range []string{"", "SBER", "@MISX", "SBER@", "A@M X", "a\n@X", "  text @X", strings.Repeat("x", 1000) + "@X"} {
		p.Remember(invalid)
		p.Toggle(invalid)
		if p.Starred(invalid) || slices.Contains(p.Recent, invalid) {
			t.Fatal("remembered something other than a complete listing symbol")
		}
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lists", "catalog.json")
	if p, err := Load(path); err != nil || len(p.Favorites)+len(p.Recent) != 0 {
		t.Fatal("a first launch should have empty lists")
	}
	p := Preferences{Favorites: []string{"USD/RUB@MISX", "A B@X", "X@A@_SPBZ"}, Recent: []string{"SiH7@RTSX"}}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	p.Toggle("USD/RUB@MISX")
	p.Remember("X@A@_SPBZ")
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Preferences{Recent: []string{"raw query"}}); err == nil {
		t.Fatal("accepted a query as a recent result")
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("earlier preferences were lost: %+v, %v", got, err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatal("leftover temporary preferences")
	}
}

func TestPreferencesBounds(t *testing.T) {
	var p Preferences
	if _, err := Load(""); err == nil || Save("", p) == nil {
		t.Fatal("empty paths must be rejected")
	}
	for i := range MaxFavorites + 1 {
		p.Toggle(fmt.Sprintf("TEST%d@X", i))
	}
	if len(p.Favorites) != MaxFavorites || !p.Starred("TEST0@X") {
		t.Fatal("favorites overflow or eviction")
	}
	p.Toggle("TEST0@X")
	p.Toggle("NEW@X")
	if !p.Starred("NEW@X") || p.Starred("TEST0@X") {
		t.Fatal("could not replace a favorite at capacity")
	}
	path := filepath.Join(t.TempDir(), "lists.json")
	for _, bad := range []string{
		"null", `{} {}`, `{"recent":["bad"]}`, `{"favorites":["A@X","A@X"]}`,
		`{"recent":["A@X"],"query":"unwanted"}`, "{}" + strings.Repeat(" ", maxFileBytes),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(path); err == nil || len(got.Favorites)+len(got.Recent) != 0 {
			t.Fatal("accepted malformed, partial or oversized preferences")
		}
	}
	if err := Save(path, Preferences{Favorites: append(p.Favorites, "EXTRA@X")}); err == nil {
		t.Fatal("saved more favorites than supported")
	}
}
