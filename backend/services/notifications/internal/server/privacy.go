package server

import (
	"context"
	"crypto/subtle"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// PIIShredder is the narrow internal boundary used by compliance retention.
type PIIShredder interface {
	ShredPII(context.Context, string, string) error
}

// Privacy implements the internal retention shred endpoint.
type Privacy struct {
	privacyv1.UnimplementedPrivacyServiceServer
	Shredder PIIShredder
	Token    string
}

var _ privacyv1.PrivacyServiceServer = (*Privacy)(nil)

// ShredSubject destroys all notification PII keys for a user.
func (s *Privacy) ShredSubject(ctx context.Context, req *privacyv1.ShredSubjectRequest) (*privacyv1.ShredSubjectResponse, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	provided := ""
	if ok && len(md.Get("x-borderless-pii-shred-token")) == 1 {
		provided = md.Get("x-borderless-pii-shred-token")[0]
	}
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(s.Token)) != 1 {
		return nil, status.Error(codes.PermissionDenied, "invalid privacy token")
	}
	if req.GetSubjectId() == "" || req.GetReason() == "" {
		return nil, status.Error(codes.InvalidArgument, "subject_id and reason are required")
	}
	if err := s.Shredder.ShredPII(ctx, req.GetSubjectId(), req.GetReason()); err != nil {
		return nil, status.Error(codes.Internal, "shred PII")
	}
	return &privacyv1.ShredSubjectResponse{}, nil
}
