package server

import (
	"bytes"
	"io"
	"net/http"
)

// RelayStream writes an upstream response to the client while buffering the
// full body for diagnostics. It preserves the upstream status code and
// headers, and flushes after every chunk so SSE is actually incremental.
func RelayStream(w http.ResponseWriter, resp *http.Response) []byte {
	copyResponseHeaders(w.Header(), resp.Header, resp.Uncompressed)
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/event-stream")
	}
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)

	var buf bytes.Buffer
	writer := io.MultiWriter(newFlushWriter(w), &buf)
	_, _ = io.Copy(writer, resp.Body)
	return buf.Bytes()
}

// CopyStream forwards a response body without buffering it. Used by the
// generic passthrough path, where diagnostics must not add memory overhead.
func CopyStream(w http.ResponseWriter, body io.Reader) {
	_, _ = io.Copy(newFlushWriter(w), body)
}
