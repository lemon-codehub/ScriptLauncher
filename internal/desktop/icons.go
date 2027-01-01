package desktop

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"image"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"scriptlauncher/internal/icons"
)

//go:embed assets/emoji.tsv
var emojiData string

type iconOption struct{ name, keywords string }

const vectorLimit = 256

var vectors = map[string]*ui.SVG{}
var symbols []iconOption
var emojis = sync.OnceValue(func() []iconOption {
	var items []iconOption
	for line := range strings.SplitSeq(emojiData, "\n") {
		glyph, keywords, ok := strings.Cut(line, "\t")
		if ok {
			items = append(items, iconOption{"emoji:" + glyph, glyph + " " + keywords})
		}
	}
	return items
})

func init() {
	for _, name := range icons.Names() {
		symbols = append(symbols, iconOption{name, strings.ToLower(name)})
	}
}

func vector(name string) *ui.SVG {
	if svg := vectors[name]; svg != nil {
		return svg
	}
	svg, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + icons.Path(name) + "</svg>"))
	if err != nil {
		return nil
	}
	if len(vectors) >= vectorLimit {
		clear(vectors)
	}
	vectors[name] = svg
	return svg
}

func glyph(name string, size int) {
	ui.Icon(vector(name)).Style(s.Width(size), s.Height(size), s.Shrink(0))
}

func thumbnail(data []byte) *ui.Bitmap {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 16000000 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := img.Bounds()
	d := min(b.Dx(), b.Dy())
	corner := b.Min.Add(image.Pt((b.Dx()-d)/2, (b.Dy()-d)/2))
	thumb := image.NewRGBA(image.Rect(0, 0, 96, 96))
	draw.CatmullRom.Scale(thumb, thumb.Bounds(), img, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(d, d))}, draw.Src, nil)
	return ui.NewBitmap(thumb)
}

func (a *app) icon(name string, size int) {
	if emoji, ok := strings.CutPrefix(name, "emoji:"); ok {
		ui.Text(emoji).Style(s.FontSize(size), s.NoWrap(true))
		return
	}
	if strings.HasPrefix(name, "custom:data:image/") {
		// A data URL can be several MiB. Keep only its digest and the thumbnail.
		key := sha256.Sum256([]byte(name))
		bmp, ok := a.images[key]
		if !ok {
			_, encoded, _ := strings.Cut(name, ",")
			data, err := base64.StdEncoding.DecodeString(encoded)
			if err == nil {
				bmp = thumbnail(data)
			}
			if len(a.images) >= 80 {
				clear(a.images)
			}
			a.images[key] = bmp
		}
		if bmp != nil {
			ui.Image(bmp).Fit(ui.Cover).Style(s.Width(size), s.Height(size), s.Radius(5))
			return
		}
	}
	glyph(name, size)
}

func (a *app) iconSelector(value, color *ui.Signal[string]) {
	open := ui.NewSignal(false)
	iconButton := ui.Button("").Label("选择图标").Style(s.Width(46), s.Height(46), s.Radius(12), s.Padding(0))
	if color != nil {
		iconButton.Style(s.BorderWidth(0), s.TextColor(s.Hex("#ffffff")), s.Dynamic(func() s.Attr { return entryColor(color.Get(), 1).fill }))
	}
	iconButton.OnClick(func() { open.Set(true) }).Children(func() { ui.Dynamic(func() { a.icon(value.Get(), 24) }) })
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(sheet, s.Width(516), s.Gap(12))
		ui.Text("选择图标").Style(title)
		tab := ui.NewSignal(0)
		query := ui.NewSignal("")
		ui.Row().Style(row).Children(func() {
			segments(tab, "Lucide", "Emoji")
			ui.SearchField(query).Placeholder("搜索图标").Label("搜索图标").Style(flex, s.Radius(15), s.Height(30))
			button("本地图片…").OnClick(func() {
				a.pick("选择自定义图标", false, true, func(path string) { value.Set(path); open.Set(false) })
			})
		})
		filtered := func() []iconOption {
			source := symbols
			if tab.Get() == 1 {
				source = emojis()
			}
			q := strings.ToLower(strings.TrimSpace(query.Get()))
			if q == "" {
				return source
			}
			var found []iconOption
			for _, item := range source {
				if strings.Contains(item.keywords, q) {
					found = append(found, item)
				}
			}
			return found
		}
		ui.GridView(filtered, func(i iconOption) string { return i.name }, func(i iconOption, r ui.ListRow) {
			r.Element().Style(clickable, s.Align(s.Center), s.Justify(s.Center)).Label(i.name).Tooltip(i.name).OnClick(func() { value.Set(i.name); open.Set(false) })
			a.icon(i.name, 22)
		}).CellSize(43, 43).Style(s.Height(304), s.Gap(3))
		ui.Text("图片支持 PNG、JPG、WebP 和 GIF，最大 2 MB").Style(small)
	})
}
