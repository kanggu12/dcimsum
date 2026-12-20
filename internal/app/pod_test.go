package app

import (
	"context"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A server in a pod says on it whether it is the one at work, and says it again until Kubernetes
// has taken it.
func TestPodLabel(t *testing.T) {
	asked := make(chan string, 10)
	refuse := true
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/namespaces/dcim/pods/dcimsum-1" || r.Header.Get("Authorization") != "Bearer t" || r.Header.Get("Content-Type") != "application/merge-patch+json" {
			t.Errorf("%s %s %v", r.Method, r.URL.Path, r.Header)
		}
		if refuse {
			refuse = false
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		asked <- string(b)
	}))
	defer kube.Close()
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw})
	for name, text := range map[string][]byte{"ca.crt": ca, "token": []byte("t\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was := kubeFiles
	kubeFiles = dir
	defer func() { kubeFiles = was }()
	u, _ := url.Parse(kube.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	t.Setenv("KUBERNETES_SERVICE_HOST", host)
	t.Setenv("KUBERNETES_SERVICE_PORT", port)

	log := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	p, err := newPodLabel(ctx, "dcim/dcimsum-1", log)
	if err != nil {
		t.Fatal(err)
	}
	for _, atWork := range []bool{false, true} {
		p.set(atWork)
		want := `{"metadata":{"labels":{"dcimsum-at-work":"false"}}}`
		if atWork {
			want = `{"metadata":{"labels":{"dcimsum-at-work":"true"}}}`
		}
		select {
		case got := <-asked:
			if got != want {
				t.Errorf("%s, want %s", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("nothing was said")
		}
	}
	cancel()
	p.wait()

	// Outside a pod there is nothing to say and nothing to do.
	none, err := newPodLabel(context.Background(), "", log)
	if none != nil || err != nil {
		t.Fatalf("%v, %v", none, err)
	}
	none.set(true)
	none.wait()
	if _, err := newPodLabel(context.Background(), "dcimsum-1", log); err == nil {
		t.Error("a pod without its namespace was taken")
	}
}
