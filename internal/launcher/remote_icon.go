package launcher

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"sync"

	"golang.org/x/image/draw"
)

// Render the install icons lazily from the same logo used by the desktop app.
func remoteInstallIcon(size int) http.HandlerFunc {
	data := sync.OnceValue(func() []byte {
		src, err := png.Decode(bytes.NewReader(LogoPNG))
		if err != nil {
			return nil
		}
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if png.Encode(&buf, dst) != nil {
			return nil
		}
		return buf.Bytes()
	})
	return func(w http.ResponseWriter, _ *http.Request) {
		icon := data()
		if icon == nil {
			http.Error(w, "图标不可用", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(icon)
	}
}
