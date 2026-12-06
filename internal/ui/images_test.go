package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/merefield/termcourse/internal/discourse"
)

type terminalWrites chan string

func (w terminalWrites) Write(p []byte) (int, error) {
	w <- string(p)
	return len(p), nil
}

func TestFullscreenImageLoadingStopsWhenImageIsDrawn(t *testing.T) {
	loading := &imageLoadingMsg{frames: []string{"| Loading...", "/ Loading..."}}
	model, cmd := (terminalModel{state: &terminalState{}}).Update(loading)
	if got := model.View().Content; got != loading.frames[0] || cmd == nil {
		t.Fatalf("initial loading view = %q, want %q and a tick", got, loading.frames[0])
	}
	tick := imageLoadingTick{loading: loading, frame: 1}
	model, cmd = model.Update(tick)
	if got := model.View().Content; got != loading.frames[1] || cmd == nil {
		t.Fatalf("animated loading view = %q, want %q and another tick", got, loading.frames[1])
	}
	model, _ = model.Update(terminalRenderMsg{content: "fullscreen image"})
	model, cmd = model.Update(tick)
	if got := model.View().Content; got != "fullscreen image" || cmd != nil {
		t.Fatalf("view after a stale loading tick = %q, want the image and no tick", got)
	}
}

func TestFullscreenImageIgnoresBoxClicksUntilReady(t *testing.T) {
	state := &terminalState{inputs: make(chan terminalInput, 4)}
	model, _ := (terminalModel{state: state}).Update(&imageLoadingMsg{
		frames: []string{"Loading..."},
		box:    image.Rect(0, 3, 80, 27),
	})
	boxClick := tea.MouseClickMsg{X: 0, Y: 3, Button: tea.MouseLeft}
	tabClick := tea.MouseClickMsg{X: 2, Y: 2, Button: tea.MouseLeft}
	model, _ = model.Update(boxClick)
	model, _ = model.Update(tabClick)
	// Sixel draws the empty managed frame before sending the image overlay.
	model, _ = model.Update(terminalRenderMsg{content: "image frame"})
	model, _ = model.Update(boxClick)
	model, _ = model.Update(imageLoadingDoneMsg{})
	model, _ = model.Update(boxClick)
	if got := len(state.inputs); got != 2 {
		t.Fatalf("queued %d clicks, want the tab click and the ready image box click", got)
	}
	if got := (<-state.inputs).msg; got != tabClick {
		t.Fatalf("first queued click = %v, want %v", got, tabClick)
	}
	if got := (<-state.inputs).msg; got != boxClick {
		t.Fatalf("second queued click = %v, want %v", got, boxClick)
	}
}

func TestSixelOverlayFollowsManagedFrame(t *testing.T) {
	output := make(terminalWrites, 16)
	terminal := NewTerminal(nil, output)
	program := tea.NewProgram(terminalModel{state: terminal.state},
		tea.WithInput(nil), tea.WithOutput(output), tea.WithWindowSize(40, 10), tea.WithContext(t.Context()))
	terminal.program = program
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = program.Run()
	}()
	t.Cleanup(func() {
		program.Quit()
		<-done
	})

	const header = "IMAGE FRAME"
	const sixel = "\x1bPq#0;2;100;0;0#0~\x1b\\"
	terminal.render(header, -1, -1, nil, true)
	result := make(chan error, 1)
	go func() { result <- terminal.rawAfterFrame(sixel) }()

	var stream strings.Builder
	timeout := time.NewTimer(3 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case write := <-output:
			stream.WriteString(write)
			if strings.Contains(write, ansi.RequestPrimaryDeviceAttributes) {
				program.Send(uv.PrimaryDeviceAttributesEvent{4})
			}
			if strings.Contains(write, sixel) {
				if frame := strings.Index(stream.String(), header); frame < 0 || frame > strings.Index(stream.String(), sixel) {
					t.Fatalf("Sixel sent before its managed frame: %q", stream.String())
				}
				return
			}
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-timeout.C:
			t.Fatalf("Sixel output never arrived: %q", stream.String())
		}
	}
}

func TestSixelPlacementStaysInsidePane(t *testing.T) {
	pane := paneLayout{x: 2, y: 7, width: 76, height: 19}
	cellSize := image.Pt(10, 20)
	for _, tc := range []struct {
		name          string
		width, height int
		cursor        string
	}{
		{"portrait", 180, 378, "\x1b[8;32H"},
		{"landscape", 760, 90, "\x1b[15;3H"},
		{"partial band below raster", 30, 20, "\x1b[16;39H"},
		{"fills pane", 760, 378, "\x1b[8;3H"},
		{"too wide", 761, 300, ""},
		{"last band would clip border", 300, 380, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := fmt.Sprintf("\x1bP0;0;0q\"1;1;%d;%d#0!10~\x1b\\", tc.width, tc.height)
			// An encoder may emit extra cursor controls or animation frames.
			encoded := "\x1b[?25l" + frame + "\x1b[?25h" + frame
			sequence, ok := placeSixelInPane([]byte(encoded), pane, cellSize)
			if tc.cursor == "" {
				if ok {
					t.Fatalf("accepted out-of-bounds Sixel raster: %q", sequence)
				}
				return
			}
			if !ok || !strings.Contains(sequence, tc.cursor+frame) ||
				strings.Count(sequence, frame) != 1 || strings.Contains(sequence, "\x1b[?25h") {
				t.Fatalf("want one Sixel frame at %q, got %q", tc.cursor, sequence)
			}
		})
	}
}

func TestTopicImageMouseControls(t *testing.T) {
	t.Setenv("TERMCOURSE_IMAGES", "1")
	t.Setenv("TERMCOURSE_IMAGE_PROTOCOL", "kitty")
	t.Setenv("TERMCOURSE_COLOR_MODE", "truecolor")
	t.Setenv("TERMCOURSE_IMAGE_COLUMNS", "12")
	t.Setenv("TERMCOURSE_IMAGE_LINES", "4")

	const imageURL = "https://forum.example/image.png"
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	terminal := NewTerminal(nil, &bytes.Buffer{})
	terminal.state.width.Store(80)
	terminal.state.height.Store(28)
	// The cached Kitty preview requires no image request or terminal query.
	terminal.program = tea.NewProgram(terminalModel{state: terminal.state})
	u := &UI{
		terminal: terminal, renderer: NewScreenRenderer(nil),
		style: NewStyle(testTheme(), &bytes.Buffer{}), locale: "en", mouseEnabled: true,
		cellSizeChecked: true, cellWidthPixels: 8, cellHeightPixels: 16,
		kittyImages: map[string]*kittyInlineImage{imageURL: {
			id: 1, body: encoded.Bytes(), columns: 8, rows: 4,
			placeholders: kittyPlaceholderLines(1, 8, 4),
		}},
	}
	post := discourse.JSON{"username": "reader", "raw": "![image](" + imageURL + ")\n\n" + strings.Repeat("paragraph\n\n", 14)}
	topic := discourse.JSON{"id": 1, "title": "Images"}
	all := []discourse.JSON{post}
	click := func(x, y int) string {
		return u.mouseKey(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	move := func(x, y int) string {
		return u.mouseKey(tea.MouseMotionMsg{X: x, Y: y})
	}
	checkPreview := func(scroll int) {
		t.Helper()
		u.renderTopic(topic, all, 0, scroll, false, primaryTopics)
		for _, region := range u.mouseRegions {
			if region.key != keyExpandImage {
				continue
			}
			if got := move(region.x0, region.y0); got != keyTick {
				t.Errorf("moving over the preview returned %q, want %q", got, keyTick)
			}
			if region.x1-region.x0 != 8 || click(region.x0, region.y0) != keyExpandImage ||
				click(region.x1, region.y0) != rowKey(0) {
				t.Fatalf("preview does not match its drawn bounds: %+v", region)
			}
			if scroll > 0 && click(region.x0, region.y0-1) != rowKey(0) {
				t.Fatal("scroll hint should select the post, not open the preview")
			}
			return
		}
		t.Fatal("no clickable image preview")
	}
	checkPreview(0)
	checkPreview(2)

	header := u.imageScreenHeader(80, 28)
	screen, pane := u.mainPane(header, 80, 28, 1)
	u.drawFullscreenImageFrame(screen, pane, kittyPlaceholderLines(1, 8, 4), 80, 28, "fullscreen-image-kitty", false)
	x := pane.x + (pane.width-8)/2
	if got := move(x, pane.y); got != keyTick {
		t.Errorf("moving over the fullscreen image returned %q, want %q", got, keyTick)
	}
	if got := move(x-1, pane.y); got != keyTick {
		t.Errorf("moving off the fullscreen image returned %q, want %q", got, keyTick)
	}
	bottom := pane.outerY + pane.outerHeight - 1
	for _, point := range []image.Point{
		image.Pt(x, pane.y),
		image.Pt(x-1, pane.y),
		image.Pt(x, pane.y+4),
		image.Pt(0, pane.outerY),
		image.Pt(pane.outerWidth-1, bottom),
	} {
		if key := click(point.X, point.Y); key != keyCloseImage || !u.leaveImageForKey(key) {
			t.Errorf("click inside fullscreen image box at %v returned %q", point, key)
		}
	}
	for _, y := range []int{pane.outerY - 1, bottom + 1} {
		if key := click(x, y); key == keyCloseImage {
			t.Errorf("click outside fullscreen image box at (%d, %d) closed the image", x, y)
		}
	}
	checkPreview(2)
}

func TestKittyPlacementSelectionSurvivesExpansionAndResize(t *testing.T) {
	// Each transition must replace the same explicitly selected placement.
	// An implicit placement can leave stale thumbnail geometry in Ghostty.
	viewports := []struct {
		name                         string
		width, height, columns, rows int
	}{
		{"thumbnail", 48, 6, 21, 6},
		{"expanded", 120, 30, 107, 30},
		{"collapsed", 48, 6, 21, 6},
		{"resized", 64, 14, 50, 14},
		{"expanded-again", 140, 44, 140, 39},
		{"collapsed-again", 48, 6, 21, 6},
	}
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	source.Set(0, 0, color.RGBA{R: 255, A: 255})
	background := color.RGBA{R: 10, G: 31, B: 2, A: 255}
	renderer := NewScreenRenderer(nil)
	renderer.SetBackground(background)

	// A placement ID is scoped to its image, so different images may reuse it.
	for _, imageID := range []int{0x123456, 0xabcdef} {
		t.Run(strconv.Itoa(imageID), func(t *testing.T) {
			var placementID int
			for _, viewport := range viewports {
				t.Run(viewport.name, func(t *testing.T) {
					columns, rows := kittyCellGeometry(1600, 900, viewport.width, viewport.height, 8, 16)
					if columns != viewport.columns || rows != viewport.rows {
						t.Fatalf("geometry = %dx%d, want %dx%d", columns, rows, viewport.columns, viewport.rows)
					}
					encoded, err := encodeKittyPlacement(source, imageID, columns, rows, nil)
					if err != nil {
						t.Fatal(err)
					}
					control, _, ok := strings.Cut(strings.TrimPrefix(encoded, "\x1b_G"), ";")
					if !ok {
						t.Fatal("missing Kitty graphics control data")
					}
					var options kitty.Options
					if err := options.UnmarshalText([]byte(control)); err != nil {
						t.Fatal(err)
					}
					if options.ID != imageID || options.PlacementID <= 0 || !options.VirtualPlacement || options.Columns != columns || options.Rows != rows {
						t.Fatalf("incorrect virtual placement: %+v", options)
					}
					if placementID == 0 {
						placementID = options.PlacementID
					} else if options.PlacementID != placementID {
						t.Fatalf("placement ID changed from %d to %d", placementID, options.PlacementID)
					}

					// Inspect the cells Bubble Tea receives after frame padding and
					// background filling, including reset boundaries around images.
					lines := kittyPlaceholderLines(imageID, columns, rows)
					frame := renderer.frame(lines, viewport.width+1, viewport.height+1)
					for y, line := range backgroundTestLines(frame) {
						for x, cell := range line {
							assertBackground(t, cell.Style.Bg, background)
							if x >= columns || y >= rows {
								if cell.Style.UnderlineColor != nil {
									t.Fatalf("placement color leaked to padding at %d,%d", x, y)
								}
								continue
							}
							want := string([]rune{kitty.Placeholder, kitty.Diacritic(y), kitty.Diacritic(x)})
							if cell.Content != want || cell.Style.Underline != uv.UnderlineNone {
								t.Fatalf("incorrect placeholder at %d,%d: %+v", x, y, cell)
							}
							if got := kittyTestColorID(cell.Style.Fg); got != imageID {
								t.Fatalf("placeholder image ID = %d, want %d", got, imageID)
							}
							if got := kittyTestColorID(cell.Style.UnderlineColor); got != options.PlacementID {
								t.Fatalf("placeholder placement ID = %d, want %d", got, options.PlacementID)
							}
						}
					}
				})
			}
		})
	}
}

func kittyTestColorID(value color.Color) int {
	if value == nil {
		return 0
	}
	r, g, b, _ := value.RGBA()
	return int(r>>8)<<16 | int(g>>8)<<8 | int(b>>8)
}
