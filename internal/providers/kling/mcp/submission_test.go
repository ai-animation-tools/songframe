package mcp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/toolrt"
)

// submissionTransport подменяет HTTP без сокетов: сценарий сам задаёт момент подключения
// и принятия тела, чтобы классификация оплаты проверялась независимо от внешнего сервиса.
type submissionTransport func(*http.Request) (*http.Response, error)

// RoundTrip передаёт запрос сценарию без сети.
func (f submissionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// submissionClient использует только временные выдуманные credentials и подставной транспорт.
func submissionClient(t *testing.T, transport http.RoundTripper) *Client {
	t.Helper()
	c := NewClient(t.TempDir())
	c.BaseURL = "https://example.invalid"
	c.once.Do(func() { c.client = &http.Client{Transport: transport} })
	return c
}

// submissionResponse возвращает тело OAuth или отказ MCP без сетевого соединения.
func submissionResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

// TestPostLocalFailuresNotSent покрывает ошибки expiring/bearer и обе ветки Refresh:
// до первого запроса инструмента и после 401, которым сервер явно отверг его тело.
func TestPostLocalFailuresNotSent(t *testing.T) {
	for _, after401 := range []bool{false, true} {
		for _, failure := range []string{"expiring", "bearer", "lock", "endpoint", "write"} {
			if after401 && failure == "bearer" {
				continue
			}
			t.Run(map[bool]string{false: "до вызова", true: "после 401"}[after401]+"/"+failure, func(t *testing.T) {
				mcpCalls, tokenCalls, accepted := 0, 0, 0
				var c *Client
				breakRecord := func() {
					record := c.ReadCredentials()
					switch failure {
					case "expiring":
						record.Set("expires_at", "повреждено")
					case "bearer":
						record.Set("access_token", toolrt.NewInt(17))
					case "lock":
						if err := os.Mkdir(filepath.Join(filepath.Dir(c.CredentialsPath()), "credentials.lock"), 0o700); err != nil {
							t.Fatal(err)
						}
					case "endpoint":
						record.Set("token_endpoint", "не адрес")
					}
					if err := c.WriteCredentials(record); err != nil {
						t.Fatal(err)
					}
				}
				c = submissionClient(t, submissionTransport(func(r *http.Request) (*http.Response, error) {
					_, _ = io.ReadAll(r.Body)
					if r.URL.RequestURI() == "/token" {
						tokenCalls++
						if failure == "write" {
							if err := os.Remove(c.CredentialsPath()); err != nil {
								t.Fatal(err)
							}
							if err := os.Mkdir(c.CredentialsPath(), 0o700); err != nil {
								t.Fatal(err)
							}
						}
						return submissionResponse(200, `{"access_token":"новый","expires_in":3600}`), nil
					}
					mcpCalls++
					if !after401 {
						accepted++
						t.Fatal("инструмент вызван до исправления входа")
					}
					// 401 получен после чтения тела, но задание не принято; при обновлении
					// экспирация и bearer читаются из новой повреждённой записи под lock.
					breakRecord()
					return submissionResponse(401, "отказ входа"), nil
				}))
				record := toolrt.NewDict()
				record.Set("access_token", "старый")
				record.Set("refresh_token", "обновление")
				record.Set("client_id", "тест")
				record.Set("token_endpoint", "https://example.invalid/token")
				record.Set("expires_at", toolrt.NewInt(0))
				if !after401 && failure != "bearer" && failure != "expiring" {
					record.Set("expires_at", toolrt.NewInt(1))
				}
				if err := c.WriteCredentials(record); err != nil {
					t.Fatal(err)
				}
				if !after401 {
					breakRecord()
				}
				s := c.NewSession(time.Second, "trace")
				_, _, err := s.post(context.Background(), toolrt.NewDict(), time.Second)
				if !IsNotSent(err) {
					t.Fatalf("ожидалось «не отправлено», получено %T: %v", err, err)
				}
				wantCalls := 0
				if after401 {
					wantCalls = 1
				}
				if mcpCalls != wantCalls || accepted != 0 {
					t.Fatalf("вызовов %d, принято %d", mcpCalls, accepted)
				}
				if failure == "write" && tokenCalls != 1 {
					t.Fatal("ошибка записи обновлённого входа не достигнута")
				}
			})
		}
	}
}

// TestRequestCancellationBoundary подтверждает отмену net/http до Dial и во время него.
// После получения соединения даже отмена остаётся неизвестным исходом; иной обрыв — тоже.
func TestRequestCancellationBoundary(t *testing.T) {
	t.Run("до соединения", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c := submissionClient(t, &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("Dial вызван с отменённым контекстом")
			return nil, context.Canceled
		}})
		_, err := c.request(ctx, "POST", c.BaseURL, []byte("платное тело"), nil, time.Second)
		if !IsNotSent(err) {
			t.Fatalf("%T: %v", err, err)
		}
	})
	t.Run("во время соединения", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			close(started)
			<-release
			close(done)
			return nil, context.Canceled
		}}
		defer transport.CloseIdleConnections()
		c := submissionClient(t, transport)
		result := make(chan error, 1)
		go func() {
			_, err := c.request(ctx, "POST", c.BaseURL, []byte("платное тело"), nil, time.Second)
			result <- err
		}()
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("Dial не вызван")
		}
		cancel()
		select {
		case err := <-result:
			if !IsNotSent(err) {
				t.Fatalf("%T: %v", err, err)
			}
		case <-time.After(time.Second):
			t.Fatal("отмена не завершила запрос")
		}
		close(release)
		<-done
	})
	for _, connected := range []bool{false, true} {
		t.Run(map[bool]string{false: "неизвестный обрыв", true: "отмена после соединения"}[connected], func(t *testing.T) {
			c := submissionClient(t, submissionTransport(func(r *http.Request) (*http.Response, error) {
				if connected {
					if trace := httptrace.ContextClientTrace(r.Context()); trace != nil && trace.GotConn != nil {
						trace.GotConn(httptrace.GotConnInfo{})
					}
				}
				_, _ = io.ReadAll(r.Body)
				if connected {
					return nil, context.Canceled
				}
				return nil, errors.New("обрыв после возможной отправки")
			}))
			_, err := c.request(context.Background(), "POST", c.BaseURL, []byte("платное тело"), nil, time.Second)
			var unknown *TransportError
			if IsNotSent(err) || !errors.As(err, &unknown) {
				t.Fatalf("неопределённость потеряна: %T: %v", err, err)
			}
		})
	}
}
