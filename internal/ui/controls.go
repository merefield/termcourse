package ui

import "strings"

type laidOutControl struct {
	key   string
	label string
	x     int
	width int
}

func controlKey(segment string) string {
	prefix, _, _ := strings.Cut(strings.TrimSpace(segment), ":")
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	prefix, _, _ = strings.Cut(prefix, ",")
	prefix, _, _ = strings.Cut(prefix, "/")
	prefix = strings.TrimSpace(prefix)
	switch prefix {
	case "↵", "enter", "entrée":
		return "enter"
	case "esc", "escape":
		return "esc"
	case "ctrl+d":
		return "ctrl+d"
	}
	if len([]rune(prefix)) == 1 {
		return prefix
	}
	return ""
}

func controlCompactLabel(segment string) string {
	prefix, _, found := strings.Cut(strings.TrimSpace(segment), ":")
	if !found {
		return strings.ToUpper(strings.TrimSpace(segment))
	}
	return strings.ToUpper(strings.TrimSpace(prefix))
}

func layoutControls(value string, width int) []laidOutControl {
	if width <= 0 || strings.TrimSpace(value) == "" {
		return nil
	}
	segments := strings.Split(value, " | ")
	build := func(compact bool, framed bool, separator string) labelTier {
		labels := make([]string, len(segments))
		for index, segment := range segments {
			label := strings.ToUpper(strings.TrimSpace(segment))
			if compact {
				label = controlCompactLabel(segment)
			} else if prefix, action, found := strings.Cut(strings.TrimSpace(segment), ":"); found && controlKey(segment) != "" {
				label = "(" + strings.ToUpper(strings.TrimSpace(prefix)) + ") " + strings.ToUpper(strings.TrimSpace(action))
			}
			if framed {
				label = "[ " + label + " ]"
			}
			labels[index] = label
		}
		return labelTier{labels: labels, separator: separator}
	}
	tiers := []labelTier{
		build(false, true, "  "),
		build(true, true, " "),
		build(true, false, " "),
		build(true, false, ""),
	}
	chosen := chooseLabelTier(tiers, width)

	x := 0
	controls := make([]laidOutControl, 0, len(segments))
	for index, label := range chosen.labels {
		labelWidth := displayWidth(label)
		if x+labelWidth > width {
			break
		}
		controls = append(controls, laidOutControl{
			key: controlKey(segments[index]), label: label, x: x, width: labelWidth,
		})
		x += labelWidth
		if index != len(chosen.labels)-1 {
			x += displayWidth(chosen.separator)
		}
	}
	return controls
}

func (s *Style) renderControls(controls []laidOutControl, hovered string) string {
	parts := make([]string, 0, len(controls)*2)
	previousEnd := 0
	for _, control := range controls {
		if gap := control.x - previousEnd; gap > 0 {
			parts = append(parts, strings.Repeat(" ", gap))
		}
		controlStyle := s.control
		if control.key != "" && control.key == hovered {
			controlStyle = s.controlHot
		}
		parts = append(parts, controlStyle.Render(control.label))
		previousEnd = control.x + control.width
	}
	return strings.Join(parts, "")
}

func minimumControlsWidth(value string) int {
	width := 0
	for _, segment := range strings.Split(value, " | ") {
		width += displayWidth(controlCompactLabel(segment))
	}
	return width
}

func fitFooterGuidance(value string, width int) string {
	if width <= 0 || strings.TrimSpace(value) == "" {
		return ""
	}
	for _, candidate := range []string{strings.ToUpper(strings.TrimSpace(value)), "↑↓ · ↵/1–9/0"} {
		if displayWidth(candidate) <= width {
			return candidate
		}
	}
	return ""
}

func (u *UI) availableControls(value string) string {
	if !u.options.Anonymous {
		return value
	}
	var available []string
	for _, segment := range strings.Split(value, " | ") {
		switch controlKey(segment) {
		case "l", "r", "p", "c", "n":
			continue
		}
		available = append(available, segment)
	}
	return strings.Join(available, " | ")
}

func (u *UI) controlsFooter(value string, width, y int, guidance ...string) string {
	value = u.availableControls(value)
	themeControl := u.t("ui.controls.theme")
	if strings.TrimSpace(value) == "" {
		value = themeControl
	} else {
		value = themeControl + " | " + value
	}
	value = u.upper(value)
	themeStatus := u.upper(u.t("ui.status.theme", "name", strings.ToUpper(u.style.Theme.Name)))
	themeStatus = truncateVisible(themeStatus, max(width, 0))
	renderedStatus := u.style.Text(themeStatus, roleListMeta)
	controlsWidth := max(width-visibleWidth(themeStatus)-1, 0)
	guidanceText := ""
	if len(guidance) > 0 {
		guidanceText = fitFooterGuidance(u.upper(guidance[0]), max(controlsWidth-minimumControlsWidth(value)-1, 0))
	}
	guidanceWidth := visibleWidth(guidanceText)
	gap := 0
	if guidanceWidth > 0 {
		gap = 2
	}
	controlOffset := guidanceWidth + gap
	controls := layoutControls(value, max(controlsWidth-controlOffset, 0))
	for _, control := range controls {
		if control.key != "" {
			u.addMouseRegion(controlOffset+control.x, y, control.width, 1, control.key)
		}
	}
	left := ""
	if guidanceText != "" {
		left = u.style.Text(guidanceText, roleListMeta) + strings.Repeat(" ", gap)
	}
	left += u.style.renderControls(controls, u.hoveredControl)
	return headerLine(left, renderedStatus, width)
}

func (u *UI) placeControlsFooter(screen []string, value string, width int, guidance ...string) {
	if len(screen) == 0 {
		return
	}
	y := len(screen) - 1
	screen[y] = u.controlsFooter(value, width, y, guidance...)
}
