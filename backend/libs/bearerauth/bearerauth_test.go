package server

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type fakeIntrospector struct {
	uid    string
	active bool
	err    error
	saw    string
}

func (f *fakeIntrospector) Introspect(_ context.Context, token string) (string, bool, error) {
	f.saw = token
	return f.uid, f.active, f.err
}

// run sends headers through the interceptor and returns the x-user-id the
// handler saw (or "") and the error.
func run(t *testing.T, in Introspector, headers map[string]string) (string, error) {
	t.Helper()
	md := metadata.MD{}
	for k, v := range headers {
		md.Set(k, v)
	}
	ctx := metadata.NewIncomingContext(context.Background(), md)
	var seen string
	_, err := BearerInterceptor(in)(ctx, nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, _ any) (any, error) {
		got, _ := metadata.FromIncomingContext(ctx)
		if v := got.Get("x-user-id"); len(v) > 0 {
			seen = v[0]
		}
		return nil, nil
	})
	return seen, err
}

func TestBearerInterceptor_SetsUserFromToken(t *testing.T) {
	in := &fakeIntrospector{uid: "user-1", active: true}
	uid, err := run(t, in, map[string]string{"authorization": "Bearer tok"})
	if err != nil || uid != "user-1" || in.saw != "tok" {
		t.Fatalf("uid=%q saw=%q err=%v", uid, in.saw, err)
	}
}

func TestBearerInterceptor_IgnoresClientSuppliedUserID(t *testing.T) {
	in := &fakeIntrospector{uid: "real-user", active: true}
	uid, err := run(t, in, map[string]string{"authorization": "Bearer tok", "x-user-id": "someone-else"})
	if err != nil || uid != "real-user" {
		t.Fatalf("spoofed header must be replaced: uid=%q err=%v", uid, err)
	}
}

func TestBearerInterceptor_RejectsWithoutValidToken(t *testing.T) {
	cases := map[string]struct {
		in      *fakeIntrospector
		headers map[string]string
		code    codes.Code
	}{
		"no token, spoofed user": {&fakeIntrospector{uid: "u", active: true}, map[string]string{"x-user-id": "u"}, codes.Unauthenticated},
		"inactive token":         {&fakeIntrospector{active: false}, map[string]string{"authorization": "Bearer t"}, codes.Unauthenticated},
		"active but no user":     {&fakeIntrospector{active: true}, map[string]string{"authorization": "Bearer t"}, codes.Unauthenticated},
		"identity down":          {&fakeIntrospector{err: errors.New("boom")}, map[string]string{"authorization": "Bearer t"}, codes.Unavailable},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			uid, err := run(t, c.in, c.headers)
			if status.Code(err) != c.code || uid != "" {
				t.Fatalf("code=%v uid=%q err=%v, want %v", status.Code(err), uid, err, c.code)
			}
		})
	}
}
