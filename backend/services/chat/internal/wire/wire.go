// Package wire converts chat messages to their API form, shared by the gRPC
// surface and live delivery so both show a client the same thing.
package wire

import (
	"google.golang.org/protobuf/encoding/protojson"

	chatv1 "github.com/borderless/backend/gen/go/chat/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/chat/internal/chat"
)

var kinds = map[chat.Kind]chatv1.MessageKind{
	chat.Text: chatv1.MessageKind_MESSAGE_KIND_TEXT, chat.TransferCard: chatv1.MessageKind_MESSAGE_KIND_TRANSFER_CARD,
	chat.MoneyRequest: chatv1.MessageKind_MESSAGE_KIND_MONEY_REQUEST, chat.BillPhoto: chatv1.MessageKind_MESSAGE_KIND_BILL_PHOTO,
	chat.VoiceNote: chatv1.MessageKind_MESSAGE_KIND_VOICE_NOTE,
}
var statuses = map[chat.RequestStatus]chatv1.RequestStatus{
	chat.Pending: chatv1.RequestStatus_REQUEST_STATUS_PENDING, chat.Approved: chatv1.RequestStatus_REQUEST_STATUS_APPROVED,
	chat.Declined: chatv1.RequestStatus_REQUEST_STATUS_DECLINED,
}

// ToProto converts a stored message for the API and for live delivery.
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

// JSON is the live-delivery payload: the same message a client gets from ListMessages.
func JSON(m chat.Message) ([]byte, error) {
	return protojson.MarshalOptions{UseProtoNames: false, EmitUnpopulated: false}.Marshal(ToProto(m))
}
