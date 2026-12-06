package server

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/back-office/internal/approval"
	"github.com/borderless/backend/services/back-office/internal/postgres"
)

// memStore mirrors postgres.Store's guarantees in memory: a hook error
// rolls the write back, a request is decided once, at most one execution
// succeeds.
type memStore struct {
	mu        sync.Mutex
	requests  map[string]approval.Request
	decisions map[string]approval.Decision
	execs     map[string][]approval.Execution
	notes     []postgres.Note
	locked    map[string]bool
}

func newMemStore() *memStore {
	return &memStore{requests: map[string]approval.Request{}, decisions: map[string]approval.Decision{}, execs: map[string][]approval.Execution{}, locked: map[string]bool{}}
}

func (m *memStore) CreateRequest(ctx context.Context, r approval.Request, hook postgres.Hook) error {
	if err := hook(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[r.ID] = r
	return nil
}

func (m *memStore) Decide(ctx context.Context, d approval.Decision, hook postgres.Hook) error {
	m.mu.Lock()
	if _, ok := m.decisions[d.RequestID]; ok {
		m.mu.Unlock()
		return approval.ErrNotPending
	}
	m.mu.Unlock()
	if err := hook(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.decisions[d.RequestID] = d
	return nil
}

func (m *memStore) RecordExecution(_ context.Context, e approval.Execution) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.Outcome == approval.ExecSucceeded && slices.ContainsFunc(m.execs[e.RequestID], func(x approval.Execution) bool { return x.Outcome == approval.ExecSucceeded }) {
		return false, nil
	}
	m.execs[e.RequestID] = append(m.execs[e.RequestID], e)
	return true, nil
}

func (m *memStore) WithExecutionLock(ctx context.Context, id string, fn func(context.Context) error) error {
	m.mu.Lock()
	if m.locked[id] {
		m.mu.Unlock()
		return postgres.ErrBusy
	}
	m.locked[id] = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.locked, id); m.mu.Unlock() }()
	return fn(ctx)
}

func (m *memStore) Get(_ context.Context, id string) (approval.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.requests[id]
	if !ok {
		return approval.State{}, postgres.ErrNotFound
	}
	st := approval.State{Request: r}
	if d, ok := m.decisions[id]; ok {
		st.Decision = &d
	}
	for _, e := range m.execs[id] {
		e := e
		if e.Outcome == approval.ExecSucceeded {
			st.Succeeded = true
		}
		if !st.Succeeded || e.Outcome == approval.ExecSucceeded {
			st.LastExecution = &e
		}
	}
	return st, nil
}

func (m *memStore) List(ctx context.Context, f postgres.Filter, now time.Time) ([]approval.State, error) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.requests))
	for id := range m.requests {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	var out []approval.State
	for _, id := range ids {
		st, _ := m.Get(ctx, id)
		if (f.Status == "" || st.Status(now) == f.Status) && (f.Kind == "" || st.Kind == f.Kind) {
			out = append(out, st)
		}
	}
	return out, nil
}

func (m *memStore) AddNote(ctx context.Context, n postgres.Note, hook postgres.Hook) error {
	if err := hook(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notes = append(m.notes, n)
	return nil
}

func (m *memStore) ListNotes(_ context.Context, userID string, _ int) ([]postgres.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []postgres.Note
	for _, n := range m.notes {
		if n.UserID == userID {
			out = append(out, n)
		}
	}
	return out, nil
}

type fakeAudit struct {
	mu      sync.Mutex
	entries []*auditv1.Entry
	down    bool
}

func (a *fakeAudit) Record(_ context.Context, e *auditv1.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.down {
		return status.Error(codes.Unavailable, "audit down")
	}
	a.entries = append(a.entries, e)
	return nil
}

func (a *fakeAudit) actions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, e := range a.entries {
		out = append(out, e.GetAction()+":"+e.GetOutcome().String())
	}
	return out
}

func userOf(ctx context.Context) string {
	md, _ := metadata.FromOutgoingContext(ctx)
	if v := md.Get("x-user-id"); len(v) == 1 {
		return v[0]
	}
	return ""
}

type fakeTransfers struct {
	transfersv1.TransfersServiceClient
	mu        sync.Mutex
	status    transfersv1.Status
	refundErr error
	refunds   []string // user:transfer
}

func (f *fakeTransfers) ListStuckTransfers(context.Context, *transfersv1.ListStuckTransfersRequest, ...grpc.CallOption) (*transfersv1.ListStuckTransfersResponse, error) {
	return &transfersv1.ListStuckTransfersResponse{Transfers: []*transfersv1.StuckTransfer{{TransferId: "t1", UserId: "u1", Status: transfersv1.Status_STATUS_PAYOUT_PENDING, StuckForSeconds: 3600, LimitSeconds: 900}}}, nil
}

func (f *fakeTransfers) GetTransfer(ctx context.Context, in *transfersv1.GetTransferRequest, _ ...grpc.CallOption) (*transfersv1.GetTransferResponse, error) {
	if userOf(ctx) != "u1" || in.GetTransferId() != "t1" {
		return nil, status.Error(codes.NotFound, "transfer not found")
	}
	return &transfersv1.GetTransferResponse{Transfer: &transfersv1.Transfer{TransferId: "t1", Status: f.status}}, nil
}

func (f *fakeTransfers) ListTransfers(ctx context.Context, _ *transfersv1.ListTransfersRequest, _ ...grpc.CallOption) (*transfersv1.ListTransfersResponse, error) {
	if userOf(ctx) == "" {
		return nil, status.Error(codes.Unauthenticated, "missing x-user-id")
	}
	return &transfersv1.ListTransfersResponse{Transfers: []*transfersv1.Transfer{{TransferId: "t1"}}}, nil
}

func (f *fakeTransfers) RequestRefund(ctx context.Context, in *transfersv1.RequestRefundRequest, _ ...grpc.CallOption) (*transfersv1.RequestRefundResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refundErr != nil {
		return nil, f.refundErr
	}
	f.refunds = append(f.refunds, userOf(ctx)+":"+in.GetTransferId())
	return &transfersv1.RequestRefundResponse{Transfer: &transfersv1.Transfer{TransferId: in.GetTransferId(), Status: transfersv1.Status_STATUS_REFUNDED}}, nil
}

type fakeIdentity struct {
	identityadminv1.AccountAdminServiceClient
	status    identityadminv1.AccountStatus
	err       error
	freezes   []string
	unfreezes []string
}

func (f *fakeIdentity) GetAccount(_ context.Context, in *identityadminv1.GetAccountRequest, _ ...grpc.CallOption) (*identityadminv1.GetAccountResponse, error) {
	if in.GetUserId() != "u1" {
		return nil, status.Error(codes.NotFound, "account not found")
	}
	return &identityadminv1.GetAccountResponse{UserId: "u1", Identifier: "+491511234567", Status: f.status, ActiveDevices: 1}, nil
}

func (f *fakeIdentity) AdminFreezeAccount(_ context.Context, in *identityadminv1.AdminFreezeAccountRequest, _ ...grpc.CallOption) (*identityadminv1.AdminFreezeAccountResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.freezes = append(f.freezes, in.GetUserId()+":"+in.GetActor())
	return &identityadminv1.AdminFreezeAccountResponse{Status: identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN}, nil
}

func (f *fakeIdentity) AdminUnfreezeAccount(_ context.Context, in *identityadminv1.AdminUnfreezeAccountRequest, _ ...grpc.CallOption) (*identityadminv1.AdminUnfreezeAccountResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.unfreezes = append(f.unfreezes, in.GetUserId()+":"+in.GetRequestId())
	return &identityadminv1.AdminUnfreezeAccountResponse{Status: identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE}, nil
}

type fakeCompliance struct {
	compliancev1.ComplianceServiceClient
	outcome compliancev1.Outcome
	clears  []string
	tier    string   // "" means STANDARD
	tierSet []string // "user:tier:request"
}

func (f *fakeCompliance) GetAccountTier(context.Context, *compliancev1.GetAccountTierRequest, ...grpc.CallOption) (*compliancev1.GetAccountTierResponse, error) {
	if f.tier == "" {
		return &compliancev1.GetAccountTierResponse{Tier: "STANDARD"}, nil
	}
	return &compliancev1.GetAccountTierResponse{Tier: f.tier}, nil
}

func (f *fakeCompliance) SetAccountTier(_ context.Context, in *compliancev1.SetAccountTierRequest, _ ...grpc.CallOption) (*compliancev1.SetAccountTierResponse, error) {
	f.tier = in.GetTier()
	f.tierSet = append(f.tierSet, in.GetUserId()+":"+in.GetTier()+":"+in.GetRequestId())
	return &compliancev1.SetAccountTierResponse{Tier: f.tier}, nil
}

func (f *fakeCompliance) GetHoldStatus(_ context.Context, in *compliancev1.GetHoldStatusRequest, _ ...grpc.CallOption) (*compliancev1.GetHoldStatusResponse, error) {
	return &compliancev1.GetHoldStatusResponse{HoldId: in.GetHoldId(), Outcome: f.outcome}, nil
}

func (f *fakeCompliance) ClearHold(_ context.Context, in *compliancev1.ClearHoldRequest, _ ...grpc.CallOption) (*compliancev1.ClearHoldResponse, error) {
	if f.outcome != compliancev1.Outcome_OUTCOME_HELD {
		return nil, status.Error(codes.FailedPrecondition, "not currently held")
	}
	f.outcome = compliancev1.Outcome_OUTCOME_APPROVED
	f.clears = append(f.clears, in.GetHoldId()+":"+in.GetClearedBy())
	return &compliancev1.ClearHoldResponse{HoldId: in.GetHoldId(), Outcome: f.outcome}, nil
}

func (f *fakeCompliance) ListOpenHolds(_ context.Context, in *compliancev1.ListOpenHoldsRequest, _ ...grpc.CallOption) (*compliancev1.ListOpenHoldsResponse, error) {
	return &compliancev1.ListOpenHoldsResponse{Holds: []*compliancev1.Hold{{HoldId: "h1", UserId: in.GetUserId()}}}, nil
}

type fakeWallet struct {
	walletv1.WalletServiceClient
	err error
}

func (f *fakeWallet) GetBalances(ctx context.Context, _ *walletv1.GetBalancesRequest, _ ...grpc.CallOption) (*walletv1.GetBalancesResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	if userOf(ctx) != "u1" {
		return nil, errors.New("wrong user")
	}
	return &walletv1.GetBalancesResponse{Balances: []*commonv1.Money{{CurrencyCode: "EUR", MinorUnits: 1234}}}, nil
}

type fakeRecipients struct {
	recipientsv1.RecipientsServiceClient
}

func (f *fakeRecipients) ListRecipients(_ context.Context, in *recipientsv1.ListRecipientsRequest, _ ...grpc.CallOption) (*recipientsv1.ListRecipientsResponse, error) {
	if in.GetPage().GetPageToken() == "" {
		return &recipientsv1.ListRecipientsResponse{Recipients: make([]*recipientsv1.Recipient, 2), Page: &commonv1.PageResponse{NextPageToken: "p2"}}, nil
	}
	return &recipientsv1.ListRecipientsResponse{Recipients: make([]*recipientsv1.Recipient, 1)}, nil
}

type fakeRecon struct {
	reconciliationv1.ReconciliationServiceClient
}

func (fakeRecon) ListExceptions(context.Context, *reconciliationv1.ListExceptionsRequest, ...grpc.CallOption) (*reconciliationv1.ListExceptionsResponse, error) {
	return &reconciliationv1.ListExceptionsResponse{Items: []*reconciliationv1.Item{{ItemId: "i1"}}}, nil
}

func (fakeRecon) RunSafeguardingCheck(_ context.Context, in *reconciliationv1.RunSafeguardingCheckRequest, _ ...grpc.CallOption) (*reconciliationv1.RunSafeguardingCheckResponse, error) {
	return &reconciliationv1.RunSafeguardingCheckResponse{Check: &reconciliationv1.SafeguardingCheck{CheckId: "c1", ValueDate: in.GetValueDate(), Outcome: reconciliationv1.SafeguardingOutcome_SAFEGUARDING_OUTCOME_OK}}, nil
}

type world struct {
	srv        *Server
	store      *memStore
	audit      *fakeAudit
	transfers  *fakeTransfers
	identity   *fakeIdentity
	compliance *fakeCompliance
	wallet     *fakeWallet
	clock      time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		store: newMemStore(), audit: &fakeAudit{},
		transfers:  &fakeTransfers{status: transfersv1.Status_STATUS_PAY_IN_SETTLED},
		identity:   &fakeIdentity{status: identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN},
		compliance: &fakeCompliance{outcome: compliancev1.Outcome_OUTCOME_HELD},
		wallet:     &fakeWallet{},
		clock:      time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC),
	}
	w.srv = &Server{
		Store: w.store, Audit: w.audit, Identity: w.identity, Transfers: w.transfers, Wallet: w.wallet,
		Recipients: &fakeRecipients{}, Compliance: w.compliance, Reconciliation: fakeRecon{},
		ApprovalTTL: 24 * time.Hour, Now: func() time.Time { return w.clock }, Logger: slog.New(slog.DiscardHandler),
	}
	return w
}
