// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"errors"
	"testing"
	"time"

	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func marketDecimal(s string) *decimal.Decimal { return &decimal.Decimal{Value: s} }

func TestMergeQuoteSnapshotDeltaAndReset(t *testing.T) {
	const symbol = "AFLT@MISX"
	ts := &timestamppb.Timestamp{Seconds: 123, Nanos: 456}
	snapshot, err := mergeQuote(symbol, domain.Quote{}, &md.Quote{
		IsDataSnapshot: true, Timestamp: ts, BidTime: ts, AskTime: ts, AskSize: marketDecimal("15"),
		Last: marketDecimal("31.8100"), Bid: marketDecimal("31.80"), Ask: marketDecimal("31.82"),
		Additions: &md.Quote_Option_{Option: &md.Quote_Option{Delta: marketDecimal("-0.12"), Vega: marketDecimal("1.2")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	update, err := mergeQuote(symbol, snapshot, &md.Quote{
		Symbol: symbol, Ask: marketDecimal("0"),
		Additions: &md.Quote_Option_{Option: &md.Quote_Option{Delta: marketDecimal("0.13")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if update.Symbol != symbol || update.IsDataSnapshot || update.Timestamp != ts.AsTime() || update.BidTime != ts.AsTime() ||
		*update.Last != "31.8100" || *update.Bid != "31.80" || *update.Ask != "0" || update.Volume != nil ||
		!update.AskTime.IsZero() || update.AskSize != nil ||
		*update.Option.Delta != "0.13" || *update.Option.Vega != "1.2" {
		t.Fatalf("incorrect delta merge: %+v", update)
	}
	if *snapshot.Ask != "31.82" || *snapshot.Option.Delta != "-0.12" {
		t.Fatal("previously delivered quote mutated")
	}
	reset, err := mergeQuote(symbol, update, &md.Quote{IsDataSnapshot: true, Last: marketDecimal("32")})
	if err != nil || !reset.IsDataSnapshot || reset.Option != nil || reset.Bid != nil || reset.Ask != nil || !reset.Timestamp.IsZero() || *reset.Last != "32" {
		t.Fatalf("failed to replace snapshot: %+v, %v", reset, err)
	}
}

func TestMergeQuoteOlderDeltaAndSnapshot(t *testing.T) {
	q := domain.Quote{Symbol: "AFLT@MISX", Timestamp: time.Unix(100, 0).UTC(), IsDataSnapshot: true}
	for _, snapshot := range []bool{false, true} {
		got, err := mergeQuote(q.Symbol, q, &md.Quote{IsDataSnapshot: snapshot, Timestamp: &timestamppb.Timestamp{Seconds: 99}, Bid: marketDecimal("22")})
		if !errors.Is(err, errStaleQuote) || got != q {
			t.Fatalf("stale event overwrote newer quote: %+v, %v", got, err)
		}
	}
}

func TestMergeQuoteInvalidFields(t *testing.T) {
	for _, bad := range []*md.Quote{
		nil, {Symbol: "OTHER"}, {Last: marketDecimal("not-a-price")},
		{AskTime: &timestamppb.Timestamp{Nanos: -1}},
		{Timestamp: &timestamppb.Timestamp{Nanos: 1e9}},
	} {
		if _, err := mergeQuote("AFLT@MISX", domain.Quote{}, bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestBarsRequestIntervalAndTimeframe(t *testing.T) {
	from := time.Date(2026, 1, 1, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	to := from.Add(time.Hour)
	req, err := barsRequest(" AFLT@MISX ", "m5", from, to)
	if err != nil || req.Symbol != "AFLT@MISX" || req.Timeframe != md.TimeFrame_TIME_FRAME_M5 ||
		req.Interval.StartTime.AsTime() != from.UTC() || req.Interval.EndTime.AsTime() != to.UTC() {
		t.Fatalf("invalid request: %v, %v", req, err)
	}
	for _, frame := range []string{"", "UNSPECIFIED", "M4"} {
		if _, err := barsRequest("AFLT@MISX", frame, from, to); err == nil {
			t.Errorf("accepted %q", frame)
		}
	}
	if _, err := barsRequest("AFLT@MISX", "M5", to, from); err == nil {
		t.Fatal("accepted reversed interval")
	}
}

func TestMapCandle(t *testing.T) {
	ts := &timestamppb.Timestamp{Seconds: 42}
	got, err := mapCandle(&md.Bar{Timestamp: ts, Open: marketDecimal("8"), High: marketDecimal("10"),
		Low: marketDecimal("7"), Close: marketDecimal("9.00"), Volume: marketDecimal("9007199254740993")})
	if err != nil || got.Timestamp != ts.AsTime() || *got.Open != "8" || *got.High != "10" || *got.Low != "7" || *got.Close != "9.00" || *got.Volume != "9007199254740993" {
		t.Fatalf("incorrect OHLCV: %+v, %v", got, err)
	}
	for _, bad := range []*md.Bar{nil, {}, {Timestamp: ts, Close: marketDecimal("NaN")}} {
		if _, err := mapCandle(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
