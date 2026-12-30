//go:build cgo

package pdfoxide

import (
	"bytes"
	"image"
	"sync"
	"testing"

	"ragflow/internal/deepdoc/parser/pdf/pdfium"
)

func TestEngineReusesRendererAndClosesIt(t *testing.T) {
	data := buildTestPDF(t, 3, 90)
	engine, err := NewEngine(data)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if engine.renderer != nil {
		t.Fatal("text-only engine eagerly opens renderer")
	}
	for page := 0; page < 3; page++ {
		actual, err := engine.RenderPageImage(page, 72)
		if err != nil {
			t.Fatal(err)
		}
		renderer := engine.renderer
		expected, err := pdfium.RenderPage(data, page, 72)
		if err != nil {
			t.Fatal(err)
		}
		pixels := actual.(*image.RGBA)
		if pixels.Rect != expected.Rect || !bytes.Equal(pixels.Pix, expected.Pix) {
			t.Fatal("cached renderer changed page pixels")
		}
		if _, err := engine.RenderPageImage(page, 144); err != nil {
			t.Fatal(err)
		}
		if renderer != engine.renderer {
			t.Fatal("renderer replaced between pages")
		}
	}
	renderer := engine.renderer
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := renderer.RenderPage(t.Context(), 0, 72); err == nil {
		t.Fatal("engine leaked open renderer")
	}
	if _, err := engine.RenderPageImage(0, 72); err == nil {
		t.Fatal("closed engine reopened renderer")
	}
}

func TestEngineRenderConcurrentClose(t *testing.T) {
	engine, err := NewEngine(buildTestPDF(t, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for page := 0; page < 2; page++ {
		group.Go(func() { _, _ = engine.RenderPageImage(page, 72) })
	}
	group.Go(func() { _ = engine.Close() })
	group.Wait()
	_ = engine.Close()
}
