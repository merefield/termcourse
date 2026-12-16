package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/merefield/termcourse/internal/discourse"
)

func TestNotificationsFollowServerPagination(t *testing.T) {
	for _, tc := range []struct{ name, next string }{
		{"cursor", "/notifications?before_created_at=2026-12-01T12%3A34%3A56.123456Z&before_id=42&limit=60&username=reader"},
		{"legacy offset", "/notifications?limit=60&offset=60&username=reader"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.RequestURI() {
				case "/notifications.json?limit=60":
					fmt.Fprintf(w, `{"notifications":[{"id":42,"fancy_title":"First page"}],"load_more_notifications":%q}`, tc.next)
				case tc.next:
					io.WriteString(w, `{"notifications":[{"id":41,"fancy_title":"Second page"}]}`)
				default:
					t.Errorf("unexpected notification request %s", r.URL.RequestURI())
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			client, err := discourse.NewClient(server.URL, "key", "reader")
			if err != nil {
				t.Fatal(err)
			}
			u := New(client, Options{Theme: testTheme(), Locale: "en", Output: io.Discard})
			u.siteCache = discourse.JSON{}
			u.terminal.state.width.Store(100)
			u.terminal.state.height.Store(24)
			nextFrame := capturePaneFrames(t, u)
			u.terminal.state.inputs <- terminalInput{msg: tea.KeyPressMsg{Code: tea.KeyDown}}
			u.terminal.state.inputs <- terminalInput{msg: tea.KeyPressMsg{Code: 'q', Text: "q"}}

			if !u.notificationsLoop() {
				t.Fatal("left Notifications before the queued quit")
			}
			if first := stripANSI(nextFrame()); !strings.Contains(first, "First page") {
				t.Fatalf("missing first notification: %s", first)
			}
			nextFrame() // Loading more
			if loaded := stripANSI(nextFrame()); !strings.Contains(loaded, "First page") || !strings.Contains(loaded, "Second page") {
				t.Fatalf("expected both pages of notifications: %s", loaded)
			}
		})
	}
}
