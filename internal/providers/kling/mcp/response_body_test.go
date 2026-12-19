package mcp

import (
	"io"
	"net/http"
	"songframe/internal/toolrt"
	"testing"
	"time"
)

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBody) Close() error             { return nil }

// Обрыв тела после 401 сохраняет отказ, после 200 исход ещё неизвестен.
func TestUnauthorizedWithInterruptedBody(t *testing.T) {
	for _, status := range []int{200, 401} {
		calls := 0
		c := submissionClient(t, submissionTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.RequestURI() == "/token" {
				return submissionResponse(400, "{}"), nil
			}
			calls++
			_, _ = io.ReadAll(r.Body)
			resp := submissionResponse(status, "")
			resp.Body = brokenBody{}
			resp.ContentLength = 42
			return resp, nil
		}))
		record := toolrt.NewDict()
		record.Set("access_token", "старый")
		record.Set("refresh_token", "обновление")
		record.Set("client_id", "тест")
		record.Set("token_endpoint", "https://example.invalid/token")
		record.Set("expires_at", toolrt.NewInt(0))
		if err := c.WriteCredentials(record); err != nil {
			t.Fatal(err)
		}
		_, err := c.NewSession(time.Second, "trace").Call(t.Context(), "image_to_video", nil, time.Second, nil)
		if err == nil || calls != 1 {
			t.Fatal(calls, err)
		}
		if (IsNotSent(err) || IsAuthRequired(err)) != (status == 401) {
			t.Errorf("статус %d, вызовов %d, ошибка %T: %v", status, calls, err, err)
		}
	}
}
