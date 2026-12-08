package ui

import (
	"strings"
	"testing"

	"github.com/merefield/termcourse/internal/discourse"
)

func TestSmallActionsRenderCompactHeaders(t *testing.T) {
	u := newLogoTestUI()
	u.emojiEnabled = true
	for _, test := range []struct {
		code string
		want string
	}{
		{"closed.enabled", "🔒 Topic closed"},
		{"autoclosed.enabled", "🔒 Topic automatically closed"},
		{"closed.disabled", "🔓 Topic reopened"},
		{"autoclosed.disabled", "🔓 Topic reopened"},
		{"pinned.enabled", "📌 Topic pinned"},
		{"pinned.disabled", "📌− Topic unpinned"},
		{"pinned_globally.disabled", "📌− Topic unpinned globally"},
		{"banner.disabled", "📌− Topic banner removed"},
		{"visible.enabled", "👁 Topic listed"},
		{"visible.disabled", "⊘ Topic unlisted"},
		{"invited_group", "⊕ Invited @staff"},
		{"removed_group", "⊖ Removed @staff"},
		{"autobumped", "👉 Topic automatically bumped"},
		{"assigned", "👤+ Assigned @staff"},
		{"assigned_group_to_post", "👥+ Post assigned to @staff"},
		{"unassigned_group", "👥× Unassigned @staff"},
		{"unassigned_from_post", "👤× Post unassigned from @staff"},
		{"reassigned", "👤+ Reassigned @staff"},
		{"note_change", "✎ Assignment updated for @staff"},
		{"plugin_action", "! Topic action"},
		{"", "! Topic action"},
	} {
		t.Run(test.code, func(t *testing.T) {
			post := discourse.JSON{"post_type": 3, "username": "moderator", "action_code": test.code, "action_code_who": "staff"}
			for _, expanded := range []bool{false, true} {
				got := u.postBlock(post, expanded, 64)
				if len(got) != 1 || strings.TrimSpace(stripANSI(got[0])) != test.want+" · @moderator" {
					t.Errorf("expanded=%t, rendered %q, want one row with %q and the actor", expanded, got, test.want)
				}
			}
		})
	}
}

func TestSmallActionNarrowHeaderKeepsLabelVisible(t *testing.T) {
	u := newLogoTestUI()
	u.emojiEnabled = true
	post := discourse.JSON{"post_type": 3, "action_code": "closed.enabled"}
	if got := stripANSI(u.smallActionHeader(post, 3)); got != "Top" {
		t.Errorf("narrow closure header = %q, want %q", got, "Top")
	}
}

func TestSmallActionKeepsNoteAndPostSelection(t *testing.T) {
	u := newLogoTestUI()
	u.emojiEnabled = false
	post := discourse.JSON{
		"id": 2, "username": "moderator", "post_type": 3, "action_code": "closed.enabled",
		"cooked": "<p>Discussion continues in the new topic.</p>",
	}
	all := []discourse.JSON{{"id": 1, "username": "reader", "raw": "Original post"}, post}
	// A one-row neighbouring preview still shows the action.
	lines, rows, _ := u.postListLines(all, 0, 0, 4, 64)
	if len(lines) != 4 || !strings.HasPrefix(stripANSI(lines[3]), "Topic closed") || rows[3].postIndex != 1 {
		t.Fatalf("expected a compact closure entry alongside the original post, got %q, %+v", lines, rows)
	}
	expanded := strings.Join(u.postBlock(post, true, 64), "\n")
	if !strings.Contains(stripANSI(expanded), "Discussion continues in the new topic.") {
		t.Fatalf("closure note missing from expanded action: %q", expanded)
	}

	u.renderTopic(discourse.JSON{"id": 1, "title": "Topic"}, all, 1, 0, false, primaryTopics)
	found := false
	for _, region := range u.mouseRegions {
		if region.key == postLikeKeyPrefix+"1" {
			t.Fatal("small action exposed a like target")
		}
		found = found || region.key == rowKey(1)
	}
	if !found {
		t.Fatal("small action row could not be selected")
	}
}
