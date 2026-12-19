package app

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// levelFor is how hard to compress an answer of a kind, and whether to: text is worth it.
// Uncompressed, the pages came to 764 KB on a first load and a list of 5,000 devices to 6 MB.
// Pictures, fonts and spreadsheets are compressed already, and the event stream is not
// compressed: each event must reach the page when it is sent, and a compressor holds bytes back
// until it has enough of them.
func levelFor(kind string) (int, bool) {
	switch {
	// The answers of the API and of /metrics, made for each request and up to megabytes: the
	// fastest level, so that the server spends little on it.
	case kind == "application/json" || strings.HasSuffix(kind, "+json") || kind == "text/csv" || kind == "text/plain":
		return gzip.BestSpeed, true
	case kind == "text/event-stream":
		return 0, false
	// The files of the pages are fetched once and kept for a year: the default level.
	case strings.HasPrefix(kind, "text/") || kind == "application/javascript" || kind == "image/svg+xml" || kind == "application/xml":
		return gzip.DefaultCompression, true
	}
	return 0, false
}

// smallest is the size under which an answer of a known length goes as it is: one packet
// either way. The API's answers come without a length and are compressed whatever their size.
const smallest = 1400

// gzips keeps the writers of each level for the next answer: a writer holds large tables, too
// much to make for every request.
var gzips sync.Map

// compress sends answers gzip'ed to a client that takes them, the kinds levelFor names.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A HEAD has no body, and a range is of the bytes as they are, not compressed.
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" || !takesGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipWriter{ResponseWriter: w}
		defer g.close()
		next.ServeHTTP(g, r)
	})
}

// takesGzip says whether an Accept-Encoding header takes gzip. Names are matched in any case; a
// q of 0 refuses. gzip named outright counts over *, so that "*;q=0, gzip" takes it and
// "gzip;q=0, *" does not.
func takesGzip(header string) bool {
	gzip, star := -1.0, -1.0 // -1: not named
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "gzip" && name != "x-gzip" && name != "*" {
			continue
		}
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		if name == "*" {
			star = max(star, q)
		} else {
			gzip = max(gzip, q)
		}
	}
	if gzip >= 0 {
		return gzip > 0
	}
	return star > 0
}

// gzipWriter compresses an answer once its headers say it is worth it. The choice is made when
// the status is written, as only then are the headers known.
type gzipWriter struct {
	http.ResponseWriter
	zw      *gzip.Writer
	level   int
	decided bool
}

// decide looks at the headers as they are when the status goes out.
func (g *gzipWriter) decide(code int) {
	g.decided = true
	h := g.Header()
	// No body (204, 304), part of one (206), or compressed already.
	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified || code == http.StatusPartialContent || h.Get("Content-Encoding") != "" {
		return
	}
	kind, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	level, ok := levelFor(kind)
	if !ok {
		return
	}
	if n, err := strconv.Atoi(h.Get("Content-Length")); err == nil && n < smallest {
		return
	}
	// The length said was of the answer before it was compressed.
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	pool, _ := gzips.LoadOrStore(level, &sync.Pool{})
	zw, _ := pool.(*sync.Pool).Get().(*gzip.Writer)
	if zw == nil {
		zw, _ = gzip.NewWriterLevel(io.Discard, level)
	}
	zw.Reset(g.ResponseWriter)
	g.zw, g.level = zw, level
}

func (g *gzipWriter) WriteHeader(code int) {
	if !g.decided {
		g.decide(code)
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.decided {
		// A body written with no status is a 200, and its kind is found from its first bytes, as
		// net/http would.
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.zw != nil {
		return g.zw.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

// Flush sends what is written so far, compressed or not: the event stream flushes each event.
func (g *gzipWriter) Flush() {
	if !g.decided {
		g.WriteHeader(http.StatusOK)
	}
	if g.zw != nil {
		g.zw.Flush()
	}
	http.NewResponseController(g.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the real writer, for write deadlines.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// close ends the compressed stream and keeps the writer for another answer.
func (g *gzipWriter) close() {
	if g.zw == nil {
		return
	}
	g.zw.Close()
	g.zw.Reset(io.Discard)
	pool, _ := gzips.Load(g.level)
	pool.(*sync.Pool).Put(g.zw)
	g.zw = nil
}
