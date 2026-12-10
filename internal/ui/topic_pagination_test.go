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
	t.Setenv("TERMCOURSE_COLOR_MODE", "16")
	for _, size := range []struct {
		width, height int
		footer        bool
	}{{88, 24, false}, {125, 24, false}, {149, 24, false}, {88, 10, true}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			u := paginationTestUI(nil, size.width)
			u.terminal.state.height.Store(int32(size.height))
			topics := topicList(paginationTestPage(1, 30, "/latest?page=1"))
			nextFrame := capturePaneFrames(t, u)

			render := func(topics []discourse.JSON, loading bool) ([]string, []mouseRegion) {
				u.renderTopicList(topics, 27, "latest", "monthly", loading)
				var targets []mouseRegion
				for _, region := range u.mouseRegions {
					if _, ok := parseRowKey(region.key); ok {
						targets = append(targets, region)
					}
				}
				return strings.Split(nextFrame(), "\n"), targets
			}

			normalFrame, normal := render(topics, false)
			loadingFrame, loading := render(topics, true)
			if len(normal) == 0 {
				t.Fatal("no topic rows rendered")
			}
			if !slices.Equal(normal, loading) {
				t.Fatalf("loading changed topic row geometry:\nnormal: %v\nloading: %v", normal, loading)
			}

			statusRow := normal[len(normal)-1].y1
			if size.footer {
				statusRow = size.height - 1
			}
			label := u.t("ui.status.loading_more")
			badge := u.style.tabActive.Render(" " + label + " ")
			if !strings.Contains(loadingFrame[statusRow], badge) || strings.Contains(normalFrame[statusRow], label) {
				t.Fatalf("expected status styled as the active tab at row %d: normal %q, loading %q", statusRow, normalFrame[statusRow], loadingFrame[statusRow])
			}
			loadingFrame[statusRow] = normalFrame[statusRow]
			if !slices.Equal(normalFrame, loadingFrame) {
				t.Fatal("loading changed the frame outside the status row")
			}

			loadedFrame, _ := render(topicList(paginationTestPage(1, 60, "")), false)
			if size.footer {
				if loadedFrame[statusRow] != normalFrame[statusRow] {
					t.Fatal("the controls did not return after loading")
				}
			} else if !strings.Contains(stripANSI(loadedFrame[statusRow]), "Topic 031") {
				t.Fatalf("the next topic did not replace the status: %q", loadedFrame[statusRow])
			}
		})
	}
}
