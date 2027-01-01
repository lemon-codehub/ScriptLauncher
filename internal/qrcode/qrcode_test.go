package qrcode

import "testing"

func TestFormatAndVersionBitsMatchISO18004(t *testing.T) {
	// ISO/IEC 18004 Table C.1: EC Level M, masks 0..7
	wantFormat := []int{
		0b101010000010010, // M, mask 0
		0b101000100100101, // M, mask 1
		0b101111001111100, // M, mask 2
		0b101101101001011, // M, mask 3
		0b100010111111001, // M, mask 4
		0b100000011001110, // M, mask 5
		0b100111110010111, // M, mask 6
		0b100101010100000, // M, mask 7
	}
	for mask, want := range wantFormat {
		if got := formatBitsM(mask); got != want {
			t.Errorf("formatBitsM(%d) = %015b, want %015b", mask, got, want)
		}
	}

	// ISO/IEC 18004 Table D.1: Version 7..10
	wantVersion := map[int]int{
		7:  0b000111110010010100,
		8:  0b001000010110111100,
		9:  0b001001101010011001,
		10: 0b001010010011010011,
	}
	for v, want := range wantVersion {
		if got := versionBits(v); got != want {
			t.Errorf("versionBits(%d) = %018b, want %018b", v, got, want)
		}
	}
}

func TestEncodeURLAndImage(t *testing.T) {
	samples := []string{
		"http://192.168.1.20:8787",
		"http://100.101.102.103:8787/#code=abcdefghijklmnopqrstuvwxyz012345",
		"http://100.101.102.103:8787/#code=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_extra-long-payload-to-exercise-version-7-and-higher-version-info-bits",
	}
	for _, sample := range samples {
		m, err := Encode(sample)
		if err != nil {
			t.Fatalf("Encode(%q): %v", sample, err)
		}
		if m.Size != m.Version*4+17 {
			t.Fatalf("unexpected size %d for version %d", m.Size, m.Version)
		}
		// Verify finder corners and fixed dark module
		if !m.At(0, 0) || !m.At(3, 3) || m.At(1, 1) || !m.At(m.Size-1, 0) || !m.At(0, m.Size-1) {
			t.Fatalf("invalid finder pattern for %q", sample)
		}
		if !m.At(8, m.Size-8) {
			t.Fatalf("missing fixed dark module for %q", sample)
		}
		img := m.Image(220)
		if img.Bounds().Dx() < 220 || img.Bounds().Dx() != img.Bounds().Dy() {
			t.Fatalf("unexpected image bounds %v", img.Bounds())
		}
		// Quiet zone top-left pixel must be white
		if px := img.RGBAAt(0, 0); px.R != 255 || px.G != 255 || px.B != 255 {
			t.Fatalf("quiet zone pixel is not white: %+v", px)
		}
	}
	if _, err := Encode(""); err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestReedSolomonSyndromesAreZero(t *testing.T) {
	for _, spec := range specsM {
		data := make([]byte, spec.group1Data)
		for i := range data {
			data[i] = byte((i*37 + spec.version*13) & 0xFF)
		}
		ec := rsRemainder(data, spec.ecPerBlock)
		codeword := append(append([]byte{}, data...), ec...)
		for rootIdx := 0; rootIdx < spec.ecPerBlock; rootIdx++ {
			x := gfExp[rootIdx]
			var eval byte
			for _, coef := range codeword {
				eval = gfMul(eval, x) ^ coef
			}
			if eval != 0 {
				t.Fatalf("version %d: nonzero syndrome %d at root alpha^%d", spec.version, eval, rootIdx)
			}
		}
	}
}
