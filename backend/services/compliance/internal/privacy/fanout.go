package privacy

import (
	"context"
	"fmt"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc/metadata"
)

// RemoteShredder is the retention coordinator's fan-out. Every target is
// idempotent, so a failed run can safely retry the local and remote calls on
// the next pass without weakening the append-only retention record.
type RemoteShredder struct {
	Local   Shredder
	Remotes []RemoteTarget
}

// RemoteTarget identifies one service-local privacy endpoint and its bearer token.
type RemoteTarget struct {
	Client privacyv1.PrivacyServiceClient
	Token  string
}

var _ Shredder = (*RemoteShredder)(nil)

// NewRemoteShredder constructs a retention shredder that destroys the local
// compliance key and then the service-local keys held by other PII owners.
func NewRemoteShredder(local Shredder, remotes ...RemoteTarget) *RemoteShredder {
	return &RemoteShredder{Local: local, Remotes: remotes}
}

// Shred destroys the local key and then each remote service's subject keys.
func (s *RemoteShredder) Shred(ctx context.Context, subjectID, reason string) error {
	if err := s.Local.Shred(ctx, subjectID, reason); err != nil {
		return fmt.Errorf("local compliance PII: %w", err)
	}
	for i, remote := range s.Remotes {
		callCtx := metadata.AppendToOutgoingContext(ctx, "x-borderless-pii-shred-token", remote.Token)
		if _, err := remote.Client.ShredSubject(callCtx, &privacyv1.ShredSubjectRequest{SubjectId: subjectID, Reason: reason}); err != nil {
			return fmt.Errorf("remote PII service %d: %w", i, err)
		}
	}
	return nil
}
