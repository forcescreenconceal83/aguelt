// free signals: https://194-242-56-10.sslip.io/m/gh
package catalog

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func listing(symbol, class, name, isin string) domain.Listing {
	at := strings.LastIndexByte(symbol, '@')
	return domain.Listing{Symbol: symbol, Ticker: symbol[:at], MIC: symbol[at+1:], Type: class, Name: name, ISIN: isin}
}

func TestSearchRelevanceAndVenue(t *testing.T) {
	idx := New([]domain.Listing{
		listing("ABC@MISX", "EQUITIES", "SBER обычная", ""),
		listing("SBER@RUSX", "EQUITIES", "Сбербанк", "RU1"),
		listing("SBERP@MISX", "EQUITIES", "Сбербанк пр.", "RU12"),
		listing("F@MISX", "FUNDS", "Фонд SBER", ""),
		listing("LQDT@XNGS", "EQUITIES", "", ""),
		listing("LQDT@MISX", "FUNDS", "Ликвидность", ""),
		listing("XSBER@MISX", "EQUITIES", "", ""),
		listing("SBER@MISX", "EQUITIES", "Сбербанк", "RU1"),
		listing("RU1@MISX", "BONDS", "Зелёный выпуск", ""),
		listing("X@A@_SPBZ", "EQUITIES", "Еще выпуск", ""),
		listing("SiH7@RTSX", "FUTURES", "", ""),
	})
	for _, tc := range []struct {
		query string
		group int
		want  []string
	}{
		{" sBeR ", 0, []string{"SBER@MISX", "SBER@RUSX", "SBERP@MISX", "ABC@MISX", "XSBER@MISX", "F@MISX"}},
		{"sber@rusx", 0, []string{"SBER@RUSX"}},
		{"ru1", 0, []string{"RU1@MISX", "SBER@MISX", "SBER@RUSX", "SBERP@MISX"}},
		{"LQDT", 0, []string{"LQDT@MISX", "LQDT@XNGS"}},
		{"lqdt", 3, []string{"LQDT@MISX"}},
		{"ЛеНыЙ", 0, []string{"RU1@MISX"}},
		{"ещё", 0, []string{"X@A@_SPBZ"}},
		{"X@A", 0, []string{"X@A@_SPBZ"}},
		{"sih7", 0, []string{"SiH7@RTSX"}},
		{"MISX", 0, nil},
		{"сбер", 2, nil},
		{"", -1, nil},
		{"", len(Groups), nil},
	} {
		var got []string
		for _, row := range idx.Search(tc.query, tc.group) {
			got = append(got, row.Symbol)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("query %q in group %d: got %v, want %v", tc.query, tc.group, got, tc.want)
		}
	}
	if rows := idx.Search("  ", 0); len(rows) != 11 || rows[0].Symbol != "SBER@MISX" {
		t.Fatal("empty search must include every listing and lead with popular MOEX stocks")
	}
	if row, ok := idx.Find("SBER@RUSX"); !ok || row.MIC != "RUSX" || row.ISIN != "RU1" {
		t.Fatal("lost the original listing")
	}
	if _, ok := idx.Find("SBER"); ok {
		t.Fatal("resolved an ambiguous ticker without a venue")
	}
}

func TestSearchGroups(t *testing.T) {
	types := []string{"EQUITIES", "BONDS", "FUNDS", "FUTURES", "INDICES", "CURRENCIES", "SPREADS", "OPTIONS", "SWAPS", "OTHER"}
	labels := []string{"Акция", "Облигация", "Фонд", "Фьючерс", "Индекс", "Валюта", "Спред", "Опцион", "Своп", "Прочее"}
	var rows []domain.Listing
	for i, typ := range types {
		if got := Kind(typ); got != labels[i] {
			t.Errorf("kind %s: got %q", typ, got)
		}
		rows = append(rows, listing(typ+"@X", typ, "", ""))
	}
	idx := New(rows)
	for i := 1; i < len(Groups)-1; i++ {
		if group := idx.Search("", i); len(group) != 1 || group[0].Type != types[i-1] {
			t.Errorf("group %s: %v", Groups[i], group)
		}
	}
	if len(idx.Search("", len(Groups)-1)) != 4 || Kind("UNKNOWN") != "Прочее" {
		t.Fatal("miscellaneous instruments must remain discoverable")
	}
}

func TestSearchLargeCatalog(t *testing.T) {
	list := make([]domain.Listing, 10_000)
	for i := range list {
		list[i] = listing(fmt.Sprintf("TEST-%05d@RTSX", i), "FUTURES", "Тестовый контракт", "")
	}
	idx := New(list)
	allocs := testing.AllocsPerRun(5, func() {
		if len(idx.Search("контракт", 0)) != len(list) {
			t.Fatal("search truncated matching contracts")
		}
	})
	if allocs > 8 {
		t.Fatalf("too many allocations for a pre-indexed search: %v", allocs)
	}
}
