//go:build cgo

package pdfium

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

//go:embed testdata/passwords.json
var passwordFixtures []byte

func passwordFixture(t *testing.T, name string) []byte {
	t.Helper()
	var fixtures map[string]string
	if err := json.Unmarshal(passwordFixtures, &fixtures); err != nil {
		t.Fatal(err)
	}
	encoded, ok := fixtures[name]
	if !ok {
		t.Fatal("unknown fixture", name)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPreparePDFPlainAndProtected(t *testing.T) {
	ctx := context.Background()
	plain := passwordFixture(t, "plain")
	got, err := PreparePDF(ctx, plain, "")
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("plain PDF changed: %v", err)
	}
	protected := passwordFixture(t, "AES-256")
	before := append([]byte(nil), protected...)
	if _, err := PreparePDF(ctx, protected, ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("missing password: %v", err)
	}
	if _, err := PreparePDF(ctx, protected, "wrong-password"); !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	for _, password := range []string{"open-password", "owner-password"} {
		opened, err := PreparePDF(ctx, protected, password)
		if err != nil {
			t.Fatalf("correct password: %v", err)
		}
		if _, err := PreparePDF(ctx, opened, ""); err != nil {
			t.Fatalf("decrypted PDF still needs password: %v", err)
		}
		sizes, count, err := PageSizes(ctx, opened, []int{0})
		if err != nil || count != 1 || sizes[0][0] <= 0 {
			t.Fatalf("decrypted PDF pages invalid: %v", err)
		}
	}
	if !bytes.Equal(before, protected) {
		t.Fatal("original upload mutated")
	}
	permissions := passwordFixture(t, "permissions")
	if _, err := PreparePDF(ctx, permissions, ""); err != nil {
		t.Fatalf("permissions-only PDF: %v", err)
	}
}

func TestPreparePDFInvalidAndCancelled(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("%PDF-1.7\n damaged"), []byte("not a PDF")} {
		if _, err := PreparePDF(context.Background(), data, ""); !errors.Is(err, ErrInvalidPDF) {
			t.Fatalf("invalid file reported as password error: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PreparePDF(ctx, []byte("%PDF"), ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel ignored: %v", err)
	}
}

func TestPreparePDFConcurrent(t *testing.T) {
	data := passwordFixture(t, "AES-256")
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if _, err := PreparePDF(context.Background(), data, "open-password"); err != nil {
				t.Errorf("parallel decrypt: %v", err)
			}
		})
	}
	group.Wait()
}

func TestPreparePDFEncryptionAlgorithms(t *testing.T) {
	for _, name := range []string{"RC4-40", "RC4-128", "AES-128", "AES-256-R5", "AES-256", "unicode"} {
		t.Run(name, func(t *testing.T) {
			password := "open-password"
			if name == "unicode" {
				password = "한글 암호 🔐"
			}
			opened, err := PreparePDF(context.Background(), passwordFixture(t, name), password)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparePDF(context.Background(), opened, ""); err != nil {
				t.Fatal("output still encrypted", err)
			}
		})
	}
}
