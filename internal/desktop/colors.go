package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type swatch struct {
	name string
	fill s.Attr
}

func tone(name, top, bottom, nightTop, nightBottom string) swatch {
	return swatch{name, ui.GradientFill(ui.LinearGradient{Angle: 158, From: pair(top, nightTop), To: pair(bottom, nightBottom)})}
}

// Stable fallback for old entries and CLI additions, independent of sorting.
var colors = []swatch{
	tone("蓝色", "#50acff", "#2775e9", "#398edc", "#215ac8"),
	tone("紫色", "#a184fa", "#7750dc", "#8866d7", "#613bbb"),
	tone("青色", "#46c8ce", "#0b999c", "#2ba2af", "#117479"),
	tone("橙色", "#ffb245", "#f37a28", "#ec9135", "#cd5b1e"),
	tone("粉色", "#ff738b", "#e33873", "#eb5977", "#bc275c"),
	tone("靛蓝", "#798dff", "#5054d8", "#606fdc", "#3c40b8"),
	tone("绿色", "#58cb8b", "#20a16c", "#44aa74", "#147e54"),
	tone("红色", "#ff7961", "#e74846", "#ef644b", "#c33437"),
	tone("灰色", "#96a6b7", "#617489", "#7a8da2", "#47566b"),
	tone("玫紫", "#e784e6", "#bb49ce", "#c36ad1", "#9537aa"),
}

func entryColor(name string, id int64) swatch {
	for _, color := range colors {
		if name == color.name {
			return color
		}
	}
	return colors[max(0, id-1)%int64(len(colors))]
}

func palette(color *ui.Signal[string]) {
	ui.Row().Style(row, s.Gap(11), s.Justify(s.Center)).Children(func() {
		for _, item := range colors {
			active := func() bool { return color.Get() == item.name }
			ui.Box().Label(item.name).Tooltip(item.name).Style(
				s.Width(34), s.Height(34), s.Radius(17), s.Cursor(s.CursorPointer),
				s.BorderWidth(2), s.BorderColor(s.Transparent), s.When(active, s.BorderColor(accent)),
				s.Align(s.Center), s.Justify(s.Center),
			).OnClick(func() { color.Set(item.name) }).Children(func() {
				ui.Box().Style(item.fill, s.Width(26), s.Height(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Hex("#ffffff"))).Children(func() {
					ui.Show(active, func() { glyph("Check", 15) })
				})
			})
		}
	})
}
