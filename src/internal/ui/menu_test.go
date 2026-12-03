// free signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func TestNavigationScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		p.Version = "dev"
		m := marketFixture()
		m.Sound.Settings = sound.DefaultSettings()
		m.Accounts = []app.AccountCard{{Alias: "Основной"}}
		m.Portfolio.Rows = append(m.Portfolio.Rows, m.Market.Rows["SBER@MISX"])
		m.Page = app.Holdings
		tradeFrame(t, p, &m, "nav-portfolio")
		m.Handle(app.Help)
		m.Handle(app.Down)
		m.Handle(app.Right)
		if m.Menu.Item != app.NavDepth || !m.Menu.Open || Animating(&m) {
			t.Fatal("menu not focused on depth")
		}
		tradeFrame(t, p, &m, "nav-menu")
		m.Handle(app.Accept)
		if !m.Depth.Active || !Animating(&m) {
			t.Fatal("missing initial loading indicator")
		}
		m.Handle(app.Back)
		tradeFrame(t, p, &m, "nav-chart")
		m.Handle(app.Back)
		m.Handle(app.Help)
		m.Handle(app.Up)
		m.Handle(app.Right)
		if !m.Menu.Open || m.Menu.Item != app.NavOperations {
			t.Fatal("menu not focused on history")
		}
		tradeFrame(t, p, &m, "nav-history")
		if m.Handle(app.Accept) != app.FetchOperations || !Animating(&m) {
			t.Fatal("expected loading state on opening history")
		}
		m.Handle(app.Help)
		m.Handle(app.Toggle)
		if !m.Help || Animating(&m) {
			t.Fatal("history help should cover the loading indicator")
		}
		tradeFrame(t, p, &m, "operations-help")
	}
}
