package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/toolrt"
)

// Лёгкие сценарии входа и обновления на минимальном OAuth-сервере httptest: точные байты
// запросов проверяют эталоны traces.json, здесь — цикл браузер → колбэк → обмен кода, права
// файла входа, отзыв прежнего токена, таймаут/отмена/занятые порты и однократный refresh при
// параллельных вызовах. К настоящему Kling тесты не обращаются.

// authServer — OAuth-сервер Kling без метаданных (вход идёт по адресам <base>/auth/*).
type authServer struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string
	issued    int
	refreshes int
	resources []string
	deny      bool
	revoked   []string
	requests  []string
}

func newAuthServer(t *testing.T) *authServer {
	t.Helper()
	server := &authServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(server.serve))
	t.Cleanup(server.Close)
	return server
}

func (s *authServer) serve(writer http.ResponseWriter, request *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, request.Method+" "+request.URL.Path)
	_ = request.ParseForm()
	answer := func(status int, body string) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(body))
	}
	switch request.URL.Path {
	case "/auth/register":
		answer(201, `{"client_id": "songframe-test"}`)
	case "/auth/token":
		s.resources = append(s.resources, request.PostForm.Get("resource"))
		if s.deny {
			answer(400, `{"error":"invalid_grant"}`)
			return
		}
		switch request.PostForm.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(request.PostForm.Get("code_verifier")))
			if request.PostForm.Get("code") != "code-1" || base64.RawURLEncoding.EncodeToString(sum[:]) != s.challenge {
				answer(400, `{"error": "invalid_grant"}`)
				return
			}
		case "refresh_token":
			s.refreshes++
			// Медленный ответ: параллельные вызовы должны дождаться блокировки, а не обновлять сами.
			time.Sleep(50 * time.Millisecond)
		}
		s.issued++
		answer(200, fmt.Sprintf(`{"access_token": "access-%d", "refresh_token": "refresh-%d", "expires_in": 3600}`, s.issued, s.issued))
	case "/auth/revoke":
		s.revoked = append(s.revoked, request.PostForm.Get("token"))
		answer(200, `{}`)
	default:
		http.NotFound(writer, request)
	}
}

// browser — «пользователь подтвердил вход»: проверяет адрес авторизации и переходит на колбэк.
func (s *authServer) browser(t *testing.T) func(string) error {
	return func(authorize string) error {
		parsed, err := url.Parse(authorize)
		if err != nil {
			return err
		}
		query := parsed.Query()
		if parsed.Path != "/auth/authorize" || query.Get("code_challenge_method") != "S256" || query.Get("resource") != s.URL+"/mcp/plugin" {
			t.Errorf("адрес авторизации: %s", authorize)
		}
		s.mu.Lock()
		s.challenge = query.Get("code_challenge")
		s.mu.Unlock()
		go func() {
			response, err := http.Get(query.Get("redirect_uri") + "?code=code-1&state=" + url.QueryEscape(query.Get("state")))
			if err == nil {
				response.Body.Close()
			}
		}()
		return nil
	}
}

func testClient(t *testing.T, base string) *Client {
	return &Client{StateDir: t.TempDir(), BaseURL: base, LoginPorts: []int{0}}
}

func TestLoginStoresCredentials(t *testing.T) {
	server := newAuthServer(t)
	client := testClient(t, server.URL)
	lines := []string{}
	report := func(line string) { lines = append(lines, line) }
	if _, err := client.Login(context.Background(), LoginOptions{Timeout: 5 * time.Second, Report: report, OpenBrowser: server.browser(t)}); err != nil {
		t.Fatalf("вход: %v", err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "AUTHORIZE_URL "+server.URL+"/auth/authorize?") {
		t.Errorf("сообщения входа: %q", lines)
	}
	record := client.ReadCredentials()
	if record == nil || strings.Join(record.Keys(), ",") != "client_id,token_endpoint,revocation_endpoint,resource,scope,access_token,refresh_token,expires_at" {
		t.Fatalf("запись входа: %v", record)
	}
	if record.Value("access_token") != "access-1" || record.Value("token_endpoint") != server.URL+"/auth/token" {
		t.Errorf("запись входа: %s", dumps(t, record))
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(client.CredentialsPath())
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("права файла входа: %v %v", info.Mode(), err)
		}
	}
	// Повторный вход заменяет запись и отзывает прежний refresh token.
	if _, err := client.Login(context.Background(), LoginOptions{Timeout: 5 * time.Second, OpenBrowser: server.browser(t)}); err != nil {
		t.Fatalf("повторный вход: %v", err)
	}
	if got := client.ReadCredentials().Value("access_token"); got != "access-2" || strings.Join(server.revoked, ",") != "refresh-1" {
		t.Errorf("повторный вход: токен %v, отозваны %v", got, server.revoked)
	}
}

// TestLoginWaitFailures проверяет оба состояния профиля. Пока нет кода
// из браузера, допустимы только поиск адресов и регистрация клиента.
func TestLoginWaitFailures(t *testing.T) {
	server := newAuthServer(t)
	client := testClient(t, server.URL)
	for _, saved := range []bool{false, true} {
		if saved {
			if err := client.WriteCredentials(recordFor(client)); err != nil {
				t.Fatal(err)
			}
		}
		before, err := golden.TreeDigest(client.StateDir)
		if err != nil {
			t.Fatal(err)
		}
		check := func(step string, record *toolrt.Dict) {
			t.Helper()
			if after, err := golden.TreeDigest(client.StateDir); err != nil || after != before || record != nil {
				t.Fatalf("%s: изменилась запись входа или выдан результат, ошибка чтения %v", step, err)
			}
			server.mu.Lock()
			defer server.mu.Unlock()
			if !slices.Equal(server.requests, []string{
				"GET /.well-known/oauth-protected-resource/mcp/plugin",
				"GET /.well-known/oauth-authorization-server/auth",
				"GET /auth/.well-known/oauth-authorization-server",
				"POST /auth/register",
			}) {
				t.Fatalf("%s: запросы %v", step, server.requests)
			}
			server.requests = nil
		}
		const timeout = 50 * time.Millisecond
		var lines []string
		var announced time.Time
		report := func(line string) { lines = append(lines, line); announced = time.Now() }
		record, err := client.Login(t.Context(), LoginOptions{Timeout: timeout, Report: report})
		if !IsAuthRequired(err) || IsCancelled(err) || time.Since(announced) < timeout {
			t.Fatalf("таймаут входа: %T %v", err, err)
		}
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "AUTHORIZE_URL "+server.URL+"/auth/authorize?") || lines[1] != "BROWSER_NOT_OPENED" {
			t.Fatalf("вход без браузера: %q", lines)
		}
		if err.Error() != textLoginTimeout(Title) || !strings.Contains(err.Error(), Title) {
			t.Fatalf("объяснение таймаута: %v", err)
		}
		check("таймаут", record)

		ctx, cancel := context.WithCancel(t.Context())
		opened := func(string) error { cancel(); return nil }
		record, err = client.Login(ctx, LoginOptions{Timeout: 5 * time.Second, OpenBrowser: opened})
		cancel()
		if _, ok := err.(*cancelledError); !ok || !errors.Is(err, context.Canceled) || !IsCancelled(err) {
			t.Fatalf("отмена входа: %T %v", err, err)
		}
		check("отмена", record)
	}
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	client.LoginPorts = []int{busy.Addr().(*net.TCPAddr).Port}
	if _, err := client.Login(context.Background(), LoginOptions{Timeout: time.Second}); !IsNotSent(err) {
		t.Errorf("занятые порты: %v", err)
	}
}

// В отладочную запись и эталоны попадают сами названия. Выбор исхода
// при отмене и отказе HTTP проверяется отдельно по типу и последствиям.
func TestDebugErrorTypeNames(t *testing.T) {
	if name := ErrorTypeName(&cancelledError{cause: context.Canceled}); name != "отменено" {
		t.Errorf("название отмены: %q", name)
	}
	if name := ErrorTypeName(toolrt.New(toolrt.OSError, "")); name != "ошибка ввода-вывода" {
		t.Errorf("название ошибки ввода-вывода: %q", name)
	}
}

func TestParallelRefreshOnce(t *testing.T) {
	server := newAuthServer(t)
	client := testClient(t, server.URL)
	record := toolrt.NewDict()
	record.Set("client_id", "songframe-test")
	record.Set("token_endpoint", server.URL+"/auth/token")
	record.Set("access_token", "stale")
	record.Set("refresh_token", "refresh-0")
	record.Set("expires_at", toolrt.NewInt(1))
	if err := client.WriteCredentials(record); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	failures := make(chan error, 4)
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			fresh, err := client.Refresh(context.Background(), "stale")
			if err == nil && fresh.Value("access_token") != "access-1" {
				err = errors.New("получен не обновлённый токен")
			}
			failures <- err
		}()
	}
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Error(err)
		}
	}
	if server.refreshes != 1 {
		t.Errorf("обновлений токена: %d, ожидалось 1", server.refreshes)
	}
}

// Повторный запуск открывает оба входа, обновляет каждый токен на своём ресурсе.
// Неподтверждённый повторный вход и выход на стороне сервиса не затрагивают соседа.
func TestRegionalLogin(t *testing.T) {
	global, cn := newAuthServer(t), newAuthServer(t)
	dir := t.TempDir()
	old := &Client{StateDir: dir, BaseURL: global.URL, LoginPorts: []int{0}}
	if err := old.WriteCredentials(recordFor(old)); err != nil {
		t.Fatal(err)
	}
	mainland := &Client{StateDir: dir, BaseURL: cn.URL, Mainland: true, LoginPorts: []int{0}}
	login := func(c *Client, s *authServer) error {
		_, err := c.Login(t.Context(), LoginOptions{Timeout: 3 * time.Second, OpenBrowser: s.browser(t)})
		return err
	}
	if err := login(mainland, cn); err != nil {
		t.Fatal(err)
	}
	old = &Client{StateDir: dir, BaseURL: global.URL, LoginPorts: []int{0}}
	mainland = &Client{StateDir: dir, BaseURL: cn.URL, Mainland: true}
	if old.CredentialsPath() == mainland.CredentialsPath() || len(global.revoked)+len(cn.revoked) != 0 {
		t.Fatal("чужой вход заменён")
	}
	for _, c := range []*Client{old, mainland} {
		if _, err := c.Refresh(t.Context(), c.ReadCredentials().Value("access_token")); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(global.resources, []string{global.URL + "/mcp"}) || !slices.Equal(cn.resources, []string{cn.URL + "/mcp/plugin", cn.URL + "/mcp/plugin"}) {
		t.Fatal("ошибка ресурса входа или обновления")
	}
	before := old.ReadCredentials()
	global.mu.Lock()
	global.deny = true
	global.mu.Unlock()
	if login(old, global) == nil || !toolrt.Equal(before, old.ReadCredentials()) || len(global.revoked) != 0 {
		t.Fatal("ошибка обмена уничтожила вход")
	}
	if _, err := old.Refresh(t.Context(), before.Value("access_token")); !IsAuthRequired(err) {
		t.Fatal(err)
	}
	if mainland.ReadCredentials().Value("access_token") != "access-2" {
		t.Fatal("потерян вход CN")
	}
	global.mu.Lock()
	global.deny = false
	global.mu.Unlock()
	if err := login(old, global); err != nil {
		t.Fatal(err)
	}
	if old.ReadCredentials().Value("resource") != global.URL+"/mcp/plugin" || len(global.revoked) != 1 || len(cn.revoked) != 0 {
		t.Fatal("неверная замена авторизации Global")
	}
}

// Чужой ресурс или адрес обновления не должен получить секрет при чтении записи другого сервера.
func TestWrongResource(t *testing.T) {
	for _, field := range []string{"resource", "token_endpoint", "revocation_endpoint", "discovery"} {
		t.Run(field, func(t *testing.T) {
			foreign := newAuthServer(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if field != "discovery" || r.URL.Path != "/.well-known/oauth-protected-resource/mcp/plugin" {
					t.Errorf("лишний вызов %s", r.URL.Path)
				}
				fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, foreign.URL+"/mcp/plugin", foreign.URL+"/auth")
			}))
			defer server.Close()
			c := testClient(t, server.URL)
			record := recordFor(c)
			switch field {
			case "discovery":
				if _, err := c.Discover(t.Context()); err == nil {
					t.Fatal("принят чужой ресурс")
				}
			case "revocation_endpoint":
				record.Set(field, foreign.URL+"/auth/revoke")
				if err := c.revoke(t.Context(), record); err != nil {
					t.Fatal(err)
				}
			default:
				record.Set(field, foreign.URL+"/mcp/plugin")
				if err := c.WriteCredentials(record); err != nil {
					t.Fatal(err)
				}
				if _, err := c.Refresh(t.Context(), "access-1"); err == nil {
					t.Fatal("принят чужой адрес")
				}
				if field == "resource" {
					if _, err := c.NewSession(time.Second, nil).Initialize(t.Context()); !IsAuthRequired(err) {
						t.Fatal(err)
					}
				}
			}
			foreign.mu.Lock()
			defer foreign.mu.Unlock()
			if len(foreign.requests) != 0 {
				t.Fatal("запрос к чужому серверу")
			}
		})
	}
}
