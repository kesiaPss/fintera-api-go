package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteTimeoutForRoute(t *testing.T) {
	def, long := 30*time.Second, 10*time.Minute

	cases := map[string]time.Duration{
		"/api/v1/contracts":                             def,
		"/api/v1/public/projects":                       def,
		"/api/v1/reports/operations_export":             long,
		"/api/v1/reports/commissions_export":            long,
		"/api/v1/reports/user_balance_pdf":              long,
		"/api/v1/users/:user_id/promise_contract_pdf":   long,
		"/api/v1/payments/:payment_id/download_receipt": long,
		"/api/v1/identity_documents/:id/content":        long,
		"/api/v1/identity_documents/:id/preview":        long,
		"/api/v1/historical_sales/:id/evidence":         long,
		"/uploads/*filepath":                            long,
		"/receipts/*filepath":                           long,
	}
	for route, want := range cases {
		assert.Equal(t, want, writeTimeoutFor(route, def, long), "route %s", route)
	}
}

// newDeadlineTestServer mirrors the production middleware order: deadlines are
// registered before gzip, so the deadline is set on the unwrapped writer.
func newDeadlineTestServer(t *testing.T, defaultWrite, longWrite, uploadRead time.Duration) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(requestDeadlines(defaultWrite, longWrite, uploadRead))
	router.Use(gzip.Gzip(gzip.DefaultCompression))
	return router
}

func startDeadlineServer(t *testing.T, router *gin.Engine) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(router)
	// Short server read timeout proves the multipart extension is what lets a
	// slow body through.
	server.Config.ReadTimeout = 50 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func slowBody() gin.HandlerFunc {
	return func(c *gin.Context) {
		_, _ = c.Writer.WriteString("start")
		time.Sleep(400 * time.Millisecond)
		_, _ = c.Writer.WriteString("end")
	}
}

func TestRequestDeadlines_ShortRouteTimesOutLongRouteDoesNot(t *testing.T) {
	router := newDeadlineTestServer(t, 100*time.Millisecond, 3*time.Second, time.Minute)
	handler := slowBody()
	router.GET("/json", handler)
	router.GET("/reports/test_export", handler)
	server := startDeadlineServer(t, router)

	// Ordinary JSON route: the write deadline fires during the handler sleep.
	resp, err := http.Get(server.URL + "/json")
	if err == nil {
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr == nil {
			assert.NotEqual(t, "startend", string(body), "deadline should cut the slow JSON response")
		}
	}

	// Streaming export route: the long deadline lets the whole body through.
	resp, err = http.Get(server.URL + "/reports/test_export")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "startend", string(body))
}

func TestRequestDeadlines_ExtendsMultipartReadDeadline(t *testing.T) {
	router := newDeadlineTestServer(t, time.Minute, time.Minute, 2*time.Second)
	router.POST("/upload", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.String(http.StatusBadRequest, "read failed")
			return
		}
		c.String(http.StatusOK, strconv.Itoa(len(body)))
	})
	server := startDeadlineServer(t, router)

	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte(strings.Repeat("a", 4096)))
		time.Sleep(300 * time.Millisecond) // well past the 50ms server read timeout
		_, _ = pw.Write([]byte(strings.Repeat("b", 4096)))
		_ = pw.Close()
	}()

	req, err := http.NewRequest(http.MethodPost, server.URL+"/upload", pr)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "8192", string(body), "the multipart read deadline must be extended")
}
