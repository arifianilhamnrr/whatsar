package webhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/whatsar/whatsar/internal/store"
	"github.com/whatsar/whatsar/internal/wa"
)

func TestWebhookPingAndHMAC(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := wa.NewManager(wa.Options{
		DataDir:          tmp,
		AppDBPath:        filepath.Join(tmp, "whatsar.db"),
		AllowPrivateURLs: true,
		LogLevel:         "error",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	const secret = "whsec_test_123"
	var gotSig string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Whatsar-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	wh := &store.WebhookRecord{
		ID:     "wh-test-1",
		URL:    srv.URL,
		Events: []string{"message.in"},
		Secret: secret,
		Active: true,
	}
	if err := mgr.RegisterWebhook(context.Background(), wh); err != nil {
		t.Fatal(err)
	}

	d := NewDispatcher(context.Background(), mgr)
	res := d.Test(context.Background(), wh)
	if !res.Delivered || res.StatusCode != 200 {
		t.Fatalf("expected delivered 200, got %+v", res)
	}
	if want := SignPayload(gotBody, secret); gotSig != want {
		t.Fatalf("signature mismatch: got %s want %s", gotSig, want)
	}

	// Verify 404 is treated as failed delivery, not success.
	failSrv := httptest.NewServer(http.NotFoundHandler())
	defer failSrv.Close()
	wh.URL = failSrv.URL
	res404 := d.Test(context.Background(), wh)
	if res404.Delivered || res404.StatusCode != 404 {
		t.Fatalf("expected 404 failure, got %+v", res404)
	}
}
