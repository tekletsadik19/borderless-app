// Package server implements backoffice.v1: the staff API. It
// authenticates every call (staffauth), authorises it (rbac, deny by
// default), audits it, and acts only by calling the services that own
// the data.
//
// Audit policy:
//   - Writes (notes, freeze, maker-checker requests and decisions) fail
//     closed: the audit record is written before the change commits or
//     the downstream call is made; if the audit log is unreachable the
//     action does not happen and the caller gets UNAVAILABLE.
//   - Reads of customer data are audited after the read; if that audit
//     write fails the data is still returned (an ops outage must not
//     blind support while a customer is on the phone) and the failure is
//     logged at ERROR with the full record, for the log pipeline to
//     alert on and replay.
//   - Refusals (permission denied) are audited best-effort.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/back-office/internal/approval"
	"github.com/borderless/backend/services/back-office/internal/postgres"
	"github.com/borderless/backend/services/back-office/internal/rbac"
	"github.com/borderless/backend/services/back-office/internal/staffauth"
)

// Store is the back office's own persistence (postgres.Store).
type Store interface {
	CreateRequest(ctx context.Context, r approval.Request, hook postgres.Hook) error
	Decide(ctx context.Context, d approval.Decision, hook postgres.Hook) error
	RecordExecution(ctx context.Context, e approval.Execution) (bool, error)
	WithExecutionLock(ctx context.Context, requestID string, fn func(ctx context.Context) error) error
	Get(ctx context.Context, id string) (approval.State, error)
	List(ctx context.Context, f postgres.Filter, now time.Time) ([]approval.State, error)
	AddNote(ctx context.Context, n postgres.Note, hook postgres.Hook) error
	ListNotes(ctx context.Context, userID string, limit int) ([]postgres.Note, error)
}

// Auditor appends audit records (clients.Audit).
type Auditor interface {
	Record(ctx context.Context, e *auditv1.Entry) error
}

// Server implements backofficev1.BackOfficeServiceServer.
type Server struct {
	backofficev1.UnimplementedBackOfficeServiceServer

	Store          Store
	Audit          Auditor
	Identity       identityadminv1.AccountAdminServiceClient
	Transfers      transfersv1.TransfersServiceClient
	Wallet         walletv1.WalletServiceClient
	Recipients     recipientsv1.RecipientsServiceClient
	Compliance     compliancev1.ComplianceServiceClient
	Reconciliation reconciliationv1.ReconciliationServiceClient

	// ApprovalTTL is how long a maker-checker request waits for a
	// decision before it expires.
	ApprovalTTL time.Duration
	Now         func() time.Time
	Logger      *slog.Logger
}

var _ backofficev1.BackOfficeServiceServer = (*Server)(nil)

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Caller is the authenticated, authorised staff member of a call.
type Caller struct {
	staffauth.Staff
	Roles []rbac.Role
}

type callerKey struct{}

func callerFrom(ctx context.Context) (Caller, error) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	if !ok {
		return Caller{}, status.Error(codes.Unauthenticated, "not authenticated")
	}
	return c, nil
}

// WithCaller is for tests: it stands in for the interceptor.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// Interceptor authenticates the staff member, looks up their roles and
// applies the RPC's rule before the handler runs. Unknown method, no
// rule, no role: denied.
func Interceptor(authn staffauth.Authenticator, dir rbac.Directory, policy rbac.Policy, audit Auditor, logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		staff, err := authn.Authenticate(ctx, md)
		if err != nil {
			logger.Warn("staff authentication failed", "method", info.FullMethod)
			return nil, status.Error(codes.Unauthenticated, "staff authentication required")
		}
		c := Caller{Staff: staff, Roles: dir.Roles(staff.Email)}
		if err := policy.Authorize(info.FullMethod, c.Roles); err != nil {
			e := entry(c, "backoffice.access.denied", "rpc", info.FullMethod, "", auditv1.Outcome_OUTCOME_DENIED, nil)
			if aerr := audit.Record(ctx, e); aerr != nil {
				logger.Error("AUDIT WRITE FAILED: denied access not recorded", "record", e.String(), "error", aerr)
			}
			logger.Warn("staff access denied", "staff", staff.Email, "method", info.FullMethod)
			return nil, status.Error(codes.PermissionDenied, "your roles do not allow this")
		}
		return next(WithCaller(ctx, c), req)
	}
}

// entry builds an audit record of a staff action.
func entry(c Caller, action, targetType, targetID, reason string, outcome auditv1.Outcome, details map[string]string) *auditv1.Entry {
	return &auditv1.Entry{
		RecordId:   uuid.Must(uuid.NewV7()).String(),
		ActorType:  auditv1.ActorType_ACTOR_TYPE_STAFF,
		ActorId:    c.Email,
		Action:     action,
		TargetType: targetType,
		TargetId:   targetID,
		Reason:     reason,
		Outcome:    outcome,
		Details:    details,
	}
}

var errAuditUnavailable = errors.New("audit log unavailable")

// auditFirst writes e before an action happens. If it cannot, the
// action must not happen: the caller gets UNAVAILABLE.
func (s *Server) auditFirst(ctx context.Context, e *auditv1.Entry) error {
	if err := s.Audit.Record(ctx, e); err != nil {
		s.Logger.Error("audit write failed: action refused", "action", e.GetAction(), "target_id", e.GetTargetId(), "error", err)
		return status.Error(codes.Unavailable, "the audit log is unavailable, so nothing was done; try again")
	}
	return nil
}

// auditAfter records what happened after the fact (a read, or the
// outcome of an action whose intent was already audited). A failure
// cannot undo anything: it is logged at ERROR with the whole record.
func (s *Server) auditAfter(ctx context.Context, e *auditv1.Entry) {
	if err := s.Audit.Record(context.WithoutCancel(ctx), e); err != nil {
		s.Logger.Error("AUDIT WRITE FAILED: record lost, replay from this log line", "record", e.String(), "error", err)
	}
}

// writeAudited runs a database write whose audit record is written inside
// its transaction (fail closed). If the record went in but the write then
// failed to commit, a FAILED record follows so the trail does not claim
// an action that never happened.
func (s *Server) writeAudited(ctx context.Context, e *auditv1.Entry, write func(postgres.Hook) error) error {
	audited := false
	err := write(func(ctx context.Context) error {
		if err := s.Audit.Record(ctx, e); err != nil {
			return fmt.Errorf("%w: %v", errAuditUnavailable, err)
		}
		audited = true
		return nil
	})
	if err != nil && audited {
		failed := proto.Clone(e).(*auditv1.Entry)
		failed.RecordId = uuid.Must(uuid.NewV7()).String()
		failed.Outcome = auditv1.Outcome_OUTCOME_FAILED
		s.auditAfter(ctx, failed)
	}
	if errors.Is(err, errAuditUnavailable) {
		s.Logger.Error("audit write failed: action refused", "action", e.GetAction(), "target_id", e.GetTargetId(), "error", err)
		return status.Error(codes.Unavailable, "the audit log is unavailable, so nothing was done; try again")
	}
	return err
}

// asCustomer makes an outgoing call on behalf of a customer: the owning
// services' internal ports take the subject from x-user-id (set only by
// trusted internal callers; their public fronts overwrite it).
func asCustomer(ctx context.Context, userID string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-user-id", userID)
}

// withRequestID tags an outgoing call with the back-office request it
// carries out, for tracing across services.
func withRequestID(ctx context.Context, id string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-request-id", id)
}

// MaxNote bounds a case note.
const MaxNote = 4000

func requireID(name, v string) error {
	if v == "" || len(v) > 128 || strings.ContainsAny(v, " \t\r\n") {
		return status.Errorf(codes.InvalidArgument, "%s is required (up to 128 characters, no spaces)", name)
	}
	return nil
}

func requireText(name, v string, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > maxLen {
		return "", status.Errorf(codes.InvalidArgument, "%s is required (up to %d characters)", name, maxLen)
	}
	return v, nil
}

// downstream maps an owning service's error for the staff caller: its
// own status when it is one the console can act on, UNAVAILABLE
// otherwise.
func downstream(what string, err error) error {
	switch st, _ := status.FromError(err); st.Code() {
	case codes.NotFound, codes.InvalidArgument, codes.FailedPrecondition:
		return status.Errorf(st.Code(), "%s: %s", what, st.Message())
	default:
		return status.Errorf(codes.Unavailable, "%s: %s", what, st.Message())
	}
}

// WhoAmI implements backofficev1.BackOfficeServiceServer.
func (s *Server) WhoAmI(ctx context.Context, _ *backofficev1.WhoAmIRequest) (*backofficev1.WhoAmIResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	out := &backofficev1.WhoAmIResponse{Email: c.Email}
	for _, r := range c.Roles {
		out.Roles = append(out.Roles, roleToProto[r])
	}
	return out, nil
}

var roleToProto = map[rbac.Role]backofficev1.Role{
	rbac.Support:    backofficev1.Role_ROLE_SUPPORT,
	rbac.Compliance: backofficev1.Role_ROLE_COMPLIANCE,
	rbac.Finance:    backofficev1.Role_ROLE_FINANCE,
	rbac.Admin:      backofficev1.Role_ROLE_ADMIN,
}
