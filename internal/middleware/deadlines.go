package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Default connection deadlines. The server itself runs with WriteTimeout 0:
// writing has to be bounded per route because JSON responses and streamed
// report exports have very different shapes.
const (
	// DefaultWriteTimeout bounds ordinary JSON responses.
	DefaultWriteTimeout = 30 * time.Second
	// LongWriteTimeout bounds streamed files: report exports, PDFs and file
	// downloads, which can take minutes on a slow connection.
	LongWriteTimeout = 10 * time.Minute
	// UploadReadTimeout bounds a multipart request body; router.ReadTimeout is
	// tuned for small JSON bodies and would cut off a 10 MB upload on a slow
	// link.
	UploadReadTimeout = 2 * time.Minute
)

// RequestDeadlines applies the per-request connection deadlines. Register it
// before any middleware that wraps the writer (gzip): the deadline is set on
// the raw http.ResponseWriter that gin exposes through Unwrap, which wrapping
// writers do not forward.
//
// The write timeout depends on the route: ordinary JSON responses get
// DefaultWriteTimeout, while exports, PDFs and file downloads get
// LongWriteTimeout. Multipart requests get UploadReadTimeout instead of the
// server's shorter read timeout.
func RequestDeadlines() gin.HandlerFunc {
	return requestDeadlines(DefaultWriteTimeout, LongWriteTimeout, UploadReadTimeout)
}

// requestDeadlines is RequestDeadlines with explicit budgets, so tests can use
// millisecond deadlines instead of waiting for the production values.
func requestDeadlines(defaultWrite, longWrite, uploadRead time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		rc := http.NewResponseController(rawResponseWriter(c.Writer))

		if writeTimeout := writeTimeoutFor(c.FullPath(), defaultWrite, longWrite); writeTimeout > 0 {
			_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout))
		}
		if uploadRead > 0 && isMultipart(c) {
			_ = rc.SetReadDeadline(time.Now().Add(uploadRead))
		}

		c.Next()
	}
}

// writeTimeoutFor maps a route template to its write budget.
func writeTimeoutFor(route string, defaultWrite, longWrite time.Duration) time.Duration {
	if isStreamingRoute(route) {
		return longWrite
	}
	return defaultWrite
}

// isStreamingRoute reports whether the route returns a file that can be
// large: report exports and PDFs, document/receipt downloads and the static
// upload roots.
func isStreamingRoute(route string) bool {
	switch {
	case strings.HasSuffix(route, "_export"),
		strings.HasSuffix(route, "_pdf"),
		strings.HasSuffix(route, "download_receipt"),
		strings.HasSuffix(route, "/content"),
		strings.HasSuffix(route, "/preview"),
		strings.HasSuffix(route, "/evidence"):
		return true
	case strings.HasPrefix(route, "/uploads/"), strings.HasPrefix(route, "/receipts/"):
		return true
	}
	return false
}

// rawResponseWriter unwraps gin's writer to the http.ResponseWriter that owns
// the connection, which is the one that implements SetWriteDeadline.
func rawResponseWriter(w http.ResponseWriter) http.ResponseWriter {
	if unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
		return unwrapper.Unwrap()
	}
	return w
}
