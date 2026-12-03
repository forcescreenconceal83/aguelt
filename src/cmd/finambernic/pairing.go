package main

import (
	"context"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/pairing"
	"github.com/skip2/go-qrcode"
)

type phoneSession struct {
	server *pairing.Server
	ready  <-chan struct{}
}

func (t *terminal) startPairing(now time.Time) {
	t.stopPairing()
	s, err := pairing.Start(context.Background())
	if err != nil {
		t.phoneError("Нет локального адреса. Проверьте Wi-Fi или введите ключ вручную.")
		return
	}
	t.phone = phoneSession{server: s, ready: s.Ready()}
	q, err := qrcode.New(s.URL, qrcode.Medium)
	if err != nil {
		t.phoneError("Не удалось создать QR-код. Попробуйте ещё раз.")
		return
	}
	t.model.Pair = app.Pairing{Matrix: q.Bitmap(), Fingerprint: s.Fingerprint, Seconds: secondsLeft(s.Expires, now)}
}

func secondsLeft(deadline, now time.Time) int {
	return min(300, max(0, int((deadline.Sub(now)+time.Second-1)/time.Second)))
}

func (t *terminal) stopPairing() {
	if t.phone.server != nil {
		t.phone.server.Close()
	}
	t.phone = phoneSession{}
	t.model.Pair = app.Pairing{}
}

func (t *terminal) phoneError(msg string) {
	t.stopPairing()
	t.model.Page = app.Welcome
	t.model.PhoneSelected = true
	t.model.Error = msg
	t.dirty = true
}

func (t *terminal) approvePhone() {
	if s := t.phone.server; s != nil && s.Approve() {
		t.model.Pair.Step = app.SendKey
	} else {
		t.phoneError("Время подключения истекло. Создайте новый QR-код.")
	}
}

func (t *terminal) pollPairing(now time.Time) {
	s := t.phone.server
	if s == nil {
		return
	}
	if left := secondsLeft(s.Expires, now); t.model.Pair.Seconds != left {
		t.model.Pair.Seconds = left
		t.dirty = true
	}
	select {
	case r := <-s.Result():
		if r.Err != nil || r.Secret == "" {
			t.phoneError("Подключение завершено. Откройте новый QR-код.")
			return
		}
		if t.model.Pair.Step != app.SendKey {
			t.phoneError("Подключение не подтверждено. Повторите вход.")
			return
		}
		t.model.Busy = true
		t.dirty = true
		t.begin(r.Secret)
	case <-t.phone.ready:
		t.phone.ready = nil
		t.model.Pair.Matrix = nil
		t.model.Pair.Code = s.Code
		t.model.Pair.Step = app.VerifyPhone
		t.dirty = true
	default:
	}
}
