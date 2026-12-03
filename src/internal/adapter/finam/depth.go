// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"

	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc"
)

func (c *Client) OrderBook(ctx context.Context, symbol string) (domain.Depth, error) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return domain.Depth{}, errors.New("OrderBook: symbol is required")
	}
	ctx, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return domain.Depth{}, err
	}
	defer cancel()
	res, err := c.market.OrderBook(ctx, &md.OrderBookRequest{Symbol: symbol})
	if err != nil {
		return domain.Depth{}, rpcError("OrderBook", err)
	}
	if res.GetOrderbook() == nil || res.Symbol != "" && res.Symbol != symbol {
		return domain.Depth{}, errMarketResponse
	}
	var b depthBook
	for _, row := range res.Orderbook.Rows {
		if err := ctx.Err(); err != nil {
			return domain.Depth{}, err
		}
		if err := b.apply(row, md.StreamOrderBook_Row_Action(row.GetAction()), true); err != nil {
			return domain.Depth{}, err
		}
	}
	return b.snapshot(symbol), nil
}

// SubscribeOrderBook assembles the stream in order before handing each complete
// book to the caller. A reconnect always needs its own initial snapshot.
func (c *Client) SubscribeOrderBook(ctx context.Context, symbol string, emit func(domain.Depth) error) error {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" || emit == nil {
		return errors.New("SubscribeOrderBook: symbol and callback are required")
	}
	ctx, cancel, err := c.authorize(ctx, "", readStream)
	if err != nil {
		return err
	}
	defer cancel()
	var book *depthBook
	return subscribe(ctx, c, "SubscribeOrderBook", wsRequest{Type: "ORDER_BOOK", Data: wsData{Symbol: symbol}},
		func() (grpc.ServerStreamingClient[md.SubscribeOrderBookResponse], error) {
			return c.market.SubscribeOrderBook(ctx, &md.SubscribeOrderBookRequest{Symbol: symbol})
		}, func(res *md.SubscribeOrderBookResponse) error {
			if len(res.GetOrderBook()) == 0 {
				return errMarketResponse
			}
			for _, msg := range res.OrderBook {
				if err := ctx.Err(); err != nil {
					return err
				}
				if msg.GetSymbol() != symbol {
					return errMarketResponse
				}
				if msg.IsDataSnapshot {
					book = &depthBook{}
				}
				if book == nil {
					return errMarketResponse
				}
				for _, row := range msg.Rows {
					if err := ctx.Err(); err != nil {
						return err
					}
					if err := book.apply(row, row.GetAction(), msg.IsDataSnapshot); err != nil {
						return err
					}
				}
				if err := emit(book.snapshot(symbol)); err != nil {
					return err
				}
			}
			return nil
		})
}

// Finam uses separate protobuf row types for unary and streaming responses.
type depthRow interface {
	GetPrice() *decimal.Decimal
	GetBuySize() *decimal.Decimal
	GetSellSize() *decimal.Decimal
	GetMpid() string
}

// Bound both the number of prices and the number of participants in a
// long-running stream. Overflow rejects the book rather than truncating it.
const maxDepthEntries = 4096

type depthBook struct {
	bids, asks []depthPrice // ascending, searched by exact numeric price
	entries    int
}

type depthPrice struct {
	value   *big.Rat
	level   domain.DepthLevel
	members map[string]*big.Rat
}

func (b *depthBook) apply(row depthRow, action md.StreamOrderBook_Row_Action, snapshot bool) error {
	switch action {
	case md.StreamOrderBook_Row_ACTION_ADD, md.StreamOrderBook_Row_ACTION_UPDATE, md.StreamOrderBook_Row_ACTION_REMOVE:
	case md.StreamOrderBook_Row_ACTION_UNSPECIFIED:
		if !snapshot {
			return errMarketResponse
		}
	default:
		return errMarketResponse
	}
	price, mpid := domain.Decimal(row.GetPrice().GetValue()), row.GetMpid()
	key := portfolio.Rational(&price)
	if key == nil || len(mpid) > 256 {
		return errMarketResponse
	}
	side, raw := &b.bids, row.GetBuySize()
	if raw == nil {
		side, raw = &b.asks, row.GetSellSize()
		if raw == nil {
			return errMarketResponse
		}
	}
	i, found := slices.BinarySearchFunc(*side, key, func(p depthPrice, target *big.Rat) int {
		return p.value.Cmp(target)
	})
	remove := action == md.StreamOrderBook_Row_ACTION_REMOVE
	size := domain.Decimal(raw.Value)
	var qty *big.Rat
	if !remove {
		qty = portfolio.Rational(&size)
		if qty == nil || qty.Sign() < 0 {
			return errMarketResponse
		}
		remove = qty.Sign() == 0
	}
	if !found {
		if remove {
			return nil
		}
		*side = slices.Insert(*side, i, depthPrice{value: key, level: domain.DepthLevel{Price: price}, members: make(map[string]*big.Rat)})
	}
	p := &(*side)[i]
	previous := p.members[mpid]
	// Sizes are absolute per (side, price, market participant). A repeated
	// ADD replaces the old size, never doubles the displayed liquidity.
	if remove {
		if previous == nil {
			return nil
		}
		delete(p.members, mpid)
		b.entries--
		if len(p.members) == 0 {
			*side = slices.Delete(*side, i, i+1)
			return nil
		}
	} else {
		if previous == nil {
			if b.entries >= maxDepthEntries {
				return errMarketResponse
			}
			b.entries++
		}
		p.members[mpid] = qty
		if len(p.members) == 1 {
			p.level.Size = size
			return nil
		}
	}
	// Adjust only the changed participant even on a large shared level.
	sum := portfolio.Rational(&p.level.Size)
	if sum == nil {
		return errMarketResponse
	}
	if previous != nil {
		sum.Sub(sum, previous)
	}
	if !remove {
		sum.Add(sum, qty)
	}
	total := portfolio.ExactDecimal(sum)
	if total == nil {
		return errMarketResponse
	}
	p.level.Size = *total
	return nil
}

func (b *depthBook) snapshot(symbol string) domain.Depth {
	d := domain.Depth{Symbol: symbol, Bids: make([]domain.DepthLevel, len(b.bids)), Asks: make([]domain.DepthLevel, len(b.asks))}
	for i := range b.bids {
		d.Bids[len(b.bids)-1-i] = b.bids[i].level
	}
	for i := range b.asks {
		d.Asks[i] = b.asks[i].level
	}
	return d
}
