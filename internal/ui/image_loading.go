package ui

import (
	"image"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

type imageLoadingMsg struct {
	frames []string
	box    image.Rectangle
}

type imageLoadingDoneMsg struct{}

type imageLoadingTick struct {
	loading *imageLoadingMsg
	frame   int
}

func (m *imageLoadingMsg) tick(frame int) tea.Cmd {
	return tea.Tick(spinner.Line.FPS, func(time.Time) tea.Msg {
		return imageLoadingTick{loading: m, frame: frame % len(m.frames)}
	})
}

func (u *UI) renderImageLoading() {
	if u.terminal.program == nil {
		return
	}
	width, height := u.terminal.Size()
	header := u.imageScreenHeader(width, height)
	screen, pane := u.mainPane(header, width, height, 1)
	if pane.width <= 0 || pane.height <= 0 {
		return
	}
	label := u.t("ui.status.loading")
	row := pane.height / 2
	lines := make([]string, row+1)
	loading := &imageLoadingMsg{
		frames: make([]string, len(spinner.Line.Frames)),
		box:    image.Rect(0, pane.outerY, pane.outerWidth, pane.outerY+pane.outerHeight),
	}
	for i, glyph := range spinner.Line.Frames {
		text := truncateVisible(glyph+" "+label, pane.width)
		padding := (pane.width - visibleWidth(text)) / 2
		lines[row] = strings.Repeat(" ", padding) + u.style.Text(text, roleListMeta)
		u.drawMainPane(screen, pane, lines)
		loading.frames[i] = u.renderer.frame(screen, width, height)
	}
	// Bubble Tea advances these frames while the UI loads the image.
	u.terminal.program.Send(loading)
}

func (t *Terminal) finishImageLoading() {
	if t.program != nil {
		t.program.Send(imageLoadingDoneMsg{})
	}
}
