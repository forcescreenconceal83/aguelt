// free signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestTradeSoundsCommandResult(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mode   app.BookMode
		status order.Status
		want   sound.Cue
	}{
		{"accepted", app.Placing, order.StatusNew, sound.Accepted},
		{"stop is waiting", app.Placing, order.Watching, sound.Accepted},
		{"partially filled", app.Placing, order.Partial, sound.Accepted},
		{"instant fill", app.Placing, order.Filled, sound.Filled},
		{"rejected", app.Placing, order.Rejected, sound.Rejected},
		{"broker rejection", app.Placing, order.DeniedByBroker, sound.Rejected},
		{"exchange rejection", app.Placing, order.RejectedByExchange, sound.Rejected},
		{"pending placement", app.Placing, order.PendingNew, sound.Silent},
		{"forwarding", app.Placing, order.Forwarding, sound.Silent},
		{"waiting", app.Placing, order.Waiting, sound.Silent},
		{"failed", app.Placing, order.Failed, sound.Error},
		{"pending cancellation", app.Cancelling, order.PendingCancel, sound.Silent},
		{"confirmed cancellation", app.Cancelling, order.Canceled, sound.Cancelled},
		{"filled while cancelling", app.Cancelling, order.Filled, sound.Filled},
		{"unfamiliar status", app.Placing, 99, sound.Silent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var cues tradeSounds
			row := sampleState()
			row.Status = tt.status
			b := app.Book{Mode: tt.mode}
			reply := bookReply{tradeResult: tradeResult{state: row}}
			if got := cues.reply("first", &b, reply); got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
			if cues.reply("first", &b, reply) != sound.Silent {
				t.Fatal("duplicate response replayed")
			}
		})
	}
}

func TestTradeSoundsUnknownPlacement(t *testing.T) {
	var cues tradeSounds
	b := app.Book{Mode: app.Placing}
	if cues.reply("first", &b, bookReply{tradeResult: rejected("blocked")}) != sound.Blocked {
		t.Fatal("local refusal treated as broker rejection")
	}
	row := sampleState()
	prev := row
	prev.Uncertain, prev.ID, prev.Status = true, "", 0
	if got := cues.reply("first", &b, bookReply{tradeResult: tradeResult{state: prev}}); got != sound.Error {
		t.Fatal("missing uncertainty warning")
	}
	b.Show(prev)
	reply := bookReply{tradeResult: tradeResult{state: row}}
	if cues.reply("other", &b, reply) != sound.Silent || cues.reply("first", &b, bookReply{failed: true}) != sound.Silent {
		t.Fatal("stale or failed refresh announced")
	}
	reply.state.ClientID = "unrelated"
	if cues.reply("first", &b, reply) != sound.Silent {
		t.Fatal("unrelated order reconciled")
	}
	reply.state = row
	if cues.reply("first", &b, reply) != sound.Accepted {
		t.Fatal("confirmed order was not announced")
	}
	b.Show(row)
	reply.state.Status = order.Partial
	if cues.reply("first", &b, reply) != sound.Silent {
		t.Fatal("partial fill announced a second acceptance")
	}
	b.Show(reply.state)
	reply.state.Status = order.Filled
	if cues.reply("first", &b, reply) != sound.Filled || cues.reply("first", &b, reply) != sound.Silent {
		t.Fatal("full fill must sound once")
	}
}

func TestTradeSoundsFillBeforeCancel(t *testing.T) {
	src := sampleTrader()
	b := app.Book{Mode: app.Cancelling, Current: src.current}
	src.current.Status, src.current.Executed, src.current.Remaining = order.Filled, src.current.Quantity, "0"
	result := cancelTrade(t.Context(), src, testJournal(t), "first", b.Current)
	if !result.notSent || len(src.canceled) != 0 {
		t.Fatal("cancellation reached broker after known fill")
	}
	var cues tradeSounds
	reply := bookReply{tradeResult: result}
	if cues.reply("first", &b, reply) != sound.Filled || cues.reply("first", &b, reply) != sound.Silent {
		t.Fatal("expected one fill during the pre-cancel check")
	}
	reply.state.ID = "other"
	if got := cues.reply("first", &b, reply); got == sound.Filled {
		t.Fatal("announced fill for unrelated order")
	}
}

func TestTradeSoundsPlacementRejection(t *testing.T) {
	for _, code := range []codes.Code{codes.InvalidArgument, codes.FailedPrecondition} {
		t.Run(code.String(), func(t *testing.T) {
			src, j := sampleTrader(), testJournal(t)
			src.placeErr = status.Error(code, "private")
			result := submit(t.Context(), src, j, "first", reviewTicket(t, src))
			if len(src.placed) != 1 || !result.notSent {
				t.Fatal("expected a definitive refusal")
			}
			term := bookDevice(t, src, j)
			out := &tradeSoundSink{}
			term.audio.output = out
			term.model.Sound.Settings = sound.DefaultSettings()
			term.model.Sound.Settings.Interface = false
			term.model.Book.Mode = app.Placing
			ch := make(chan bookReply, 1)
			ch <- bookReply{tradeResult: result}
			term.operation = bookOperation{mode: app.Placing, account: "first", reply: ch}
			term.pollBook(time.Now())
			if out.calls != 1 || term.audio.last != sound.Rejected {
				t.Fatal("broker rejection muted with interface clicks")
			}
		})
	}
}

func TestTradeSoundsNoFalseRejection(t *testing.T) {
	var cues tradeSounds
	src, j := sampleTrader(), testJournal(t)
	ticket := reviewTicket(t, src)
	b := app.Book{Mode: app.Placing}
	src.clockErr = status.Error(codes.InvalidArgument, "private")
	local := submit(t.Context(), src, j, "first", ticket)
	if len(src.placed) != 0 || cues.reply("first", &b, bookReply{tradeResult: local}) != sound.Blocked {
		t.Fatal("preflight failure announced as rejection")
	}
	src.clockErr, src.placeErr = nil, context.DeadlineExceeded
	lost := submit(t.Context(), src, j, "first", ticket)
	if len(src.placed) != 1 || cues.reply("first", &b, bookReply{tradeResult: lost}) != sound.Error {
		t.Fatal("lost reply announced as rejection")
	}
	src.cancelErr = status.Error(codes.FailedPrecondition, "private")
	b.Mode, b.Current = app.Cancelling, src.current
	cancel := cancelTrade(t.Context(), src, testJournal(t), "first", src.current)
	if len(src.canceled) != 1 || cues.reply("first", &b, bookReply{tradeResult: cancel}) != sound.Blocked {
		t.Fatal("cancellation refusal announced as placement rejection")
	}
}

func TestTradeSoundsListRefresh(t *testing.T) {
	var cues tradeSounds
	b := app.Book{Mode: app.OrderList, All: true}
	active := sampleState()
	historical := active
	historical.ID, historical.ClientID, historical.Status = "old", "old-client", order.Filled
	initial := []order.State{active, historical}
	if cues.reply("first", &b, bookReply{rows: initial}) != sound.Silent {
		t.Fatal("opening the list announced old orders")
	}
	b.List(initial, time.Now())
	filled := active
	filled.Status = order.Filled
	for _, rows := range [][]order.State{initial, {historical}, {filled, active}} {
		if cues.reply("first", &b, bookReply{rows: rows}) != sound.Silent {
			t.Fatal("unchanged, missing or ambiguous order triggered a fill")
		}
	}
	reply := bookReply{rows: []order.State{historical, filled}}
	if cues.reply("first", &b, reply) != sound.Filled {
		t.Fatal("missed fill after reordering")
	}
	b.Show(active)
	if cues.reply("first", &b, bookReply{tradeResult: tradeResult{state: filled}}) != sound.Silent {
		t.Fatal("replayed list event in details")
	}
}

func TestTradeSoundsListPendingAndCancel(t *testing.T) {
	var cues tradeSounds
	pending := sampleState()
	pending.ID, pending.Status = "", order.PendingNew
	cancelling := sampleState()
	cancelling.ID, cancelling.ClientID, cancelling.Status = "second", "client2", order.PendingCancel
	b := app.Book{Mode: app.OrderList, Rows: []order.State{pending, cancelling}, Updated: time.Now()}
	accepted, canceled := sampleState(), cancelling
	canceled.Status = order.Canceled
	if got := cues.reply("first", &b, bookReply{rows: []order.State{accepted, accepted, cancelling}}); got != sound.Silent {
		t.Fatal("duplicate client ID announced")
	}
	reply := bookReply{rows: []order.State{accepted, canceled}}
	if got := cues.reply("first", &b, reply); got != sound.Cancelled {
		t.Fatal("expected a single final outcome")
	}
	if got := cues.reply("first", &b, reply); got != sound.Silent {
		t.Fatal("pending or final event replayed")
	}
}

type tradeSoundSink struct{ calls int }

func (d *tradeSoundSink) Play([]int16) error {
	d.calls++
	return nil
}

func (*tradeSoundSink) Stop()  {}
func (*tradeSoundSink) Close() {}

func TestTradeSoundsPollBook(t *testing.T) {
	term := bookDevice(t, sampleTrader(), testJournal(t))
	out := &tradeSoundSink{}
	term.audio.output = out
	term.model.Sound.Settings = sound.DefaultSettings()
	term.model.Book.Mode = app.Placing
	reply := func(account string, row order.State) {
		ch := make(chan bookReply, 1)
		ch <- bookReply{tradeResult: tradeResult{state: row}}
		term.operation = bookOperation{mode: term.model.Book.Mode, account: account, reply: ch}
		term.pollBook(time.Now())
	}
	row := sampleState()
	reply("previous", row)
	if out.calls != 0 {
		t.Fatal("late reply from a different account played")
	}
	reply("first", row)
	if out.calls != 1 || term.audio.last != sound.Accepted {
		t.Fatal("missing acceptance cue")
	}
	row.Status, row.Executed, row.Remaining = order.Filled, row.Quantity, "0"
	reply("first", row)
	reply("first", row)
	if out.calls != 2 || term.audio.last != sound.Filled {
		t.Fatal("expected exactly one fill after acceptance")
	}
}
