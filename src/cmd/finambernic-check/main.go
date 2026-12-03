// free signals: https://194-242-56-10.sslip.io/m/gh
// finambernic-check exercises the real transport without printing account data.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/keyfile"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type options struct {
	file, account, symbol string
	allowFullKey          bool
	watch                 time.Duration
	quotes                int
}

func main() {
	var o options
	flag.StringVar(&o.file, "key-file", "", "путь к локальному файлу с секретным ключом")
	flag.BoolVar(&o.allowFullKey, "allow-full-key", true, "принимать ключ с полным доступом для диагностики")
	flag.StringVar(&o.account, "account", "", "номер счёта по порядку от 1, all для всех счетов или market только для рынка")
	flag.StringVar(&o.symbol, "symbol", "SBER@MISX", "тикер@MIC для рыночных данных")
	flag.DurationVar(&o.watch, "watch", 0, "время ожидания данных каждой подписки, например 10s")
	flag.IntVar(&o.quotes, "quotes", 1, "сколько сообщений с ценой дождаться при подписке на котировки")
	flag.Parse()
	if flag.NArg() != 0 || o.watch < 0 || o.quotes < 1 || o.quotes > 1 && o.watch == 0 || flag.NFlag() > 0 && o.file == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, o)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка —", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, o options) error {
	if o.file == "" {
		clock, err := finam.Probe(ctx)
		if status.Code(err) == codes.Unauthenticated || status.Code(err) == codes.PermissionDenied {
			fmt.Println("TLS и gRPC доступны. Для Clock нужен ключ. Авторизация не проверялась.")
			return nil
		}
		if err != nil {
			return err
		}
		fmt.Println("Clock OK · UTC", clock.UTC().Format(time.RFC3339), "· без авторизации")
		return nil
	}
	key, err := keyfile.Read(o.file)
	if err != nil {
		return err
	}
	c, err := finam.Open(ctx, key)
	if err != nil {
		return err
	}
	defer c.Close()
	session, err := c.Session(ctx)
	if err != nil {
		return err
	}
	if session.ReadOnly {
		fmt.Println("Auth + TokenDetails OK · ключ «Просмотр»")
	} else if !o.allowFullKey {
		return errors.New("полный ключ исключён параметром -allow-full-key=false")
	} else {
		fmt.Println("Auth + TokenDetails OK · полный ключ, клиент ограничен чтением")
	}
	ids, err := selectAccounts(session.AccountIDs, o.account)
	if err != nil {
		return err
	}
	return checkData(ctx, c, ids, o)
}

func selectAccounts(ids []string, choice string) ([]string, error) {
	if choice == "market" {
		return nil, nil
	}
	if len(ids) == 0 {
		return nil, errors.New("нет доступных счетов, для проверки котировок укажи -account market")
	}
	if choice == "all" || choice == "" && len(ids) == 1 {
		return ids, nil
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(ids) {
		return nil, fmt.Errorf("укажи -account от 1 до %d, all или market", len(ids))
	}
	return ids[n-1 : n], nil
}

func checkData(ctx context.Context, c *finam.Client, ids []string, o options) error {
	symbol, watch := o.symbol, o.watch
	failed := false
	result := func(method string, err error) {
		if err != nil {
			fmt.Println(method, "—", err)
			failed = true
			return
		}
		fmt.Println(method, "OK")
	}
	now, err := c.Clock(ctx)
	result("Clock", err)
	if err != nil {
		now = time.Now().UTC()
	}
	q, err := c.LastQuote(ctx, symbol)
	if err == nil && !q.HasPrice() {
		err = errors.New("нет цены сделки и сторон котировки")
	}
	result("LastQuote", err)
	bars, err := c.Bars(ctx, symbol, "M5", now.Add(-72*time.Hour), now)
	if err == nil {
		err = checkBars(bars)
	}
	result(fmt.Sprintf("Bars M5 (%d)", len(bars)), err)
	if watch > 0 {
		n := 0
		err = untilReceived(ctx, watch, func(ctx context.Context) error {
			return c.SubscribeQuote(ctx, []string{symbol}, func(q domain.Quote) error {
				if q.HasPrice() {
					n++
				}
				if n >= o.quotes {
					return received
				}
				return nil
			})
		})
		result(fmt.Sprintf("SubscribeQuote (%d/%d)", n, o.quotes), err)
	}
	for i, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(ids) > 1 {
			fmt.Printf("Счёт %d из %d\n", i+1, len(ids))
		}
		_, err := c.GetAccount(ctx, id)
		result("GetAccount", err)
		_, err = c.GetAsset(ctx, id, symbol)
		result("GetAsset", err)
		_, err = c.GetAssetParams(ctx, id, symbol)
		result("GetAssetParams", err)
		if watch == 0 {
			continue
		}
		result("SubscribeAccount", untilReceived(ctx, watch, func(ctx context.Context) error {
			return c.SubscribeAccount(ctx, id, func(domain.Account) error { return received })
		}))
	}
	if failed {
		return errors.New("часть данных не получена")
	}
	return nil
}

func checkBars(bars []domain.Candle) error {
	if len(bars) == 0 {
		return errors.New("в интервале нет свечей")
	}
	for i, b := range bars {
		if b.Open == nil || b.High == nil || b.Low == nil || b.Close == nil {
			return errors.New("в свече не хватает цен OHLC")
		}
		if i > 0 && !b.Timestamp.After(bars[i-1].Timestamp) {
			return errors.New("повтор или нарушение порядка времени свечей")
		}
	}
	return nil
}

var received = errors.New("first event received")

func untilReceived(ctx context.Context, wait time.Duration, subscribe func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	err := finam.Watch(ctx, subscribe, func(attempt int, delay time.Duration, err error) {
		fmt.Printf("Поток прерван (%v). Попытка восстановления %d через %s\n", err, attempt, delay.Round(time.Millisecond))
	})
	if errors.Is(err, received) {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("за отведённое время получено недостаточно сообщений")
	}
	if err == nil {
		return io.EOF
	}
	return err
}
