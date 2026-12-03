// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
// Package catalog indexes the broker's instrument directory for offline browsing.
package catalog

import (
	"sort"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

var Groups = [...]string{"Все", "Акции", "Облигации", "Фонды", "Фьючерсы", "Индексы", "Валюты", "Прочее"}

func classify(assetType string) (int, string) {
	switch strings.ToUpper(strings.TrimSpace(assetType)) {
	case "EQUITIES", "EQUITY", "STOCK", "SHARE":
		return 1, "Акция"
	case "BONDS", "BOND":
		return 2, "Облигация"
	case "FUNDS", "FUND", "ETF":
		return 3, "Фонд"
	case "FUTURES", "FUTURE":
		return 4, "Фьючерс"
	case "INDICES", "INDEX", "INDEXES":
		return 5, "Индекс"
	case "CURRENCIES":
		return 6, "Валюта"
	case "OPTIONS":
		return 7, "Опцион"
	case "SPREADS":
		return 7, "Спред"
	case "SWAPS":
		return 7, "Своп"
	default:
		return 7, "Прочее"
	}
}

func Kind(assetType string) string {
	_, label := classify(assetType)
	return label
}

// A fixed starting order for the catalog, independent of prices or volumes.
var featured = map[string]int{
	"SBER@MISX": 1, "GAZP@MISX": 2, "LKOH@MISX": 3, "VTBR@MISX": 4,
	"ROSN@MISX": 5, "T@MISX": 6, "YDEX@MISX": 7, "AFLT@MISX": 8,
	"GMKN@MISX": 9, "NVTK@MISX": 10, "PLZL@MISX": 11, "MOEX@MISX": 12,
	"LQDT@MISX": 13, "SBMM@MISX": 14,
}

func priority(row domain.Listing) int {
	if row.MIC != "MISX" {
		return len(featured) + 2
	}
	if n := featured[row.Symbol]; n > 0 {
		return n
	}
	return len(featured) + 1
}

type searchKey struct{ symbol, isin, name string }

func fold(s string) string { return strings.ReplaceAll(strings.ToUpper(s), "Ё", "Е") }

type Index struct {
	list     []domain.Listing
	keys     []searchKey
	bySymbol map[string]int
	end      [len(Groups)]int
}

// New takes ownership of list. Grouping once makes empty searches and
// switching filters simple views into the same backing array.
func New(list []domain.Listing) *Index {
	classes := make(map[string]int)
	for _, row := range list {
		if classes[row.Type] == 0 {
			classes[row.Type], _ = classify(row.Type)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if x, y := classes[a.Type], classes[b.Type]; x != y {
			return x < y
		}
		if x, y := priority(a), priority(b); x != y {
			return x < y
		}
		return a.Symbol < b.Symbol
	})
	idx := &Index{list: list, keys: make([]searchKey, len(list)), bySymbol: make(map[string]int, len(list))}
	for i, row := range list {
		idx.bySymbol[row.Symbol] = i
		idx.keys[i] = searchKey{fold(row.Symbol), fold(row.ISIN), fold(row.Name)}
		idx.end[classes[row.Type]]++
	}
	for i := 1; i < len(Groups); i++ {
		idx.end[i] += idx.end[i-1]
	}
	return idx
}

func (idx *Index) Find(symbol string) (domain.Listing, bool) {
	if idx != nil {
		if i, ok := idx.bySymbol[symbol]; ok {
			return idx.list[i], true
		}
	}
	return domain.Listing{}, false
}

// A venue suffix may disambiguate a symbol, but must not match a search
// for a single letter like S against every listing on MISX.
func (k searchKey) rank(q string) byte {
	ticker, _ := domain.SplitSymbol(k.symbol)
	switch {
	case q == ticker || q == k.symbol:
		return 1
	case q == k.isin:
		return 2
	case strings.HasPrefix(k.symbol, q):
		return 3
	case strings.HasPrefix(k.isin, q):
		return 4
	case strings.HasPrefix(k.name, q):
		return 5
	case strings.Contains(ticker, q):
		return 6
	case strings.Contains(k.isin, q):
		return 7
	case strings.Contains(k.name, q):
		return 8
	}
	return 0
}

// Search returns all matches in relevance order. Treat the result as read-only.
func (idx *Index) Search(query string, group int) []domain.Listing {
	if idx == nil || group < 0 || group >= len(Groups) {
		return nil
	}
	list, keys := idx.list, idx.keys
	if group != 0 {
		lo, hi := idx.end[group-1], idx.end[group]
		list, keys = list[lo:hi:hi], keys[lo:hi]
	}
	q := fold(strings.TrimSpace(query))
	if q == "" {
		return list
	}
	// Counting sort keeps the directory's order within each rank. Only
	// one byte of scratch space per listing, with no per-match strings.
	ranks := make([]byte, len(keys))
	var offsets [1 + 8*2]int
	for i, key := range keys {
		// Prefer a MOEX listing on ties, even when the same ticker
		// denotes a different asset class on another venue.
		rank := key.rank(q) * 2
		if rank != 0 && list[i].MIC == "MISX" {
			rank--
		}
		ranks[i] = rank
		offsets[rank]++
	}
	total := 0
	for i := 1; i < len(offsets); i++ {
		offsets[i], total = total, total+offsets[i]
	}
	if total == 0 {
		return nil
	}
	out := make([]domain.Listing, total)
	for i, rank := range ranks {
		if rank != 0 {
			out[offsets[rank]] = list[i]
			offsets[rank]++
		}
	}
	return out
}
