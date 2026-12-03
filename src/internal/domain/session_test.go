// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package domain

import "testing"

func TestKeyAccessIsAccountScoped(t *testing.T) {
	for _, tt := range []struct {
		name        string
		session     Session
		id          string
		view, trade bool
	}{
		{"signed out", Session{}, "a", false, false},
		{"unknown account", Session{AccountIDs: []string{"a"}}, "b", false, false},
		{"empty ID", Session{AccountIDs: []string{""}}, "", false, false},
		{"view", Session{AccountIDs: []string{"a", "b"}, ReadOnly: true}, "b", true, false},
		{"full", Session{AccountIDs: []string{"a", "b"}}, "a", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.session.CanView(tt.id) != tt.view || tt.session.CanTrade(tt.id) != tt.trade {
				t.Fatal("unexpected permissions")
			}
		})
	}
}
