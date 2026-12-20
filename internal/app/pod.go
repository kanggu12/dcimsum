package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Where several pods of dcimsum are on one database, the Service has to send people to the one at
// work. A pod that is not ready would do for that, but Kubernetes also waits for every pod to be
// ready before it calls an upgrade done. So all of them are ready, each says on its own pod, in a
// label, whether it is the one at work, and the Service picks its pods by that.

// atWorkLabel is the label, "true" on the pod at work and "false" on one that stands by.
const atWorkLabel = "dcimsum-at-work"

// kubeFiles is where Kubernetes puts what a pod needs to talk to it. Tests have a folder of their own.
var kubeFiles = "/var/run/secrets/kubernetes.io/serviceaccount"

// podLabel keeps the label of this server's pod.
type podLabel struct {
	// url is the pod's, as the API of Kubernetes has it.
	url    string
	client *http.Client
	log    *slog.Logger
	// want has the value to set, the newest only.
	want chan string
	done sync.WaitGroup
}

// newPodLabel is the label of a pod given as namespace/name, nil for a server that is in none. It
// is kept until ctx ends.
func newPodLabel(ctx context.Context, pod string, log *slog.Logger) (*podLabel, error) {
	if pod == "" {
		return nil, nil
	}
	namespace, name, ok := strings.Cut(pod, "/")
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if !ok || host == "" {
		return nil, fmt.Errorf("DCIMSUM_POD is %q, which takes a pod's namespace/name and a server that runs in it", pod)
	}
	ca, err := os.ReadFile(kubeFiles + "/ca.crt")
	if err != nil {
		return nil, fmt.Errorf("reading the certificate of Kubernetes: %w", err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca)
	p := &podLabel{
		url: "https://" + net.JoinHostPort(host, port) + "/api/v1/namespaces/" + namespace + "/pods/" + name,
		// Straight to the cluster, whatever proxy the environment names for the devices' sake.
		client: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}},
		log:    log, want: make(chan string, 1),
	}
	p.done.Add(1)
	go p.keep(ctx)
	return p, nil
}

// set says whether this is the server at work. It does not wait for Kubernetes: the server works
// without it too.
func (p *podLabel) set(atWork bool) {
	if p == nil {
		return
	}
	select {
	case <-p.want:
	default:
	}
	p.want <- fmt.Sprint(atWork)
}

// wait waits for the label's keeper to end, after its context did.
func (p *podLabel) wait() {
	if p != nil {
		p.done.Wait()
	}
}

// keep sets what is wanted, and tries again until it is.
func (p *podLabel) keep(ctx context.Context) {
	defer p.done.Done()
	value, said := "", false
	retry := time.NewTicker(2 * time.Second)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case value = <-p.want:
		case <-retry.C:
		}
		if value == "" {
			continue
		}
		err := p.patch(ctx, value)
		if err == nil {
			value, said = "", false
		} else if !said && ctx.Err() == nil {
			p.log.Warn("the pod's label could not be set, so the Service may not lead to the server at work; trying again", "label", atWorkLabel, "value", value, "error", err)
			said = true
		}
	}
}

// patch sets the label.
func (p *podLabel) patch(ctx context.Context, value string) error {
	// Read each time: Kubernetes puts a new one there before the old one runs out.
	token, err := os.ReadFile(kubeFiles + "/token")
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, p.url, strings.NewReader(`{"metadata":{"labels":{"`+atWorkLabel+`":"`+value+`"}}}`))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(token)))
	req.Header.Set("Content-Type", "application/merge-patch+json")
	res, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		why, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return fmt.Errorf("%s: %s", res.Status, bytes.TrimSpace(why))
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return nil
}
