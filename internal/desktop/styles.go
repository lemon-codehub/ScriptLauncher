package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(day, night string) s.Color { return s.LightDark(s.Hex(day), s.Hex(night)) }

var (
	canvas      = pair("#f6f7f9", "#18181b")
	rail        = pair("#eceef2", "#242429")
	paper       = pair("#ffffff", "#222227")
	glassPill   = pair("#ffffffeb", "#2c2c33e6")
	glassActive = pair("#ffffff", "#51515a")
	glassEdge   = pair("#00000012", "#ffffff1c")
	ink         = pair("#1c1c21", "#f6f6fa")
	muted       = pair("#62626c", "#b4b4bf")
	line        = pair("#e2e3e8", "#35353c")
	accent      = pair("#0069dd", "#63b3ff")
	wash        = pair("#e5e7ec", "#38383f")
	good        = pair("#108061", "#56dcb3")
	bad         = pair("#cb3749", "#ff8796")

	sheetFill     = pair("#f4f5f8", "#232327")
	groupFill     = pair("#ffffff", "#303035")
	trackFill     = pair("#76768022", "#76768038")
	separator     = pair("#3c3c431f", "#ebebf526")
	compactButton = s.Of(s.Height(30), s.Radius(15), s.Padding(0, 14), s.FontSize(13), s.FontWeight(500))
	dialogButton  = s.Of(s.Height(32), s.Radius(16), s.MinWidth(78), s.Padding(0, 16), s.FontWeight(500))
	sheet         = s.Of(s.Radius(24), s.Padding(22), s.TextColor(ink))
	neutral       = s.Of(
		s.Background(pair("#ededf1", "#48484f")), s.BorderWidth(0), s.TextColor(ink),
		s.Hover(s.Background(pair("#e2e2e8", "#56565f"))),
		s.Pressed(s.Background(pair("#d5d5dd", "#63636c"))),
	)

	glassShadow = s.Shadow(
		s.BoxShadow{Y: 1, Blur: 4, Color: s.RGBA(0, 0, 0, .06)},
		s.BoxShadow{Y: 1, Blur: 0, Color: pair("#ffffffaa", "#ffffff17"), Inset: true},
	)
	pillActiveShadow = s.Shadow(
		s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, .10)},
	)
	cardShadow = s.Shadow(
		s.BoxShadow{Y: -1, Blur: 0, Color: s.RGBA(0, 0, 0, .09), Inset: true},
		s.BoxShadow{Y: 1, Blur: 0, Color: s.RGBA(255, 255, 255, .28), Inset: true},
	)
	primaryShadow = s.Shadow(
		s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(0, 122, 255, .28)},
		s.BoxShadow{Y: 1, Blur: 0, Color: s.RGBA(255, 255, 255, .24), Inset: true},
	)

	circle    = s.Of(s.Width(26), s.Height(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(s.RGBA(255, 255, 255, .24)), s.Hover(s.Background(s.RGBA(255, 255, 255, .42))))
	fill      = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	flex      = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	row       = s.Of(s.Align(s.Center), s.Gap(9))
	small     = s.Of(s.FontSize(12), s.TextColor(muted), s.NoWrap(true))
	title     = s.Of(s.FontSize(19), s.FontWeight(s.Bold), s.TextColor(ink), s.NoWrap(true))
	clickable = s.Of(s.Cursor(s.CursorPointer), s.Radius(10), s.Hover(s.Background(wash)))
)

func action(icon, label string) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Style(
		s.Width(28), s.Height(28), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(muted),
		s.Shadow(s.BoxShadow{}), s.Cursor(s.CursorPointer), s.Radius(14), s.Hover(s.Background(wash), s.TextColor(ink)), s.Pressed(s.Background(separator)),
	).Children(func() { glyph(icon, 15) })
}

func closeButton(label string, click func()) {
	action("X", label).Style(s.Background(trackFill), s.TextColor(ink), s.Hover(s.Background(separator))).OnClick(click)
}

func button(label string) ui.Element {
	return ui.Button(label).Style(compactButton, neutral)
}

// Keep the toolkit's focus, selection, and arrow-key behavior for every segment.
func segments(selected *ui.Signal[int], labels ...string) *ui.ChoiceElement {
	c := ui.Segmented(selected, labels...)
	c.Style(s.Height(30), s.Padding(2), s.Radius(15), s.BorderWidth(0), s.Background(trackFill))
	for i := range labels {
		c.Choice(i).Style(s.Radius(13), s.Padding(0, 13), s.FontSize(13), s.TextColor(ink),
			s.Hover(s.Background(glassEdge)), s.Checked(s.Background(glassActive), s.FontWeight(s.Semibold), pillActiveShadow))
	}
	return c
}

func primary(icon, label string, click func()) {
	ui.PrimaryButton("").Label(label).Style(dialogButton, s.Gap(6), primaryShadow).OnClick(click).Children(func() {
		glyph(icon, 16)
		ui.Text(label).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

func statusColor(status string) s.Color {
	switch status {
	case "running":
		return accent
	case "success":
		return good
	case "failed":
		return bad
	}
	return muted
}
