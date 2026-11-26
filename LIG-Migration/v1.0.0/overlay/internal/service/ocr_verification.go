package service

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/png"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func ocrVerificationPNG() ([]byte, error) {
	small := image.NewRGBA(image.Rect(0, 0, 180, 40))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	writer := font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(12, 25)}
	writer.DrawString("RAGFLOW OCR TEST 123")
	probe := image.NewRGBA(image.Rect(0, 0, 720, 160))
	xdraw.NearestNeighbor.Scale(probe, probe.Bounds(), small, small.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, probe); err != nil {
		return nil, errors.New("cannot prepare OCR verification image")
	}
	return encoded.Bytes(), nil
}
