package server

import (
	"io"
	"net/http"
	"strings"
)

// hopByHopHeaders are connection-scoped and must not be forwarded by a proxy.
var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Proxy-Connection":    true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

// cloneHeaders copies request headers, dropping hop-by-hop fields,
// Content-Length (the transport sets it), Host, and optionally
// Accept-Encoding (so Go's transport can transparently decompress a
// diagnostic response).
func cloneHeaders(src http.Header, dropAcceptEncoding bool) http.Header {
	dst := make(http.Header, len(src))
	drop := make(map[string]bool)
	for _, value := range src.Values("Connection") {
		for _, field := range strings.Split(value, ",") {
			field = strings.TrimSpace(field)
			if field != "" {
				drop[http.CanonicalHeaderKey(field)] = true
			}
		}
	}
	for key, values := range src {
		canonical := http.CanonicalHeaderKey(key)
		if hopByHopHeaders[canonical] || drop[canonical] || canonical == "Host" || canonical == "Content-Length" {
			continue
		}
		if dropAcceptEncoding && canonical == "Accept-Encoding" {
			continue
		}
		for _, value := range values {
			dst.Add(canonical, value)
		}
	}
	return dst
}

// copyResponseHeaders copies upstream response headers. Content-Length is
// always dropped so the local writer can choose framing (chunked for streams,
// computed for buffered bodies). Hop-by-hop headers are dropped as well.
func copyResponseHeaders(dst, src http.Header, uncompressed bool) {
	for key, values := range src {
		canonical := http.CanonicalHeaderKey(key)
		if hopByHopHeaders[canonical] || canonical == "Content-Length" {
			continue
		}
		if uncompressed && canonical == "Content-Encoding" {
			continue
		}
		for _, value := range values {
			dst.Add(canonical, value)
		}
	}
}

type flushWriter struct {
	w io.Writer
	f http.Flusher
}

func (fw flushWriter) Write(p []byte) (int, error) {
	n, err := fw.w.Write(p)
	if fw.f != nil {
		fw.f.Flush()
	}
	return n, err
}

func newFlushWriter(w http.ResponseWriter) flushWriter {
	f, _ := w.(http.Flusher)
	return flushWriter{w: w, f: f}
}
