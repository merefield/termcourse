package ui

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/i18n"
)

func TestAnonymousPublicRequestsOnly(t *testing.T) {
	requests := make(chan string, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Path
		if r.Method != http.MethodGet || r.Header.Get("Api-Key") != "" || r.Header.Get("Api-Username") != "" {
			t.Errorf("authenticated request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/latest.json", "/hot.json", "/top.json":
			fmt.Fprint(w, `{"topic_list":{"topics":[{"id":42}]}}`)
		case "/site.json":
			fmt.Fprint(w, `{"categories":[]}`)
		case "/t/42.json":
			fmt.Fprint(w, `{"id":42,"post_stream":{"posts":[{"id":1,"post_number":1,"cooked":"<p>Public text</p>"}]}}`)
		case "/search.json":
			if r.URL.Query().Get("q") != "public" {
				t.Error("search query missing")
			}
			fmt.Fprint(w, `{"topics":[{"id":42}],"posts":[{"id":1}]}`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			http.Error(w, "not allowed", http.StatusForbidden)
		}
	}))
	defer server.Close()
	client, err := discourse.NewClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	u := New(client, Options{BaseURL: server.URL, Anonymous: true, EnableLiveUpdates: true, Theme: testTheme(), Output: &bytes.Buffer{}})
	if u.live != nil {
		t.Fatal("anonymous mode started live updates")
	}
	initial, err := u.loadInitialData()
	if err != nil || initial.topicsErr != nil || len(topicList(initial.topics)) != 1 {
		t.Fatalf("anonymous startup: %#v, %v", initial, err)
	}
	u.refreshStatusCounts(true)
	for _, filter := range []string{"hot", "top"} {
		if _, err := u.loadList(filter, "monthly", true); err != nil {
			t.Fatal(err)
		}
	}
	topic, err := u.loadTopic(42, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if all := posts(topic); len(all) != 1 || !strings.Contains(stripANSI(strings.Join(u.postBlock(all[0], false, 80), "\n")), "Public text") {
		t.Fatal("public cooked post was not readable")
	}
	if data, err := u.client.Search("public"); err != nil || len(discourse.Slice(data["posts"])) != 1 {
		t.Fatalf("anonymous search: %#v, %v", data, err)
	}
	u.createNewTopic(discourse.JSON{"title": "blocked", "raw": "blocked"})
	u.toggleLike(discourse.JSON{"id": 1})
	if u.notificationsLoop() {
		t.Fatal("anonymous notification navigation should not quit")
	}
	var got []string
	for len(requests) > 0 {
		got = append(got, <-requests)
	}
	want := []string{"/latest.json", "/site.json", "/hot.json", "/top.json", "/t/42.json", "/search.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func TestAnonymousNavigationAndControls(t *testing.T) {
	u := &UI{style: NewStyle(testTheme(), &bytes.Buffer{}), locale: "en", options: Options{Anonymous: true}, mouseEnabled: true}
	if got := u.topicFilters(); !reflect.DeepEqual(got, []string{"latest", "hot", "top"}) {
		t.Fatalf("anonymous filters = %v", got)
	}
	for _, reverse := range []bool{false, true} {
		u.activePrimary = primaryTopics
		if got := u.nextEnabledPrimary(reverse); got != primarySearch {
			t.Fatalf("next anonymous tab = %v", got)
		}
		u.activePrimary = primarySearch
		if got := u.nextEnabledPrimary(reverse); got != primaryTopics {
			t.Fatalf("next anonymous tab = %v", got)
		}
	}
	for _, tab := range []primaryTabID{primaryNotifications, primaryCompose} {
		u.requestPrimary(tab)
		if u.requestedPrimary != nil {
			t.Fatalf("anonymous tab %v was requested", tab)
		}
	}
	u.navigationHeader("", primaryTopics, "topics", "latest", "monthly", nil, 180, 30)
	for _, region := range u.mouseRegions {
		switch region.key {
		case primaryTabKey(primaryNotifications), primaryTabKey(primaryCompose), contextTabKey("private"), contextTabKey("new"), contextTabKey("unread"):
			t.Fatalf("authenticated mouse target: %q", region.key)
		}
	}
	for _, locale := range i18n.AvailableLocales {
		u.locale = locale
		controls := u.availableControls(u.t("ui.controls.topic_with_image"))
		for _, segment := range strings.Split(controls, " | ") {
			switch controlKey(segment) {
			case "l", "r", "p":
				t.Fatalf("%s: authenticated control %q", locale, segment)
			}
		}
	}
	u.options.Anonymous = false
	if got := u.topicFilters(); !reflect.DeepEqual(got, []string{"latest", "unread", "private", "hot", "new", "top"}) {
		t.Fatalf("authenticated filters changed: %v", got)
	}
	for _, spec := range u.primarySpecs(primaryTopics) {
		if !spec.enabled {
			t.Fatalf("authenticated tab disabled: %q", spec.id)
		}
	}
	if got := u.availableControls("l: like | r: reply | p: reply post"); got != "l: like | r: reply | p: reply post" {
		t.Fatalf("authenticated controls changed: %q", got)
	}
}
