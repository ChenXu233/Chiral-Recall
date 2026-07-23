package server

import (
	"bytes"
	"io"
	"net/http"
)

// RelayStream reads SSE events from upstream, writes them to the client immediately,
// while simultaneously buffering the full response. Returns the complete response body.
func RelayStream(w http.ResponseWriter, upstream io.ReadCloser) []byte {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	var buf bytes.Buffer
	flusher, ok := w.(http.Flusher)
	if !ok {
		// Fallback: buffer-only, no streaming to client
		io.Copy(&buf, upstream)
		upstream.Close()
		return buf.Bytes()
	}

	// Write to both client and buffer simultaneously
	multi := io.MultiWriter(w, &buf)
	_, err := io.Copy(multi, upstream)
	if err != nil {
		// Partial blob is better than no blob — return what we have
	}
	flusher.Flush()
	upstream.Close()
	return buf.Bytes()
}
