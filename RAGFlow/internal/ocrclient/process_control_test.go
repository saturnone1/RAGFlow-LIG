package ocrclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSupervisedClientWaitsForManualRestartAfterControlFailure(t *testing.T) {
	for _, status := range []int{401, 403} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var registrations atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/client_ocr/devices" {
					t.Error("unauthorized client reached OCR work")
				}
				registrations.Add(1)
				w.WriteHeader(status)
			}))
			defer server.Close()
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "api-key.txt"), []byte("synthetic-control-test-key"), 0600); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(config{ServerURL: server.URL, Engine: "deepdoc", APIKeyFile: "api-key.txt", ModelDir: "absent-models"})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "client.json")
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			waiting := make(chan struct{}, 1)
			finished := make(chan error, 1)
			go func() {
				handled, err := Run(ctx, []string{"--personal-ocr", "--config", path}, func(event Event) {
					if event.State == "restart_required" {
						waiting <- struct{}{}
					}
				})
				if !handled {
					err = errors.New("personal OCR mode was not handled")
				}
				finished <- err
			}()
			select {
			case <-waiting:
			case err := <-finished:
				t.Fatalf("client exited and would be restarted by Docker: %v", err)
			case <-time.After(3 * time.Second):
				t.Fatal("terminal control failure did not enter restart-required state")
			}
			select {
			case err := <-finished:
				t.Fatalf("client did not stay stopped until explicit restart: %v", err)
			case <-time.After(20 * time.Millisecond):
			}
			if registrations.Load() != 1 {
				t.Fatal("terminal failure retried registration")
			}
			cancel()
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("stop: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("waiting client ignored stop")
			}
		})
	}
}
