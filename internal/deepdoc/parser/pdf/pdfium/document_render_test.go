//go:build cgo

package pdfium

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"sync"
	"testing"
)

func TestDocumentRenderRetainsOwnedInputAndMatchesSinglePage(t *testing.T) {
	input, err := os.ReadFile("testdata/page_sizes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(input)
	document, err := Open(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	defer document.Close()
	clear(input)
	for _, dpi := range []float64{72, 144} {
		for page := 0; page < document.PageCount(); page++ {
			actual, err := document.RenderPage(t.Context(), page, dpi)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := RenderPage(original, page, dpi)
			if err != nil {
				t.Fatal(err)
			}
			if actual.Rect != expected.Rect || actual.Stride != expected.Stride || !bytes.Equal(actual.Pix, expected.Pix) {
				t.Fatalf("render changed: page=%d dpi=%g", page, dpi)
			}
		}
	}
	image, err := document.RenderPage(t.Context(), 0, 72)
	if err != nil {
		t.Fatal(err)
	}
	pixels := bytes.Clone(image.Pix)
	document.Close()
	if !bytes.Equal(pixels, image.Pix) {
		t.Fatal("returned pixels depend on document lifetime")
	}
}

func TestDocumentRenderRejectsInvalidOperations(t *testing.T) {
	document, err := Open(t.Context(), passwordFixture(t, "plain"))
	if err != nil {
		t.Fatal(err)
	}
	defer document.Close()
	for _, dpi := range []float64{0, -1, math.NaN(), math.Inf(1), math.MaxFloat64} {
		if _, err := document.RenderPage(t.Context(), 0, dpi); err == nil {
			t.Fatalf("accepted invalid DPI %g", dpi)
		}
	}
	for _, page := range []int{-1, document.PageCount()} {
		if _, err := document.RenderPage(t.Context(), page, 72); err == nil {
			t.Fatal("accepted invalid page")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := document.RenderPage(ctx, 0, 72); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	document.Close()
	if _, err := document.RenderPage(t.Context(), 0, 72); err == nil {
		t.Fatal("rendered closed document")
	}
}

func TestDocumentConcurrentRenderAndClose(t *testing.T) {
	document, err := Open(t.Context(), passwordFixture(t, "plain"))
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Go(func() { _, _ = document.RenderPage(t.Context(), 0, 72) })
	}
	group.Go(document.Close)
	group.Wait()
	document.Close()
}
