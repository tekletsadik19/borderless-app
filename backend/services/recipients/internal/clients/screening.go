package clients

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	screeningv1 "github.com/borderless/backend/gen/go/screening/v1"
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

// Screening screens new recipients through compliance's ScreeningService.
type Screening struct {
	Client screeningv1.ScreeningServiceClient
}

var _ recipients.Screener = Screening{}

// ScreenBeneficiary implements recipients.Screener. Anything but a clear
// answer from compliance is never treated as clear: an unexpected
// outcome is a hit, and a failed call is unavailable.
func (s Screening) ScreenBeneficiary(ctx context.Context, ownerUserID, recipientID, name string) (recipients.ScreeningOutcome, error) {
	res, err := s.Client.ScreenBeneficiary(ctx, &screeningv1.ScreenBeneficiaryRequest{
		RecipientId: recipientID, OwnerUserId: ownerUserID, FullName: name,
	})
	if err != nil {
		if status.Code(err) == codes.InvalidArgument {
			return recipients.ScreeningHit, fmt.Errorf("%w: %v", recipients.ErrInvalid, err)
		}
		return recipients.ScreeningHit, fmt.Errorf("%w: %v", recipients.ErrScreeningUnavailable, err)
	}
	switch res.GetDecision().GetOutcome() {
	case screeningv1.ScreeningOutcome_SCREENING_OUTCOME_CLEAR:
		return recipients.ScreeningClear, nil
	case screeningv1.ScreeningOutcome_SCREENING_OUTCOME_POTENTIAL_MATCH:
		return recipients.ScreeningReview, nil
	default:
		return recipients.ScreeningHit, nil
	}
}
