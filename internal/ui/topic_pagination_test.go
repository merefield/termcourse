package ui

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/merefield/termcourse/internal/discourse"
)

type paginationTestClient struct {
	Client
	t     *testing.T
	calls []string
}

func paginationTestPage(first, last int, next string) discourse.JSON {
	topics := make([]any, 0, last-first+1)
	for id := first; id <= last; id++ {
		topics = append(topics, discourse.JSON{
			"id":          id,
			"title":       fmt.Sprintf("Topic %03d", id),
			"posts_count": 1,
		})
	}
	return discourse.JSON{
		"topic_list": discourse.JSON{
			"topics":          topics,
			"more_topics_url": next,
		},
	}
}

func (c *paginationTestClient) GetURL(path string) (discourse.JSON, error) {
	c.calls = append(c.calls, path)
	switch path {
	case "/latest?page=1":
		return paginationTestPage(30, 60, "/latest?page=2"), nil
	case "/latest?page=2":
		return paginationTestPage(60, 90, ""), nil
	default:
		c.t.Fatalf("unexpected pagination request: %s", path)
		return nil, nil
	}
}

func paginationTestUI(client Client, width int) *UI {
	u := New(client, Options{
		Anonymous: true,
		Theme:     testTheme(),
		Locale:    "en",
		Output:    &bytes.Buffer{},
	})
	u.tick = time.Hour
	u.mouseEnabled = true
	u.terminal.SetMouseEnabled(true)
	u.terminal.state.width.Store(int32(width))
	u.terminal.state.height.Store(24)
	return u
}

func TestRapidTopicPagination(t *testing.T) {
	tests := []struct {
		name      string
		down, up  tea.Msg
		downCount int
		upCount   int
		wantID    int
	}{
		{
			"keyboard",
			tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}),
			tea.KeyPressMsg(tea.Key{Code: tea.KeyUp}),
			65, 4, 62,
		},
		{
			"mouse-wheel",
			tea.MouseWheelMsg{Button: tea.MouseWheelDown},
			tea.MouseWheelMsg{Button: tea.MouseWheelUp},
			22, 2, 61,
		},
	}

	for _, tc := range tests {
		for _, width := range []int{88, 125, 149} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, width), func(t *testing.T) {
				client := &paginationTestClient{t: t}
				u := paginationTestUI(client, width)
				data := paginationTestPage(1, 30, "/latest?page=1")
				model := terminalModel{state: u.terminal.state}

				send := func(msg tea.Msg) {
					next, _ := model.Update(msg)
					model = next.(terminalModel)
				}

				for i := 0; i < tc.downCount; i++ {
					send(tc.down)
				}
				for i := 0; i < tc.upCount; i++ {
					send(tc.up)
				}
				send(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
				// A queued quit prevents a hang if Enter stops selecting topics.
				send(tea.KeyPressMsg(tea.Key{Code: 'q', Text: "q"}))

				result := u.topicListLoop(data, "latest", "monthly")
				if result.kind != "topic" || result.id != tc.wantID {
					t.Fatalf("selection = %#v, want topic %d", result, tc.wantID)
				}

				wantCalls := []string{"/latest?page=1", "/latest?page=2"}
				if !slices.Equal(client.calls, wantCalls) {
					t.Fatalf("pagination requests = %v, want %v", client.calls, wantCalls)
				}

				topics := topicList(data)
				if len(topics) != 90 {
					t.Fatalf("got %d topics, want 90", len(topics))
				}
				for i, topic := range topics {
					if id := discourse.Int(topic["id"]); id != i+1 {
						t.Fatalf("row %d contains topic %d", i+1, id)
					}
				}
			})
		}
	}
}

func TestTopicPaginationLoadingKeepsRowGeometry(t *testing.T) {
	for _, width := range []int{88, 125, 149} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			u := paginationTestUI(nil, width)
			topics := topicList(paginationTestPage(1, 30, "/latest?page=1"))
			nextFrame := capturePaneFrames(t, u)

			render := func(loading bool) (string, []mouseRegion) {
				u.renderTopicList(topics, 27, "latest", "monthly", loading)
				var targets []mouseRegion
				for _, region := range u.mouseRegions {
					if _, ok := parseRowKey(region.key); ok {
						targets = append(targets, region)
					}
				}
				return stripANSI(nextFrame()), targets
			}

			normalFrame, normal := render(false)
			loadingFrame, loading := render(true)
			if len(normal) == 0 {
				t.Fatal("no topic rows rendered")
			}
			if !slices.Equal(normal, loading) {
				t.Fatalf("loading changed topic row geometry:\nnormal: %v\nloading: %v", normal, loading)
			}

			normalTitles, loadingTitles := paneBoxRows(normalFrame), paneBoxRows(loadingFrame)
			if len(normalTitles) != 1 || !slices.Equal(normalTitles, loadingTitles) {
				t.Fatalf("loading moved the pane border: normal %v, loading %v", normalTitles, loadingTitles)
			}
			normalLines, loadingLines := strings.Split(normalFrame, "\n"), strings.Split(loadingFrame, "\n")
			titleRow := loadingTitles[0]
			label := u.upper(u.t("ui.status.loading_more"))
			if !strings.Contains(loadingLines[titleRow], label) || strings.Contains(normalLines[titleRow], label) {
				t.Fatalf("unexpected pane titles: normal %q, loading %q", normalLines[titleRow], loadingLines[titleRow])
			}
			loadingLines[titleRow] = normalLines[titleRow]
			if !slices.Equal(normalLines, loadingLines) {
				t.Fatalf("loading changed content outside the pane title:\nnormal:\n%s\nloading:\n%s", normalFrame, loadingFrame)
			}
		})
	}
}
