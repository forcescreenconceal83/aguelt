// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
// Finambernic displays real account data locally. It never writes a portfolio
// snapshot or an access token to disk.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/keyfile"
	"github.com/Fooxboy/Finambernic/src/internal/platform/window"
	"github.com/Fooxboy/Finambernic/src/internal/resume"
	"github.com/Fooxboy/Finambernic/src/internal/run"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const desktop = runtime.GOOS == "windows"

// Set by the release build with -ldflags "-X main.version=…".
var version = "dev"

func main() {
	path := ""
	if desktop {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			path = filepath.Join(dir, "Finambernic", "private", "finam.txt")
		}
	}
	flag.StringVar(&path, "key-file", path, "путь к локальному файлу с секретным ключом")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()
	if *showVersion {
		fmt.Println("Finambernic", version)
		return
	}
	if err := start(path); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось открыть окно Finambernic:", err)
		os.Exit(1)
	}
}

func start(path string) error {
	renderer, err := ui.New(desktop)
	if err != nil {
		return err
	}
	renderer.Version = version
	// No configuration file is needed on a handheld. Older launchers may
	// still pass the original (non-existent) key file.
	interactive := path == ""
	if !interactive {
		_, err := os.Stat(path)
		interactive = errors.Is(err, os.ErrNotExist)
	}
	t := &terminal{file: path, journal: journalFor(path), renderer: renderer, dirty: true, model: app.Model{Interactive: interactive}}
	t.initSound()
	defer t.closeSound()
	if !desktop {
		t.pad = &app.Gamepad{}
	}
	defer t.logout()
	if resume.Supported() {
		// A file-based login never saves its token. It must still be able to
		// revoke a previous handheld login when changing the device code.
		t.memory = loginMemory{load: resume.Load, forget: resume.Forget}
		if interactive {
			t.memory.save = resume.Save
			t.model.CanResume = true
		}
	}
	t.initSecurity(deviceFile("security.json"), time.Now())
	return window.Run(t.frame, func() bool {
		return t.model.Security.Screen == app.SecurityNone && t.model.Page == app.Market && t.model.Market.Searching && !t.model.Help
	}, func() bool { return t.model.Security.Entering() })
}

type connection struct {
	client       *finam.Client
	broker       trader
	session      domain.Session // Login snapshot for account ordering. Check current rights via the client.
	labels       labels
	labelsFailed bool
	remember     func() error
	err          error
}

type terminal struct {
	file        string
	renderer    *ui.Renderer
	pad         *app.Gamepad
	model       app.Model
	connect     chan connection
	cancel      context.CancelFunc
	current     connection
	feed        *run.Feed
	market      marketSession
	previews    chan preview
	stopPreview context.CancelFunc
	dirty       bool
	nextFrame   time.Time
	phone       phoneSession
	pending     orderLoad
	operation   bookOperation
	nextBook    time.Time
	audio       feedback
	tradeSounds tradeSounds
	journal     journal
	memory      loginMemory
	guard       accessLock
	auth        func(context.Context, string) connection
}

func login(ctx context.Context, file string) connection {
	secret, err := keyfile.Read(file)
	if err != nil {
		return connection{err: errKeyFile}
	}
	return authenticate(ctx, secret).withLabels(file)
}

func (r connection) withLabels(file string) connection {
	if r.err == nil {
		names, err := readLabels(file)
		r.labels, r.labelsFailed = names, err != nil
	}
	return r
}

func authenticate(ctx context.Context, secret string) connection {
	c, err := finam.Open(ctx, secret)
	if err != nil {
		return connection{err: err}
	}
	session, err := c.Session(ctx)
	if err == nil && len(session.AccountIDs) == 0 {
		err = finam.ErrAccountDenied
	}
	if err != nil {
		c.Close()
		return connection{err: err}
	}
	return connection{client: c, broker: c, session: session}
}

var errKeyFile = errors.New("key file not readable")

func (t *terminal) begin(secret string) {
	t.closeSession()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan connection)
	t.cancel, t.connect = cancel, ch
	file, interactive, auth := t.file, t.model.Interactive, t.auth
	save := t.memory.save
	go func() {
		var result connection
		switch {
		case !interactive:
			result = login(ctx, file)
		case auth != nil:
			result = auth(ctx, secret)
		default:
			result = authenticate(ctx, secret)
		}
		if interactive {
			result = result.withLabels(file)
		}
		if interactive && result.err == nil && save != nil {
			// Retain the same string as the client, never a copy in the UI.
			// Only the explicit "close and remember" action writes the key.
			result.remember = func() error { return t.rememberLogin(secret, save) }
		}
		select {
		case ch <- result:
		case <-ctx.Done():
			if result.client != nil {
				result.client.Close()
			}
		}
	}()
}

func (t *terminal) logout() {
	t.guard.clear()
	t.model.Keyboard.Clear()
	t.closeSession()
}

func (t *terminal) closeSession() {
	t.tradeSounds = tradeSounds{}
	t.audio.link = connectionSounds{}
	t.market.close()
	t.stopBook()
	t.stopOrder()
	t.stopPairing()
	t.stopPreviews()
	if t.feed != nil {
		t.feed.Close()
		t.feed = nil
	}
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.connect = nil
	if t.current.client != nil {
		t.current.client.Close()
	}
	t.current = connection{}
}

func (t *terminal) connected(r connection) {
	t.connect = nil
	m := &t.model
	m.Busy = false
	if r.err != nil {
		t.play(sound.Error)
		if m.Page == app.PairPhone {
			m.Page = app.Welcome
		}
		switch {
		case errors.Is(r.err, finam.ErrAccountDenied):
			m.Error = "Для этого ключа нет доступных счетов."
		case errors.Is(r.err, errKeyFile):
			m.Error = "Не удалось прочитать файл ключа. Откройте помощь."
		case status.Code(r.err) == codes.Unauthenticated:
			m.Error = "Финам отклонил ключ. Проверьте срок действия."
		case status.Code(r.err) == codes.ResourceExhausted:
			m.Error = "Достигнут лимит запросов. Повторите позже."
		default:
			m.Error = "Финам не ответил. Проверьте время и повторите вход."
		}
		return
	}
	m.Keyboard.Clear()
	m.Restoring = false
	t.play(sound.Login)
	m.Error = ""
	t.current = r
	m.ViewOnly = r.session.ReadOnly
	m.LabelsFailed = r.labelsFailed
	m.Accounts = r.labels.cards(r.session.AccountIDs)
	// Only a key loaded from a file uses the separate confirmation screen.
	// Manual entry and phone pairing already require explicit submission.
	if !m.Interactive && !r.session.ReadOnly {
		m.ConfirmFull = true
		return
	}
	t.afterLogin()
}

func (t *terminal) frame(keys []window.Key) (*image.RGBA, bool) {
	if t.audio.start {
		t.startSound()
	}
	now := time.Now()
	if handled, quit := t.securityFrame(keys, now); handled {
		if quit {
			return nil, true
		}
		return t.drawFrame(now, len(keys) != 0)
	}
	for _, key := range keys {
		if t.pad != nil {
			key = t.pad.Key(&t.model, key, now)
			if key == 0 {
				continue
			}
		}
		t.dirty = true
		if key == app.CancelHold && t.model.Book.Writing() && t.operation.cancel != nil {
			t.operation.cancel()
		}
		effect, cue := t.model.HandleInput(key, now)
		if key == app.CancelHold || !t.model.Sound.Settings.Enabled(t.audio.last) || effect == app.PreviewSound {
			t.stopSound()
		}
		t.play(cue)
		switch effect {
		case app.SaveSecurity:
			t.saveSecuritySettings()
		case app.SaveSound:
			t.saveSound()
		case app.Quit:
			return nil, true
		case app.SaveAndQuit:
			if t.current.remember != nil && t.current.remember() == nil {
				return nil, true
			}
			t.model.ExitError = "Не удалось сохранить вход. Приложение остаётся открытым."
		case app.RestoreLogin:
			t.restore()
		case app.ForgetLogin:
			if t.memory.forget == nil || t.memory.forget() != nil {
				t.model.ExitError = "Ключ не удалён. Перезагрузите консоль."
				break
			}
			t.closeSession()
			t.model.ResetLogin()
		case app.Login:
			t.begin(t.model.Keyboard.Secret())
		case app.StartPairing:
			t.startPairing(now)
		case app.ApprovePairing:
			t.approvePhone()
		case app.FetchOrder:
			t.loadOrder()
		case app.FetchBook:
			t.fetchBook()
		case app.FetchAnalysis:
			t.feed.Analyze(&t.model)
		case app.FetchOperations:
			t.feed.LoadOperations(&t.model)
		case app.FetchMarket:
			t.fetchMarket()
		case app.SaveMarket:
			t.saveMarket()
		case app.Logout:
			t.closeSession()
		case app.ConfirmSession:
			t.afterLogin()
		case app.UpdateAccounts:
			t.showAccounts()
		case app.OpenAccount:
			t.tradeSounds = tradeSounds{}
			t.audio.link = connectionSounds{}
			t.stopPreviews()
			if t.feed != nil {
				t.feed.Close()
			}
			id := t.current.session.AccountIDs[t.model.Account]
			t.openMarketAccount(id)
			t.feed = run.Start(context.Background(), t.current.client, id, finam.Watch)
		case app.LeaveAccount:
			t.tradeSounds = tradeSounds{}
			t.audio.link = connectionSounds{}
			if t.feed != nil {
				t.feed.Close()
				t.feed = nil
			}
			t.showAccounts()
		}
		if t.model.Security.Modal() {
			// A button that opens the editor cannot also enter a code.
			return t.drawFrame(now, true)
		}
	}
	beforeError := t.model.Error
	t.pollPairing(now)
	select {
	case result := <-t.connect:
		t.connected(result)
		beforeError = t.model.Error // Login handles its own result.
		t.dirty = true
	default:
	}
	t.updatePreviews()
	t.pollMarket()
	if t.feed != nil && t.feed.Poll(&t.model, now) {
		t.dirty = true
	}
	if t.model.Error != "" && t.model.Error != beforeError {
		t.play(sound.Error)
	}
	t.play(t.audio.link.observe(&t.model, now))
	stage := t.model.Ticket.Stage
	t.pollOrder(now)
	if stage != t.model.Ticket.Stage {
		switch {
		case t.model.Ticket.Stage == app.ReviewOrder:
			t.play(sound.Review)
		case t.model.Ticket.Message != "":
			t.play(sound.Blocked)
		}
	}
	t.pollBook(now)
	t.holdSound()
	return t.drawFrame(now, len(keys) != 0)
}

func (t *terminal) drawFrame(now time.Time, input bool) (*image.RGBA, bool) {
	if !now.Before(t.nextFrame) && ui.Animating(&t.model) {
		t.model.Spinner = (t.model.Spinner + 1) % 16
		t.dirty = true
	}
	if !t.dirty || !input && now.Before(t.nextFrame) {
		return nil, false
	}
	t.dirty = false
	t.nextFrame = now.Add(125 * time.Millisecond)
	return t.renderer.Draw(&t.model), false
}
