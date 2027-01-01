package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(day, night string) s.Color { return s.LightDark(s.Hex(day), s.Hex(night)) }

var (
	canvas = pair("#ffffff", "#1e1e20")
	rail   = pair("#f2f2f4", "#29292c")
	paper  = pair("#ffffff", "#222225")
	ink    = pair("#202024", "#f7f7fa")
	muted  = pair("#73737b", "#aaaab2")
	line   = pair("#e3e3e7", "#39393c")
	accent = pair("#007aff", "#48a5ff")
	wash   = pair("#e7e7eb", "#38383e")
	good   = pair("#108061", "#56dcb3")
	bad    = pair("#cb3749", "#ff8796")

	circle    = s.Of(s.Width(26), s.Height(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(s.RGBA(255, 255, 255, .24)), s.Hover(s.Background(s.RGBA(255, 255, 255, .42))))
	fill      = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	flex      = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	row       = s.Of(s.Align(s.Center), s.Gap(9))
	small     = s.Of(s.FontSize(12), s.TextColor(muted), s.NoWrap(true))
	title     = s.Of(s.FontSize(19), s.FontWeight(s.Bold), s.TextColor(ink), s.NoWrap(true))
	clickable = s.Of(s.Cursor(s.CursorPointer), s.Radius(9), s.Hover(s.Background(wash)))
)

func action(icon, label string) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Style(
		s.Width(29), s.Height(29), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(muted),
		s.Shadow(s.BoxShadow{}), clickable,
	).Children(func() { glyph(icon, 16) })
}

func primary(icon, label string, click func()) {
	ui.PrimaryButton("").Label(label).Style(s.Height(34), s.Radius(9), s.Gap(6), s.PaddingX(14)).OnClick(click).Children(func() {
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
