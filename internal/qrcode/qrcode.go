package qrcode

import (
	"errors"
	"image"
	"image/color"
)

// Matrix represents an encoded QR code symbol (ISO/IEC 18004, EC Level M).
type Matrix struct {
	Version int
	Size    int
	modules []bool
}

// At reports whether module (x, y) is dark.
func (m *Matrix) At(x, y int) bool {
	if x < 0 || y < 0 || x >= m.Size || y >= m.Size {
		return false
	}
	return m.modules[y*m.Size+x]
}

// Image renders the QR matrix with a 4-module white quiet zone at least targetPixels wide.
func (m *Matrix) Image(targetPixels int) *image.RGBA {
	const quiet = 4
	totalModules := m.Size + quiet*2
	scale := max(1, (targetPixels+totalModules-1)/totalModules)
	dim := totalModules * scale
	img := image.NewRGBA(image.Rect(0, 0, dim, dim))
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	black := color.RGBA{R: 18, G: 18, B: 20, A: 255}

	for py := 0; py < dim; py++ {
		for px := 0; px < dim; px++ {
			img.SetRGBA(px, py, white)
		}
	}
	for y := 0; y < m.Size; y++ {
		for x := 0; x < m.Size; x++ {
			if !m.At(x, y) {
				continue
			}
			x0 := (x + quiet) * scale
			y0 := (y + quiet) * scale
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetRGBA(x0+dx, y0+dy, black)
				}
			}
		}
	}
	return img
}

type versionSpec struct {
	version       int
	dataCodewords int
	ecPerBlock    int
	group1Blocks  int
	group1Data    int
	group2Blocks  int
	group2Data    int
	alignCenters  []int
}

// ISO/IEC 18004 EC Level M specifications for versions 1 through 10.
var specsM = []versionSpec{
	{version: 1, dataCodewords: 16, ecPerBlock: 10, group1Blocks: 1, group1Data: 16},
	{version: 2, dataCodewords: 28, ecPerBlock: 16, group1Blocks: 1, group1Data: 28, alignCenters: []int{6, 18}},
	{version: 3, dataCodewords: 44, ecPerBlock: 26, group1Blocks: 1, group1Data: 44, alignCenters: []int{6, 22}},
	{version: 4, dataCodewords: 64, ecPerBlock: 18, group1Blocks: 2, group1Data: 32, alignCenters: []int{6, 26}},
	{version: 5, dataCodewords: 86, ecPerBlock: 24, group1Blocks: 2, group1Data: 43, alignCenters: []int{6, 30}},
	{version: 6, dataCodewords: 108, ecPerBlock: 16, group1Blocks: 4, group1Data: 27, alignCenters: []int{6, 34}},
	{version: 7, dataCodewords: 124, ecPerBlock: 18, group1Blocks: 4, group1Data: 31, alignCenters: []int{6, 22, 38}},
	{version: 8, dataCodewords: 154, ecPerBlock: 22, group1Blocks: 2, group1Data: 38, group2Blocks: 2, group2Data: 39, alignCenters: []int{6, 24, 42}},
	{version: 9, dataCodewords: 182, ecPerBlock: 22, group1Blocks: 3, group1Data: 36, group2Blocks: 2, group2Data: 37, alignCenters: []int{6, 26, 46}},
	{version: 10, dataCodewords: 216, ecPerBlock: 26, group1Blocks: 4, group1Data: 43, group2Blocks: 1, group2Data: 44, alignCenters: []int{6, 28, 50}},
}

// Encode encodes text in byte mode at error correction level M.
func Encode(text string) (*Matrix, error) {
	payload := []byte(text)
	if len(payload) == 0 {
		return nil, errors.New("QR 内容不能为空")
	}

	var spec *versionSpec
	for i := range specsM {
		candidate := &specsM[i]
		countBits := 8
		if candidate.version >= 10 {
			countBits = 16
		}
		neededBits := 4 + countBits + len(payload)*8
		if neededBits <= candidate.dataCodewords*8 {
			spec = candidate
			break
		}
	}
	if spec == nil {
		return nil, errors.New("QR 内容过长")
	}

	dataBytes := buildDataCodewords(payload, *spec)
	codewords := interleaveBlocks(dataBytes, *spec)

	size := spec.version*4 + 17
	base := make([]bool, size*size)
	fn := make([]bool, size*size)
	placeFunctionPatterns(base, fn, size, *spec)
	placeDataBits(base, fn, size, codewords)

	bestPenalty := -1
	var bestModules []bool
	for mask := 0; mask < 8; mask++ {
		candidate := make([]bool, len(base))
		copy(candidate, base)
		applyMask(candidate, fn, size, mask)
		writeFormatInfo(candidate, size, mask)
		if spec.version >= 7 {
			writeVersionInfo(candidate, size, spec.version)
		}
		score := penaltyScore(candidate, size)
		if bestPenalty < 0 || score < bestPenalty {
			bestPenalty = score
			bestModules = candidate
		}
	}
	return &Matrix{Version: spec.version, Size: size, modules: bestModules}, nil
}

type bitBuffer struct {
	bits []bool
}

func (b *bitBuffer) appendBits(value, length int) {
	for i := length - 1; i >= 0; i-- {
		b.bits = append(b.bits, ((value>>i)&1) == 1)
	}
}

func buildDataCodewords(payload []byte, spec versionSpec) []byte {
	capacityBits := spec.dataCodewords * 8
	var buf bitBuffer
	buf.appendBits(0b0100, 4) // Byte mode
	countBits := 8
	if spec.version >= 10 {
		countBits = 16
	}
	buf.appendBits(len(payload), countBits)
	for _, ch := range payload {
		buf.appendBits(int(ch), 8)
	}
	// Terminator (up to 4 zero bits)
	terminator := min(4, capacityBits-len(buf.bits))
	buf.appendBits(0, terminator)
	// Align to byte boundary
	if rem := len(buf.bits) % 8; rem != 0 {
		buf.appendBits(0, 8-rem)
	}
	// Pad codewords 0xEC, 0x11 alternating
	pad := []int{0xEC, 0x11}
	for i := 0; len(buf.bits) < capacityBits; i++ {
		buf.appendBits(pad[i%2], 8)
	}
	out := make([]byte, spec.dataCodewords)
	for i := range out {
		var v byte
		for bit := 0; bit < 8; bit++ {
			v <<= 1
			if buf.bits[i*8+bit] {
				v |= 1
			}
		}
		out[i] = v
	}
	return out
}

var (
	gfExp [512]byte
	gfLog [256]byte
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func rsGenerator(degree int) []byte {
	poly := []byte{1}
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		root := gfExp[i]
		for j, coef := range poly {
			next[j] ^= coef
			next[j+1] ^= gfMul(coef, root)
		}
		poly = next
	}
	return poly
}

func rsRemainder(data []byte, ecLen int) []byte {
	gen := rsGenerator(ecLen)
	rem := make([]byte, ecLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		for i := 0; i < ecLen; i++ {
			rem[i] ^= gfMul(gen[i+1], factor)
		}
	}
	return rem
}

func interleaveBlocks(data []byte, spec versionSpec) []byte {
	totalBlocks := spec.group1Blocks + spec.group2Blocks
	dataBlocks := make([][]byte, 0, totalBlocks)
	ecBlocks := make([][]byte, 0, totalBlocks)

	offset := 0
	for i := 0; i < spec.group1Blocks; i++ {
		block := data[offset : offset+spec.group1Data]
		offset += spec.group1Data
		dataBlocks = append(dataBlocks, block)
		ecBlocks = append(ecBlocks, rsRemainder(block, spec.ecPerBlock))
	}
	for i := 0; i < spec.group2Blocks; i++ {
		block := data[offset : offset+spec.group2Data]
		offset += spec.group2Data
		dataBlocks = append(dataBlocks, block)
		ecBlocks = append(ecBlocks, rsRemainder(block, spec.ecPerBlock))
	}

	maxDataLen := max(spec.group1Data, spec.group2Data)
	out := make([]byte, 0, len(data)+totalBlocks*spec.ecPerBlock)
	for i := 0; i < maxDataLen; i++ {
		for _, block := range dataBlocks {
			if i < len(block) {
				out = append(out, block[i])
			}
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for _, block := range ecBlocks {
			out = append(out, block[i])
		}
	}
	return out
}

func placeFunctionPatterns(mod, fn []bool, size int, spec versionSpec) {
	set := func(x, y int, dark bool) {
		if x < 0 || y < 0 || x >= size || y >= size {
			return
		}
		mod[y*size+x] = dark
		fn[y*size+x] = true
	}

	// Finder patterns + 1-module white separators
	finders := [][2]int{{0, 0}, {size - 7, 0}, {0, size - 7}}
	for _, f := range finders {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				dark := false
				if dx >= 0 && dx <= 6 && dy >= 0 && dy <= 6 {
					dist := max(abs(dx-3), abs(dy-3))
					dark = dist != 2
				}
				set(f[0]+dx, f[1]+dy, dark)
			}
		}
	}

	// Timing patterns
	for i := 8; i < size-8; i++ {
		dark := i%2 == 0
		set(i, 6, dark)
		set(6, i, dark)
	}

	// Alignment patterns
	for _, cy := range spec.alignCenters {
		for _, cx := range spec.alignCenters {
			if (cx == 6 && cy == 6) || (cx == 6 && cy == size-7) || (cx == size-7 && cy == 6) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					dist := max(abs(dx), abs(dy))
					set(cx+dx, cy+dy, dist != 1)
				}
			}
		}
	}

	// Reserve format information areas and fixed dark module
	for i := 0; i <= 8; i++ {
		if i != 6 {
			set(i, 8, false)
			set(8, i, false)
		}
	}
	for i := 0; i < 8; i++ {
		set(size-1-i, 8, false)
		set(8, size-1-i, false)
	}
	set(8, size-8, true)

	// Reserve version information areas (versions >= 7)
	if spec.version >= 7 {
		for i := 0; i < 18; i++ {
			a := size - 11 + i%3
			b := i / 3
			set(a, b, false)
			set(b, a, false)
		}
	}
}

func placeDataBits(mod, fn []bool, size int, codewords []byte) {
	bitIndex := 0
	totalBits := len(codewords) * 8
	upward := true

	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := 0; step < size; step++ {
			y := step
			if upward {
				y = size - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				x := right - dx
				if fn[y*size+x] {
					continue
				}
				dark := false
				if bitIndex < totalBits {
					dark = ((codewords[bitIndex/8] >> (7 - bitIndex%8)) & 1) == 1
					bitIndex++
				}
				mod[y*size+x] = dark
			}
		}
		upward = !upward
	}
}

func applyMask(mod, fn []bool, size, mask int) {
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if fn[y*size+x] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (y+x)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (y+x)%3 == 0
			case 4:
				invert = (y/2+x/3)%2 == 0
			case 5:
				invert = (y*x)%2+(y*x)%3 == 0
			case 6:
				invert = ((y*x)%2+(y*x)%3)%2 == 0
			case 7:
				invert = ((y+x)%2+(y*x)%3)%2 == 0
			}
			if invert {
				mod[y*size+x] = !mod[y*size+x]
			}
		}
	}
}

func formatBitsM(mask int) int {
	// EC Level M = 00
	data := mask & 0x7
	rem := data << 10
	for i := 14; i >= 10; i-- {
		if (rem>>i)&1 != 0 {
			rem ^= 0x537 << (i - 10)
		}
	}
	return ((data << 10) | rem) ^ 0x5412
}

func writeFormatInfo(mod []bool, size, mask int) {
	bits := formatBitsM(mask)
	bit := func(i int) bool { return ((bits >> i) & 1) == 1 }

	// Copy 1 around top-left finder (bit 14 at (0,8) .. bit 0 at (8,0))
	coords1 := [15][2]int{
		{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8},
		{7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8},
	}
	for i, c := range coords1 {
		mod[c[1]*size+c[0]] = bit(i)
	}

	// Copy 2 along bottom-left and top-right
	for i := 0; i < 8; i++ {
		mod[8*size+(size-1-i)] = bit(i)
	}
	for i := 8; i < 15; i++ {
		mod[(size-15+i)*size+8] = bit(i)
	}
	mod[(size-8)*size+8] = true
}

func versionBits(version int) int {
	rem := version << 12
	for i := 17; i >= 12; i-- {
		if (rem>>i)&1 != 0 {
			rem ^= 0x1F25 << (i - 12)
		}
	}
	return (version << 12) | rem
}

func writeVersionInfo(mod []bool, size, version int) {
	bits := versionBits(version)
	for i := 0; i < 18; i++ {
		dark := ((bits >> i) & 1) == 1
		a := size - 11 + i%3
		b := i / 3
		mod[b*size+a] = dark
		mod[a*size+b] = dark
	}
}

func penaltyScore(mod []bool, size int) int {
	score := 0

	// Rule 1: 5+ consecutive same-colored modules in rows and columns
	for y := 0; y < size; y++ {
		runLen := 1
		for x := 1; x < size; x++ {
			if mod[y*size+x] == mod[y*size+x-1] {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}
	for x := 0; x < size; x++ {
		runLen := 1
		for y := 1; y < size; y++ {
			if mod[y*size+x] == mod[(y-1)*size+x] {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}

	// Rule 2: 2x2 blocks of same color
	for y := 0; y < size-1; y++ {
		for x := 0; x < size-1; x++ {
			c := mod[y*size+x]
			if c == mod[y*size+x+1] && c == mod[(y+1)*size+x] && c == mod[(y+1)*size+x+1] {
				score += 3
			}
		}
	}

	// Rule 3: finder-like 1:1:3:1:1 patterns with 4-module light margin
	p1 := [11]bool{true, false, true, true, true, false, true, false, false, false, false}
	p2 := [11]bool{false, false, false, false, true, false, true, true, true, false, true}
	for y := 0; y < size; y++ {
		for x := 0; x <= size-11; x++ {
			m1, m2 := true, true
			for k := 0; k < 11; k++ {
				v := mod[y*size+x+k]
				if v != p1[k] {
					m1 = false
				}
				if v != p2[k] {
					m2 = false
				}
			}
			if m1 || m2 {
				score += 40
			}
		}
	}
	for x := 0; x < size; x++ {
		for y := 0; y <= size-11; y++ {
			m1, m2 := true, true
			for k := 0; k < 11; k++ {
				v := mod[(y+k)*size+x]
				if v != p1[k] {
					m1 = false
				}
				if v != p2[k] {
					m2 = false
				}
			}
			if m1 || m2 {
				score += 40
			}
		}
	}

	// Rule 4: balance of dark vs light modules
	dark := 0
	for _, v := range mod {
		if v {
			dark++
		}
	}
	total := size * size
	k := abs(dark*20-total*10) / total
	score += k * 10

	return score
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
