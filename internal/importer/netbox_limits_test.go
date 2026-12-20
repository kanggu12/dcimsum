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
	_, err := ReadNetBox(t.Context(), NetBoxSource{URL: srv.URL, Token: "x"})
	var ne *NetBoxError
	if !errors.As(err, &ne) || !strings.Contains(ne.Msg, "objects for one page") {
		t.Errorf("%v", err)
	}
}
