package mobilefront

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type auth map[string]string

func (a auth) Introspect(_ context.Context, token string) (string, bool, error) {
	u, ok := a[token]
	return u, ok, nil
}

var desc = grpc.ServiceDesc{ServiceName: "test.v1.Echo", Methods: []grpc.MethodDesc{{
	MethodName: "Who",
	Handler: func(_ any, ctx context.Context, _ func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
		call := func(ctx context.Context, _ any) (any, error) {
			md, _ := metadata.FromIncomingContext(ctx)
			return nil, errUser(md.Get("x-user-id"))
		}
		_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/test.v1.Echo/Who"}, call)
		return nil, err
	},
}}}

type errUser []string

func (e errUser) Error() string { return strings.Join(e, ",") }

func TestFront_HealthzNeedsNoTokenButMethodsDo(t *testing.T) {
	srv := ServerWith(":0", "test", auth{"good": "amira"}, &desc, struct{}{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	hreq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+"/healthz", nil)
	r, err := http.DefaultClient.Do(hreq)
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("healthz: %v %v", r, err)
	}
	_ = r.Body.Close()
	post := func(token, spoof string) int {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL+"/test.v1.Echo/Who", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/proto")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if spoof != "" {
			req.Header.Set("x-user-id", spoof)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		b, _ := io.ReadAll(r.Body)
		if token == "good" && spoof != "" && strings.Contains(string(b), spoof) {
			t.Fatalf("a client-supplied x-user-id got through: %s", b)
		}
		return r.StatusCode
	}
	if c := post("", ""); c != http.StatusUnauthorized {
		t.Fatalf("no token: %d", c)
	}
	if c := post("bad", ""); c != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", c)
	}
	post("good", "mallory") // asserts the spoofed id never reaches the handler
}
