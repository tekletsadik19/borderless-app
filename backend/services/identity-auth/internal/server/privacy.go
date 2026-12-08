package server

import (
	"context"
	"crypto/subtle"
	"strings"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// PrivacyShredder is the identity-auth storage operation used by the
// compliance retention coordinator. It is deliberately separate from the
// public identity and staff APIs.
type PrivacyShredder interface {
	ShredPII(ctx context.Context, userID, reason string) error
}

// Privacy implements the internal retention control surface.
type Privacy struct {
	privacyv1.UnimplementedPrivacyServiceServer
	Shredder PrivacyShredder
	Token    string
}

var _ privacyv1.PrivacyServiceServer = (*Privacy)(nil)

// ShredSubject destroys the identity service's PII keys for a user.
func (s *Privacy) ShredSubject(ctx context.Context, req *privacyv1.ShredSubjectRequest) (*privacyv1.ShredSubjectResponse, error) {
	if !authorized(ctx, s.Token) {
		return nil, status.Error(codes.PermissionDenied, "privacy shred authorization required")
	}
	if strings.TrimSpace(req.GetSubjectId()) == "" || strings.TrimSpace(req.GetReason()) == "" {
		return nil, status.Error(codes.InvalidArgument, "subject_id and reason are required")
	}
	if err := s.Shredder.ShredPII(ctx, req.GetSubjectId(), req.GetReason()); err != nil {
		return nil, status.Error(codes.Internal, "identity PII shredding failed")
	}
	return &privacyv1.ShredSubjectResponse{}, nil
}

func authorized(ctx context.Context, want string) bool {
	if want == "" {
		return false
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok || len(md.Get("x-borderless-pii-shred-token")) != 1 {
		return false
	}
	got := md.Get("x-borderless-pii-shred-token")[0]
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
