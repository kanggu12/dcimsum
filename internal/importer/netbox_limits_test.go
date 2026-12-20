package importer

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A page of more objects than any has is refused before anything is made of it.
func TestNetBoxPageOfNulls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/status/"):
			io.WriteString(w, `{"netbox-version":"4.2.0"}`)
		case strings.HasSuffix(r.URL.Path, "/dcim/devices/"):
			io.WriteString(w, `{"next":null,"results":[null`+strings.Repeat(",null", maxNetBoxItems)+`]}`)
		default:
			io.WriteString(w, `{"next":null,"results":[]}`)
		}
	}))
	defer srv.Close()
	_, err := ReadNetBox(t.Context(), NetBoxSource{ThisHost: true, URL: srv.URL, Token: "x"})
	var ne *NetBoxError
	if !errors.As(err, &ne) || !strings.Contains(ne.Msg, "objects for one page") {
		t.Errorf("%v", err)
	}
}

// The server does not read itself, or the address where a cloud keeps a machine's credentials.
func TestNetBoxOnThisHost(t *testing.T) {
	for address, thisHost := range map[string]bool{
		"http://127.0.0.1:8000": false, "http://localhost:8000": false, "http://[::1]": false, "http://169.254.169.254": true,
	} {
		var refused *NetBoxError
		if _, err := ReadNetBox(t.Context(), NetBoxSource{URL: address, Token: "x", ThisHost: thisHost}); !errors.As(err, &refused) || refused.Field != "url" || !strings.Contains(refused.Msg, "nothing is sent there") {
			t.Errorf("%s: %v", address, err)
		}
	}
}
