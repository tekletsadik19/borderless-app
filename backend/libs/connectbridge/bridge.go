// Package connectbridge serves a gRPC service over the Connect unary
// protocol (https://connectrpc.com/docs/protocol), which is what the
// generated Swift and Kotlin clients speak. The service implementation
// and its interceptor are the very ones the gRPC server uses, so auth,
// validation and error mapping exist exactly once.
//
// Only unary RPCs with Content-Type application/proto are supported;
// identity.v1 has nothing else. Anything outside that is refused with a
// proper Connect error instead of being half-handled.
package connectbridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	maxBody     = 1 << 20 // 1 MiB default (see MaxBodyBytes): most messages are tiny; refuse anything bigger.
	contentType = "application/proto"
	maxTimeout  = 30 * time.Second
)

// Option changes a Handler's defaults.
type Option func(*handler)

// MaxBodyBytes raises (or lowers) the request size limit from its 1 MiB
// default, for a service whose requests carry more, such as an
// identity-document photo.
func MaxBodyBytes(n int64) Option {
	return func(h *handler) { h.maxBody = n }
}

// Handler returns an http.Handler for every unary method of desc.
// interceptor may be nil.
func Handler(desc *grpc.ServiceDesc, impl any, interceptor grpc.UnaryServerInterceptor, logger *slog.Logger, opts ...Option) http.Handler {
	methods := make(map[string]grpc.MethodDesc, len(desc.Methods))
	for _, m := range desc.Methods {
		methods["/"+desc.ServiceName+"/"+m.MethodName] = m
	}
	h := &handler{methods: methods, impl: impl, interceptor: interceptor, logger: logger, maxBody: maxBody}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

type handler struct {
	methods     map[string]grpc.MethodDesc
	impl        any
	interceptor grpc.UnaryServerInterceptor
	logger      *slog.Logger
	maxBody     int64
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			h.logger.Error("panic in handler", "panic", rec, "path", r.URL.Path)
			writeError(w, status.Error(codes.Internal, "internal error"))
		}
	}()

	m, ok := h.methods[r.URL.Path]
	if !ok {
		writeError(w, status.Error(codes.Unimplemented, "unknown method"))
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, status.Error(codes.Unimplemented, "use POST"))
		return
	}
	if ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0])); ct != contentType {
		writeError(w, status.Error(codes.InvalidArgument, "content type must be "+contentType))
		return
	}
	if enc := r.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		writeError(w, status.Error(codes.Unimplemented, "compression is not supported"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
	if err != nil {
		writeError(w, status.Error(codes.InvalidArgument, "request body too large or unreadable"))
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	out, err := m.Handler(h.impl, ctx, func(msg any) error {
		pm, ok := msg.(proto.Message)
		if !ok {
			return errors.New("not a proto message")
		}
		if err := proto.Unmarshal(body, pm); err != nil {
			return status.Error(codes.InvalidArgument, "malformed request")
		}
		return nil
	}, h.interceptor)
	if err != nil {
		writeError(w, err)
		return
	}
	pm, ok := out.(proto.Message)
	if !ok {
		writeError(w, status.Error(codes.Internal, "internal error"))
		return
	}
	payload, err := proto.Marshal(pm)
	if err != nil {
		writeError(w, status.Error(codes.Internal, "internal error"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(payload)
}

// requestContext carries the HTTP headers as incoming gRPC metadata (the
// interceptor reads "authorization" from there) and applies the client's
// Connect-Timeout-Ms, capped so a client cannot hold a handler open.
func requestContext(r *http.Request) (context.Context, context.CancelFunc) {
	md := metadata.MD{}
	for k, v := range r.Header {
		md[strings.ToLower(k)] = v
	}
	ctx := metadata.NewIncomingContext(r.Context(), md)
	timeout := maxTimeout
	if raw := r.Header.Get("Connect-Timeout-Ms"); raw != "" {
		if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 && time.Duration(ms)*time.Millisecond < timeout {
			timeout = time.Duration(ms) * time.Millisecond
		}
	}
	return context.WithTimeout(ctx, timeout)
}

type wireError struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	st, _ := status.FromError(err)
	if st == nil || st.Code() == codes.OK {
		st = status.New(codes.Unknown, "unknown error")
	}
	code, httpStatus := connectCode(st.Code())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(wireError{Code: code, Message: st.Message()})
}

// connectCode maps a gRPC code to its Connect name and HTTP status,
// per https://connectrpc.com/docs/protocol#error-codes.
func connectCode(c codes.Code) (string, int) {
	switch c {
	case codes.Canceled:
		return "canceled", 499
	case codes.InvalidArgument:
		return "invalid_argument", http.StatusBadRequest
	case codes.DeadlineExceeded:
		return "deadline_exceeded", http.StatusGatewayTimeout
	case codes.NotFound:
		return "not_found", http.StatusNotFound
	case codes.AlreadyExists:
		return "already_exists", http.StatusConflict
	case codes.PermissionDenied:
		return "permission_denied", http.StatusForbidden
	case codes.ResourceExhausted:
		return "resource_exhausted", http.StatusTooManyRequests
	case codes.FailedPrecondition:
		return "failed_precondition", http.StatusBadRequest
	case codes.Aborted:
		return "aborted", http.StatusConflict
	case codes.OutOfRange:
		return "out_of_range", http.StatusBadRequest
	case codes.Unimplemented:
		return "unimplemented", http.StatusNotFound
	case codes.Internal:
		return "internal", http.StatusInternalServerError
	case codes.Unavailable:
		return "unavailable", http.StatusServiceUnavailable
	case codes.DataLoss:
		return "data_loss", http.StatusInternalServerError
	case codes.Unauthenticated:
		return "unauthenticated", http.StatusUnauthorized
	default:
		return "unknown", http.StatusInternalServerError
	}
}
