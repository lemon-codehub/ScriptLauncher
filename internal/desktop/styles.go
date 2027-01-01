package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(day, night string) s.Color { return s.LightDark(s.Hex(day), s.Hex(night)) }

var (
	canvas = pair("#f5f7fb", "#11151e")
	rail   = pair("#ebeff6", "#171d28")
	paper  = pair("#ffffff", "#1d2532")
	ink    = pair("#17243b", "#eff5ff")
	muted  = pair("#65758c", "#9caec6")
	line   = pair("#dce3ed", "#2d3748")
	accent = pair("#215edc", "#81b4ff")
	wash   = pair("#dfebff", "#243956")
	good   = pair("#108061", "#56dcb3")
	bad    = pair("#cb3749", "#ff8796")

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
