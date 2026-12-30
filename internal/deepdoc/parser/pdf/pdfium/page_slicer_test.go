//go:build cgo

package pdfium

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
)

func TestPageSlicerPreservesPageOrderAndGeometry(t *testing.T) {
	input, err := os.ReadFile("testdata/page_sizes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	before := append([]byte(nil), input...)
	source, err := Open(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	wanted := []int{2, 0, 1, 2}
	output, err := source.Extract(t.Context(), wanted)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, input) {
		t.Fatal("original PDF mutated")
	}
	original, _, err := PageSizes(t.Context(), input, []int{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	actual, count, err := PageSizes(t.Context(), output, []int{0, 1, 2, 3})
	if err != nil || count != len(wanted) {
		t.Fatalf("output count=%d err=%v", count, err)
	}
	for index, page := range wanted {
		if !reflect.DeepEqual(actual[index], original[page]) {
			t.Fatalf("page order/rotation/geometry changed: source=%d output=%d", page, index)
		}
	}
}

func TestPageSlicerFortyPageWindows(t *testing.T) {
	seed, err := Open(t.Context(), passwordFixture(t, "plain"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := seed.Extract(t.Context(), make([]int, 87))
	seed.Close()
	if err != nil {
		t.Fatal(err)
	}
	source, err := Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if source.PageCount() != 87 {
		t.Fatal("source count changed")
	}
	for start := 0; start < 87; start += 40 {
		stop := min(start+40, 87)
		indices := make([]int, stop-start)
		for i := range indices {
			indices[i] = start + i
		}
		output, err := source.Extract(t.Context(), indices)
		if err != nil {
			t.Fatal(err)
		}
		_, count, err := PageSizes(t.Context(), output, nil)
		if err != nil || count != len(indices) {
			t.Fatalf("window %d count=%d err=%v", start, count, err)
		}
	}
}

func TestPageSlicerCancellationInvalidSelectionAndClose(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Open(ctx, passwordFixture(t, "plain")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), []byte("not a PDF")); !errors.Is(err, ErrInvalidPDF) {
		t.Fatal(err)
	}
	source, err := Open(t.Context(), passwordFixture(t, "plain"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if _, err := source.Extract(ctx, []int{0}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, pages := range [][]int{nil, {-1}, {1}, {0, 99}} {
		if _, err := source.Extract(t.Context(), pages); err == nil {
			t.Fatal("invalid page selection accepted", pages)
		}
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() { _, _ = source.Extract(t.Context(), []int{0}) })
	}
	group.Go(source.Close)
	group.Wait()
	source.Close()
	if _, err := source.Extract(t.Context(), []int{0}); err == nil {
		t.Fatal("closed native document used")
	}
}
