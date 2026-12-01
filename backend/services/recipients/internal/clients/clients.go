// Package clients adapts other services' gRPC APIs to the interfaces the
// recipients domain needs.
package clients

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

// Names resolves account holders through partner-adapters, the only
// service that talks to payout partners.
type Names struct {
	Client partneradaptersv1.PartnerAdaptersServiceClient
}

var _ recipients.NameChecker = Names{}

// ResolveName implements recipients.NameChecker. The rail's value is the
// partner ID partner-adapters knows.
func (n Names) ResolveName(ctx context.Context, rail recipients.Rail, ref, bankCode string) (string, bool, error) {
	res, err := n.Client.ResolveAccountName(ctx, &partneradaptersv1.ResolveAccountNameRequest{
		PartnerId: string(rail), AccountReference: ref, BankCode: bankCode,
	})
	if err != nil {
		switch status.Code(err) {
		case codes.Unavailable, codes.DeadlineExceeded:
			return "", false, recipients.ErrLookupUnavailable
		}
		return "", false, err
	}
	return res.GetResolvedName(), res.GetFound(), nil
}
