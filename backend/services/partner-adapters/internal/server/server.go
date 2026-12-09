// Package server implements partneradaptersv1.PartnerAdaptersServiceServer,
// wiring the adapter registry, simulated adapters, and the transaction
// record store together. This is the only place that decides which
// adapter implementation handles a given (capability, partner_id) —
// callers only ever see the resulting Money/status/simulated flag.
package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	tfrv1 "github.com/borderless/backend/gen/go/tfr/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

// Server implements partneradaptersv1.PartnerAdaptersServiceServer.
//
// Phase 2 scope (GitHub issue #9): every capability resolves to its
// simulated implementation regardless of the registry's configured
// mode — LIVE_SANDBOX/LIVE_PROD adapters don't exist yet. Mode
// resolution already runs on every call (see the Registry.Mode calls
// in InitiatePayIn/InitiatePayout below) so wiring in a real adapter
// later is a change to what those calls branch into, not to this
// type's exported surface.
type Server struct {
	partneradaptersv1.UnimplementedPartnerAdaptersServiceServer

	Registry      *registry.Registry
	RegistryStore registry.Store
	Transactions  *postgres.TransactionsStore

	// Yield is the yield-partner adapter. It is long-lived, not built
	// per call like the pay-in/payout adapters, because the simulated
	// implementation holds partner balances in memory. Yield moves are
	// not persisted yet: the savings service's ledger is the record.
	Yield adapters.YieldAdapter

	// Names looks up payout account holders before the first send.
	Names adapters.AccountNameResolver

	// Statements fetches partners' daily payout statements (reconciliation).
	Statements adapters.PayoutStatementSource

	// KycRecords keeps KYC vendor applicants, uploads and submissions.
	KycRecords KycRecords
	// KycSimulated returns the simulated KYC vendor for a partner ID.
	KycSimulated func(partnerID string) adapters.IdentityVerificationPort
	// KycLive is the real KYC vendor (Sumsub) for LIVE_SANDBOX/LIVE_PROD;
	// nil when no credentials are configured, which keeps every KYC
	// partner simulated.
	KycLive LiveKycVendor
}

// New returns a Server wired to the given registry and stores. kycLive may
// be nil.
func New(reg *registry.Registry, store registry.Store, transactions *postgres.TransactionsStore, kyc *postgres.KycStore, kycLive LiveKycVendor) *Server {
	s := &Server{Registry: reg, RegistryStore: store, Transactions: transactions, Yield: simulated.NewYieldAdapter(store), Names: simulated.NewNameResolver(store),
		Statements: &simulated.StatementSource{Registry: store, Payouts: transactions}, KycRecords: kyc, KycLive: kycLive}
	s.KycSimulated = func(partnerID string) adapters.IdentityVerificationPort {
		return simulated.NewKycAdapter(partnerID, store, kyc)
	}
	return s
}

var _ partneradaptersv1.PartnerAdaptersServiceServer = (*Server)(nil)

// InitiatePayIn resolves the requested partner's pay-in adapter (today,
// always the simulated one), calls it, and persists the result.
func (s *Server) InitiatePayIn(ctx context.Context, req *partneradaptersv1.InitiatePayInRequest) (*partneradaptersv1.InitiatePayInResponse, error) {
	if req.GetIdempotencyKey() == "" || req.GetPartnerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key and partner_id are required")
	}

	// Mode is resolved even though every mode maps to the same
	// simulated adapter today — see the Server type doc.
	if err := s.simulatedOnly(ctx, registry.CapabilityPayIn, req.GetPartnerId()); err != nil {
		return nil, err
	}

	adapter := simulated.NewPayInAdapter(s.RegistryStore)
	result, callErr := adapter.InitiatePayIn(ctx, adapters.PayInRequest{
		IdempotencyKey: req.GetIdempotencyKey(),
		TransferID:     req.GetTransferId(),
		PartnerID:      req.GetPartnerId(),
		Amount:         toDomainMoney(req.GetAmount()),
	})
	if callErr != nil && result.PayInID == "" {
		// Context cancellation or a registry failure — not a business
		// outcome to persist, just propagate it.
		return nil, status.Errorf(codes.Internal, "initiate pay-in: %v", callErr)
	}

	rec, err := s.Transactions.InsertPayIn(ctx, postgres.PayInRecord{
		ID:               uuid.NewString(),
		IdempotencyKey:   req.GetIdempotencyKey(),
		PartnerID:        req.GetPartnerId(),
		TransferID:       req.GetTransferId(),
		AmountMinorUnits: req.GetAmount().GetMinorUnits(),
		Currency:         req.GetAmount().GetCurrencyCode(),
		Status:           string(result.Status),
		Simulated:        result.Simulated,
		FailureReason:    failureReason(callErr),
	})
	if err != nil {
		if errors.Is(err, postgres.ErrIdempotencyConflict) {
			return nil, status.Error(codes.InvalidArgument, "idempotency_key was reused with different pay-in parameters")
		}
		return nil, status.Errorf(codes.Internal, "persist pay-in: %v", err)
	}

	return &partneradaptersv1.InitiatePayInResponse{
		PayInId:       rec.ID,
		Status:        toProtoPayInStatus(rec.Status),
		Simulated:     rec.Simulated,
		FailureReason: rec.FailureReason,
	}, nil
}

// GetPayInStatus reads back a previously persisted pay-in record — it
// never re-calls the adapter, since InitiatePayIn already resolved a
// terminal status synchronously.
func (s *Server) GetPayInStatus(ctx context.Context, req *partneradaptersv1.GetPayInStatusRequest) (*partneradaptersv1.GetPayInStatusResponse, error) {
	rec, err := s.Transactions.GetPayIn(ctx, req.GetPayInId())
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "pay-in %s not found", req.GetPayInId())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get pay-in: %v", err)
	}

	return &partneradaptersv1.GetPayInStatusResponse{
		PayInId:       rec.ID,
		Status:        toProtoPayInStatus(rec.Status),
		Simulated:     rec.Simulated,
		FailureReason: rec.FailureReason,
	}, nil
}

// InitiatePayout resolves the requested partner's payout adapter
// (today, always the simulated one), calls it, and persists the result.
func (s *Server) InitiatePayout(ctx context.Context, req *partneradaptersv1.InitiatePayoutRequest) (*partneradaptersv1.InitiatePayoutResponse, error) {
	if req.GetIdempotencyKey() == "" || req.GetPartnerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key and partner_id are required")
	}

	if err := s.simulatedOnly(ctx, registry.CapabilityPayout, req.GetPartnerId()); err != nil {
		return nil, err
	}

	adapter := simulated.NewPayoutAdapter(s.RegistryStore)
	result, callErr := adapter.InitiatePayout(ctx, adapters.PayoutRequest{
		IdempotencyKey: req.GetIdempotencyKey(),
		TransferID:     req.GetTransferId(),
		PartnerID:      req.GetPartnerId(),
		RecipientRef:   req.GetRecipientRef(),
		Amount:         toDomainMoney(req.GetAmount()),
		Travel:         travelInfo(req.GetTravel()),
		Band:           travelBand(req.GetTravel()),
	})
	if callErr != nil && result.PayoutID == "" {
		return nil, status.Errorf(codes.Internal, "initiate payout: %v", callErr)
	}

	rec, err := s.Transactions.InsertPayout(ctx, postgres.PayoutRecord{
		ID:               uuid.NewString(),
		IdempotencyKey:   req.GetIdempotencyKey(),
		PartnerID:        req.GetPartnerId(),
		TransferID:       req.GetTransferId(),
		RecipientRef:     req.GetRecipientRef(),
		AmountMinorUnits: req.GetAmount().GetMinorUnits(),
		Currency:         req.GetAmount().GetCurrencyCode(),
		Status:           string(result.Status),
		Simulated:        result.Simulated,
		FailureReason:    failureReason(callErr),
	})
	if err != nil {
		if errors.Is(err, postgres.ErrIdempotencyConflict) {
			return nil, status.Error(codes.InvalidArgument, "idempotency_key was reused with different payout parameters")
		}
		return nil, status.Errorf(codes.Internal, "persist payout: %v", err)
	}

	return &partneradaptersv1.InitiatePayoutResponse{
		PayoutId:      rec.ID,
		Status:        toProtoPayoutStatus(rec.Status),
		Simulated:     rec.Simulated,
		FailureReason: rec.FailureReason,
		FailureCode:   failureCode(rec.FailureReason),
	}, nil
}

// travelInfo maps the request's TravelInformation; nil when absent.
func travelInfo(t *tfrv1.TravelInformation) *tfr.Info {
	if t == nil {
		return nil
	}
	return &tfr.Info{
		PayerName: t.GetPayerName(), PayerCustomerID: t.GetPayerCustomerId(), PayerAccount: t.GetPayerAccount(),
		PayerDateOfBirth: t.GetPayerDateOfBirth(), PayerCountry: t.GetPayerCountry(), PayerIdentityVerified: t.GetPayerIdentityVerified(),
		PayeeName: t.GetPayeeName(), PayeeAccount: t.GetPayeeAccount(),
	}
}

func travelBand(t *tfrv1.TravelInformation) tfr.Band {
	switch t.GetBand() {
	case tfrv1.Band_BAND_BELOW_THRESHOLD:
		return tfr.BandBelowThreshold
	case tfrv1.Band_BAND_AT_OR_ABOVE_THRESHOLD:
		return tfr.BandAtOrAboveThreshold
	}
	return 0
}

// failureCode is the actionable code for a stored failure reason.
func failureCode(reason string) string {
	if reason == adapters.FailureMissingInformation {
		return adapters.FailureMissingInformation
	}
	return ""
}

// GetPayoutStatus reads back a previously persisted payout record.
func (s *Server) GetPayoutStatus(ctx context.Context, req *partneradaptersv1.GetPayoutStatusRequest) (*partneradaptersv1.GetPayoutStatusResponse, error) {
	rec, err := s.Transactions.GetPayout(ctx, req.GetPayoutId())
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "payout %s not found", req.GetPayoutId())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get payout: %v", err)
	}

	return &partneradaptersv1.GetPayoutStatusResponse{
		PayoutId:      rec.ID,
		Status:        toProtoPayoutStatus(rec.Status),
		Simulated:     rec.Simulated,
		FailureReason: rec.FailureReason,
	}, nil
}

// modeStatus maps a Registry.Mode error to a gRPC status. A partner that
// would be simulated where simulation is disallowed (production) is
// FAILED_PRECONDITION: it needs a LIVE_PROD registry row, never a
// fall-through to the simulator.
func modeStatus(err error) error {
	if errors.Is(err, registry.ErrSimulationNotAllowed) {
		return status.Errorf(codes.FailedPrecondition, "partner not live: %v (PARTNER_SIMULATION_ALLOWED=false: it needs a LIVE_PROD registry row)", err)
	}
	return status.Errorf(codes.Internal, "resolve mode: %v", err)
}

// simulatedOnly guards a capability whose only adapter today is the
// simulator (pay-in, payout, yield, name lookup, statements). It resolves
// the mode on every call; where simulation is disallowed it refuses both a
// SIMULATED partner (via the registry) and a LIVE one, since no live adapter
// exists to serve it and the simulator must not stand in.
func (s *Server) simulatedOnly(ctx context.Context, capability, partnerID string) error {
	mode, err := s.Registry.Mode(ctx, capability, partnerID)
	if err != nil {
		return modeStatus(err)
	}
	if mode != adapters.ModeSimulated && !s.Registry.SimulationAllowed() {
		return status.Errorf(codes.FailedPrecondition, "%s/%s is %s but no live adapter exists for it yet; refusing to simulate", capability, partnerID, mode)
	}
	return nil
}

func toDomainMoney(m *commonv1.Money) adapters.Money {
	return adapters.Money{AmountMinorUnits: m.GetMinorUnits(), Currency: m.GetCurrencyCode()}
}

func failureReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, simulated.ErrMissingInformation):
		return adapters.FailureMissingInformation
	case errors.Is(err, simulated.ErrPartnerUnreachable):
		return "PARTNER_UNREACHABLE"
	case errors.Is(err, simulated.ErrDeclined):
		return "DECLINED"
	default:
		return fmt.Sprintf("UNKNOWN: %v", err)
	}
}

func toProtoPayInStatus(s string) partneradaptersv1.PayInStatus {
	switch s {
	case string(adapters.PayInStatusPending):
		return partneradaptersv1.PayInStatus_PAY_IN_STATUS_PENDING
	case string(adapters.PayInStatusSettled):
		return partneradaptersv1.PayInStatus_PAY_IN_STATUS_SETTLED
	case string(adapters.PayInStatusFailed):
		return partneradaptersv1.PayInStatus_PAY_IN_STATUS_FAILED
	default:
		return partneradaptersv1.PayInStatus_PAY_IN_STATUS_UNSPECIFIED
	}
}

func toProtoPayoutStatus(s string) partneradaptersv1.PayoutStatus {
	switch s {
	case string(adapters.PayoutStatusPending):
		return partneradaptersv1.PayoutStatus_PAYOUT_STATUS_PENDING
	case string(adapters.PayoutStatusPaid):
		return partneradaptersv1.PayoutStatus_PAYOUT_STATUS_PAID
	case string(adapters.PayoutStatusFailed):
		return partneradaptersv1.PayoutStatus_PAYOUT_STATUS_FAILED
	default:
		return partneradaptersv1.PayoutStatus_PAYOUT_STATUS_UNSPECIFIED
	}
}
