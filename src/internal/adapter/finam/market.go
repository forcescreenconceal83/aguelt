package finam

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/genproto/googleapis/type/interval"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var errMarketResponse = errors.New("invalid market data response")
var errStaleQuote = errors.New("older quote")

func (c *Client) LastQuote(ctx context.Context, symbol string) (domain.Quote, error) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return domain.Quote{}, errors.New("LastQuote: symbol is required")
	}
	ctx, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return domain.Quote{}, err
	}
	defer cancel()
	res, err := c.market.LastQuote(ctx, &md.QuoteRequest{Symbol: symbol})
	if err != nil {
		return domain.Quote{}, rpcError("LastQuote", err)
	}
	if res.GetSymbol() != "" && res.GetSymbol() != symbol {
		return domain.Quote{}, errMarketResponse
	}
	return mergeQuote(symbol, domain.Quote{}, res.GetQuote())
}

func barsRequest(symbol, timeframe string, from, to time.Time) (*md.BarsRequest, error) {
	symbol = strings.TrimSpace(symbol)
	frame, ok := md.TimeFrame_value["TIME_FRAME_"+strings.ToUpper(strings.TrimSpace(timeframe))]
	if symbol == "" || !ok || frame == 0 {
		return nil, errors.New("Bars: symbol and supported timeframe are required")
	}
	begin, end := timestamppb.New(from), timestamppb.New(to)
	if from.IsZero() || !from.Before(to) || !begin.IsValid() || !end.IsValid() {
		return nil, errors.New("Bars: invalid interval")
	}
	return &md.BarsRequest{Symbol: symbol, Timeframe: md.TimeFrame(frame),
		Interval: &interval.Interval{StartTime: begin, EndTime: end}}, nil
}

// Bars accepts Finam timeframe names without the TIME_FRAME_ prefix, e.g. M5 or D.
func (c *Client) Bars(ctx context.Context, symbol, timeframe string, from, to time.Time) ([]domain.Candle, error) {
	req, err := barsRequest(symbol, timeframe, from, to)
	if err != nil {
		return nil, err
	}
	ctx, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := c.market.Bars(ctx, req)
	if err != nil {
		return nil, rpcError("Bars", err)
	}
	if res == nil || res.Symbol != "" && res.Symbol != req.Symbol {
		return nil, errMarketResponse
	}
	bars := make([]domain.Candle, len(res.Bars))
	for i, raw := range res.Bars {
		bars[i], err = mapCandle(raw)
		if err != nil {
			return nil, fmt.Errorf("Bars: candle %d: %w", i, err)
		}
	}
	return bars, nil
}

// SubscribeQuote delivers assembled quotes in stream order. The callback runs
// synchronously and must treat the shared decimal values as read-only.
// Cancel ctx or return an error to stop.
func (c *Client) SubscribeQuote(ctx context.Context, symbols []string, emit func(domain.Quote) error) error {
	if emit == nil || len(symbols) == 0 {
		return errors.New("SubscribeQuote: symbols and callback are required")
	}
	req := &md.SubscribeQuoteRequest{}
	quotes := make(map[string]domain.Quote, len(symbols))
	for _, s := range symbols {
		s = strings.TrimSpace(s)
		if s == "" {
			return errors.New("SubscribeQuote: empty symbol")
		}
		if _, ok := quotes[s]; !ok {
			quotes[s] = domain.Quote{}
			req.Symbols = append(req.Symbols, s)
		}
	}
	ctx, cancel, err := c.authorize(ctx, "", readStream)
	if err != nil {
		return err
	}
	defer cancel()
	return subscribe(ctx, c, "SubscribeQuote", wsRequest{Type: "QUOTES", Data: wsData{Symbols: req.Symbols}},
		func() (grpc.ServerStreamingClient[md.SubscribeQuoteResponse], error) {
			return c.market.SubscribeQuote(ctx, req)
		}, func(res *md.SubscribeQuoteResponse) error {
			if res == nil {
				return errMarketResponse
			}
			if res.Error != nil {
				return fmt.Errorf("SubscribeQuote: server stream error %d", res.Error.Code)
			}
			for _, raw := range res.Quote {
				if err := ctx.Err(); err != nil {
					return err
				}
				s := raw.GetSymbol()
				prev, ok := quotes[s]
				if !ok {
					return errMarketResponse
				}
				// A subscription can begin with a delta. Never present that sparse
				// message alone as a complete quote for a newly selected instrument.
				if prev.Symbol == "" && !raw.IsDataSnapshot {
					var err error
					prev, err = c.LastQuote(ctx, s)
					if err != nil {
						return err
					}
				}
				next, err := mergeQuote(s, prev, raw)
				if errors.Is(err, errStaleQuote) {
					if quotes[s].Symbol != "" {
						continue
					}
					// First delta predates LastQuote. Publish the newer baseline once.
					next = prev
				} else if err != nil {
					return err
				}
				quotes[s] = next
				if err := emit(next); err != nil {
					return err
				}
			}
			return nil
		})
}

// Decimal fields have presence in protobuf. Only omitted fields are retained
// across a delta. Decimal.Value itself can legitimately contain "0".
type marketField struct {
	dst **domain.Decimal
	src *decimal.Decimal
}

func readMarketFields(fields ...marketField) error {
	for _, f := range fields {
		if f.src == nil {
			continue
		}
		value, err := number(f.src)
		if err != nil {
			return err
		}
		*f.dst = value
	}
	return nil
}

func mapCandle(b *md.Bar) (domain.Candle, error) {
	if !b.GetTimestamp().IsValid() {
		return domain.Candle{}, errMarketResponse
	}
	out := domain.Candle{Timestamp: b.Timestamp.AsTime(), IsDataSnapshot: b.IsDataSnapshot}
	if err := readMarketFields(
		marketField{&out.Open, b.Open}, marketField{&out.High, b.High}, marketField{&out.Low, b.Low},
		marketField{&out.Close, b.Close}, marketField{&out.Volume, b.Volume},
	); err != nil {
		return domain.Candle{}, err
	}
	return out, nil
}

func mergeQuote(symbol string, q domain.Quote, raw *md.Quote) (domain.Quote, error) {
	if raw == nil || raw.Symbol != "" && raw.Symbol != symbol {
		return domain.Quote{}, errMarketResponse
	}
	if raw.Timestamp != nil {
		if !raw.Timestamp.IsValid() {
			return domain.Quote{}, errMarketResponse
		}
		// LastQuote may already include queued updates preceding its timestamp.
		if raw.Timestamp.AsTime().Before(q.Timestamp) {
			return q, errStaleQuote
		}
	}
	if raw.IsDataSnapshot {
		q = domain.Quote{}
	}
	q.Symbol = symbol
	if raw.Timestamp != nil {
		q.Timestamp = raw.Timestamp.AsTime()
	}
	q.IsDataSnapshot = raw.IsDataSnapshot
	if raw.AskTime != nil {
		if !raw.AskTime.IsValid() {
			return domain.Quote{}, errMarketResponse
		}
		q.AskTime = raw.AskTime.AsTime()
	}
	if raw.BidTime != nil {
		if !raw.BidTime.IsValid() {
			return domain.Quote{}, errMarketResponse
		}
		q.BidTime = raw.BidTime.AsTime()
	}
	if err := readMarketFields(
		marketField{&q.Ask, raw.Ask}, marketField{&q.AskSize, raw.AskSize},
		marketField{&q.Bid, raw.Bid}, marketField{&q.BidSize, raw.BidSize},
		marketField{&q.Last, raw.Last}, marketField{&q.LastSize, raw.LastSize},
		marketField{&q.Volume, raw.Volume}, marketField{&q.Turnover, raw.Turnover},
		marketField{&q.Open, raw.Open}, marketField{&q.High, raw.High},
		marketField{&q.Low, raw.Low}, marketField{&q.Close, raw.Close},
		marketField{&q.Change, raw.Change}, marketField{&q.OpenInterest, raw.OpenInterest},
	); err != nil {
		return domain.Quote{}, err
	}
	// A removed order's old size or time cannot describe a new order.
	if q.Ask != nil && q.Ask.IsZero() {
		q.AskTime, q.AskSize = time.Time{}, nil
	}
	if q.Bid != nil && q.Bid.IsZero() {
		q.BidTime, q.BidSize = time.Time{}, nil
	}
	if opt := raw.GetOption(); opt != nil {
		var o domain.OptionQuote
		if q.Option != nil {
			o = *q.Option
		}
		if err := readMarketFields(
			marketField{&o.OpenInterest, opt.OpenInterest},
			marketField{&o.ImpliedVolatility, opt.ImpliedVolatility},
			marketField{&o.TheoreticalPrice, opt.TheoreticalPrice},
			marketField{&o.Delta, opt.Delta}, marketField{&o.Gamma, opt.Gamma},
			marketField{&o.Theta, opt.Theta}, marketField{&o.Vega, opt.Vega}, marketField{&o.Rho, opt.Rho},
		); err != nil {
			return domain.Quote{}, err
		}
		q.Option = &o
	}
	return q, nil
}
