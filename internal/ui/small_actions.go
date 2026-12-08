package ui

import "github.com/merefield/termcourse/internal/discourse"

// Discourse uses post type 3 for small action posts in the topic stream.
func isSmallAction(post discourse.JSON) bool {
	return discourse.Int(post["post_type"]) == 3
}

type smallAction struct {
	label string
	icon  string
}

var smallActions = map[string]smallAction{
	"closed.enabled":           {"closed", "🔒"},
	"closed.disabled":          {"reopened", "🔓"},
	"autoclosed.enabled":       {"auto_closed", "🔒"},
	"autoclosed.disabled":      {"reopened", "🔓"},
	"archived.enabled":         {"archived", "📁"},
	"archived.disabled":        {"unarchived", "📂"},
	"pinned.enabled":           {"pinned", "📌"},
	"pinned.disabled":          {"unpinned", "📌−"},
	"pinned_globally.enabled":  {"pinned_globally", "📌"},
	"pinned_globally.disabled": {"unpinned_globally", "📌−"},
	"banner.enabled":           {"banner_added", "📌"},
	"banner.disabled":          {"banner_removed", "📌−"},
	"visible.enabled":          {"listed", "👁"},
	"visible.disabled":         {"unlisted", "⊘"},
	"category_changed":         {"category_changed", "📁"},
	"tags_changed":             {"tags_changed", "🏷"},
	"split_topic":              {"split", "↪"},
	"autobumped":               {"bumped", "👉"},
	"topic_created":            {"created", "✦"},
	"invited_user":             {"invited", "⊕"},
	"invited_group":            {"invited", "⊕"},
	"removed_user":             {"removed", "⊖"},
	"removed_group":            {"removed", "⊖"},
	"user_left":                {"left", "⊖"},
	"public_topic":             {"made_public", "💬"},
	"open_topic":               {"converted_to_topic", "💬"},
	"private_topic":            {"made_private", "✉"},
	"forwarded":                {"forwarded", "✉"},

	// Discourse Assign uses separate codes for users, groups, and post assignments.
	"assigned":                   {"assigned", "👤+"},
	"assigned_group":             {"assigned", "👥+"},
	"assigned_to_post":           {"assigned_post", "👤+"},
	"assigned_group_to_post":     {"assigned_post", "👥+"},
	"unassigned":                 {"unassigned", "👤×"},
	"unassigned_group":           {"unassigned", "👥×"},
	"unassigned_from_post":       {"unassigned_post", "👤×"},
	"unassigned_group_from_post": {"unassigned_post", "👥×"},
	"reassigned":                 {"reassigned", "👤+"},
	"reassigned_group":           {"reassigned", "👥+"},
	"details_change":             {"assignment_updated", "✎"},
	"note_change":                {"assignment_updated", "✎"},
	"status_change":              {"assignment_updated", "✎"},
}

func (u *UI) smallActionHeader(post discourse.JSON, width int) string {
	action, ok := smallActions[discourse.String(post["action_code"])]
	if !ok {
		action = smallAction{"unknown", "!"}
	}
	who := discourse.String(post["action_code_who"])
	if who != "" {
		who = " @" + who
	}
	label := u.t("ui.small_actions."+action.label, "who", who)
	if u.emojiEnabled && width > displayWidth(action.icon)+1 {
		label = action.icon + " " + label
	}
	if actor := discourse.String(post["username"]); actor != "" {
		label += " · @" + actor
	}
	return u.style.Text(padLine(stripANSI(label), width), roleListMeta)
}
