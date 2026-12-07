// Package server is chat's gRPC surface. The caller is the x-user-id the
// api-gateway sets after verifying the bearer token.
package server

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	chatv1 "github.com/borderless/backend/gen/go/chat/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/chat/internal/chat"
)

// Server implements chatv1.ChatServiceServer.
type Server struct {
	chatv1.UnimplementedChatServiceServer
	Svc *chat.Service
}

func user(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			return strings.TrimSpace(v[0]), nil
		}
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

func mapErr(err error) error {
	var refused chat.Refused
	switch {
	case err == nil:
		return nil
	case errors.Is(err, chat.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, chat.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, chat.ErrAlreadyDecided):
		return status.Error(codes.FailedPrecondition, "this request was already answered")
	case errors.Is(err, chat.ErrKeyReused):
		return status.Error(codes.AlreadyExists, "idempotency key was used for a different message")
	case errors.As(err, &refused):
		return status.Error(codes.FailedPrecondition, refused.Reason)
	}
	return status.Error(codes.Internal, "chat request failed")
}

func threadToProto(t chat.Thread) *chatv1.Thread {
	return &chatv1.Thread{ThreadId: t.ID, MemberIds: t.Members, LastSeq: t.LastSeq, ReadSeq: t.ReadSeq, CreatedAtUnix: t.CreatedAt.Unix()}
}

var kinds = map[chat.Kind]chatv1.MessageKind{
	chat.Text: chatv1.MessageKind_MESSAGE_KIND_TEXT, chat.TransferCard: chatv1.MessageKind_MESSAGE_KIND_TRANSFER_CARD,
	chat.MoneyRequest: chatv1.MessageKind_MESSAGE_KIND_MONEY_REQUEST, chat.BillPhoto: chatv1.MessageKind_MESSAGE_KIND_BILL_PHOTO,
	chat.VoiceNote: chatv1.MessageKind_MESSAGE_KIND_VOICE_NOTE,
}
var statuses = map[chat.RequestStatus]chatv1.RequestStatus{
	chat.Pending: chatv1.RequestStatus_REQUEST_STATUS_PENDING, chat.Approved: chatv1.RequestStatus_REQUEST_STATUS_APPROVED,
	chat.Declined: chatv1.RequestStatus_REQUEST_STATUS_DECLINED,
}

// ToProto converts a stored message (the realtime path uses it too).
func ToProto(m chat.Message) *chatv1.Message {
	out := &chatv1.Message{
		MessageId: m.ID, ThreadId: m.ThreadID, Seq: m.Seq, SenderId: m.SenderID, Kind: kinds[m.Kind], CreatedAtUnix: m.CreatedAt.Unix(),
		RequestStatus: statuses[m.Status], DeclineReason: m.DeclineReason, TransferId: m.TransferID, MediaId: m.MediaID, Filename: m.Filename,
	}
	if m.Kind == chat.Text {
		out.Text = m.Body
	}
	if m.Kind == chat.MoneyRequest {
		out.Amount = &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinor}
		out.Purpose = m.Purpose
	}
	return out
}

// CreateThread implements chatv1.ChatServiceServer.
func (s *Server) CreateThread(ctx context.Context, r *chatv1.CreateThreadRequest) (*chatv1.CreateThreadResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.Svc.CreateThread(ctx, u, r.GetMemberIds())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.CreateThreadResponse{Thread: threadToProto(t)}, nil
}

// ListThreads implements chatv1.ChatServiceServer.
func (s *Server) ListThreads(ctx context.Context, _ *chatv1.ListThreadsRequest) (*chatv1.ListThreadsResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	ts, err := s.Svc.Store.Threads(ctx, u)
	if err != nil {
		return nil, mapErr(err)
	}
	out := &chatv1.ListThreadsResponse{}
	for _, t := range ts {
		out.Threads = append(out.Threads, threadToProto(t))
	}
	return out, nil
}

// SendMessage implements chatv1.ChatServiceServer.
func (s *Server) SendMessage(ctx context.Context, r *chatv1.SendMessageRequest) (*chatv1.SendMessageResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.Svc.Send(ctx, u, r.GetThreadId(), r.GetIdempotencyKey(), r.GetText())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.SendMessageResponse{Message: ToProto(m)}, nil
}

// ListMessages implements chatv1.ChatServiceServer.
func (s *Server) ListMessages(ctx context.Context, r *chatv1.ListMessagesRequest) (*chatv1.ListMessagesResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	ms, reads, err := s.Svc.Messages(ctx, u, r.GetThreadId(), r.GetAfterSeq(), int(r.GetLimit()))
	if err != nil {
		return nil, mapErr(err)
	}
	out := &chatv1.ListMessagesResponse{ReadSeqs: reads}
	for _, m := range ms {
		out.Messages = append(out.Messages, ToProto(m))
	}
	return out, nil
}

// MarkRead implements chatv1.ChatServiceServer.
func (s *Server) MarkRead(ctx context.Context, r *chatv1.MarkReadRequest) (*chatv1.MarkReadResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Svc.MarkRead(ctx, u, r.GetThreadId(), r.GetUpToSeq()); err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.MarkReadResponse{}, nil
}

// RequestMoney implements chatv1.ChatServiceServer.
func (s *Server) RequestMoney(ctx context.Context, r *chatv1.RequestMoneyRequest) (*chatv1.RequestMoneyResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.Svc.RequestMoney(ctx, u, r.GetThreadId(), r.GetIdempotencyKey(), r.GetAmount().GetMinorUnits(), r.GetAmount().GetCurrencyCode(), r.GetPurpose())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.RequestMoneyResponse{Message: ToProto(m)}, nil
}

// RespondMoneyRequest implements chatv1.ChatServiceServer.
func (s *Server) RespondMoneyRequest(ctx context.Context, r *chatv1.RespondMoneyRequestRequest) (*chatv1.RespondMoneyRequestResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.Svc.Respond(ctx, u, r.GetMessageId(), r.GetApprove(), r.GetRecipientId(), r.GetDeclineReason())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.RespondMoneyRequestResponse{Message: ToProto(m)}, nil
}

// UploadMedia implements chatv1.ChatServiceServer.
func (s *Server) UploadMedia(ctx context.Context, r *chatv1.UploadMediaRequest) (*chatv1.UploadMediaResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	kind := chat.BillPhoto
	switch r.GetKind() {
	case chatv1.MediaKind_MEDIA_KIND_BILL_PHOTO:
	case chatv1.MediaKind_MEDIA_KIND_VOICE_NOTE:
		kind = chat.VoiceNote
	default:
		return nil, status.Error(codes.InvalidArgument, "kind is required")
	}
	m, err := s.Svc.Upload(ctx, u, r.GetThreadId(), r.GetIdempotencyKey(), kind, r.GetContentType(), r.GetFilename(), r.GetData())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.UploadMediaResponse{Message: ToProto(m)}, nil
}

// GetMedia implements chatv1.ChatServiceServer.
func (s *Server) GetMedia(ctx context.Context, r *chatv1.GetMediaRequest) (*chatv1.GetMediaResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.Svc.Media(ctx, u, r.GetMediaId())
	if err != nil {
		return nil, mapErr(err)
	}
	return &chatv1.GetMediaResponse{ContentType: m.ContentType, Data: m.Data}, nil
}
