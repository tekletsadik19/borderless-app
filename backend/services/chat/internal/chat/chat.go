// Package chat is Chat Pay: threads between family members, messages with
// receipts, money requests that become transfers in one tap, and scanned media.
package chat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Limits.
const (
	MaxMembers      = 10
	MaxText         = 2000
	MaxPurpose      = 100
	MaxRequestEUR   = 1_000_000 // EUR 10,000.00 in cents; the limits engine still decides at transfer time
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Kind of message.
type Kind string

// The message kinds.
const (
	Text         Kind = "TEXT"
	TransferCard Kind = "TRANSFER_CARD"
	MoneyRequest Kind = "MONEY_REQUEST"
	BillPhoto    Kind = "BILL_PHOTO"
	VoiceNote    Kind = "VOICE_NOTE"
)

// RequestStatus of a money request.
type RequestStatus string

// The request statuses.
const (
	Pending  RequestStatus = "PENDING"
	Approved RequestStatus = "APPROVED"
	Declined RequestStatus = "DECLINED"
)

// Errors.
var (
	ErrInvalid        = errors.New("chat: invalid request")
	ErrNotFound       = errors.New("chat: not found") // also: not a member, so existence is not revealed
	ErrAlreadyDecided = errors.New("chat: request already decided")
	ErrKeyReused      = errors.New("chat: idempotency key was used for a different message")
)

// Refused is a business refusal from the transfer step (funds, limits, recipient).
type Refused struct{ Reason string }

func (e Refused) Error() string { return "refused: " + e.Reason }

// Thread is a conversation.
type Thread struct {
	ID        string
	Members   []string
	LastSeq   int64
	ReadSeq   int64 // the caller's
	CreatedAt time.Time
}

// Message is one thing said in a thread.
type Message struct {
	ID, ThreadID, SenderID, Key string
	Seq                         int64
	Kind                        Kind
	Body                        string
	AmountMinor                 int64
	Currency, Purpose           string
	Status                      RequestStatus
	DeclineReason               string
	TransferID, DecidedBy       string
	MediaID, Filename           string
	CreatedAt                   time.Time
}

// Media is a stored, scanned file.
type Media struct {
	ID, ThreadID, UploaderID string
	Kind                     Kind
	ContentType, SHA256      string
	Data                     []byte
}

// Store persists chat.
type Store interface {
	// CreateThread stores a thread with its members; a direct thread with the
	// same pairKey returns the existing one with created=false.
	CreateThread(ctx context.Context, id string, members []string, pairKey string) (Thread, bool, error)
	// Thread returns the thread if user is a member (ErrNotFound otherwise).
	Thread(ctx context.Context, user, id string) (Thread, error)
	Threads(ctx context.Context, user string) ([]Thread, error)
	// AddMessage allocates the next seq and stores m, once per (thread, sender, key).
	AddMessage(ctx context.Context, m Message) (stored Message, created bool, err error)
	Messages(ctx context.Context, thread string, afterSeq int64, limit int) ([]Message, error)
	Message(ctx context.Context, id string) (Message, error)
	ReadSeqs(ctx context.Context, thread string) (map[string]int64, error)
	MarkRead(ctx context.Context, thread, user string, upTo int64) error
	// Decide moves a request from one status to another, once, recording who
	// decided. It returns false if the request was no longer at from.
	Decide(ctx context.Context, id string, from, to RequestStatus, by, reason string) (bool, error)
	// SetTransfer records the transfer on an approved request.
	SetTransfer(ctx context.Context, id, transferID string) error
	SaveMedia(ctx context.Context, m Media) error
	GetMedia(ctx context.Context, id string) (Media, error)
}

// Transfers creates the transfer for an approved request, as the approver.
type Transfers interface {
	// Send must be idempotent on key. It returns Refused for a final no.
	Send(ctx context.Context, approver, recipientID string, amountEUR int64, purpose, key string) (transferID string, err error)
}

// Scanner checks an upload for malware and rejects what is not an allowed file.
type Scanner interface {
	Scan(ctx context.Context, contentType string, data []byte) (ok bool, reason string, err error)
}

// Publisher delivers a stored message to members who are online. Best effort:
// a client that misses it catches up with ListMessages.
type Publisher interface {
	Publish(ctx context.Context, recipients []string, m Message) error
}

// Service is Chat Pay.
type Service struct {
	Store     Store
	Transfers Transfers
	Scanner   Scanner
	Publisher Publisher // optional
	Logger    *slog.Logger
}

// CreateThread opens a conversation with the given people.
func (s *Service) CreateThread(ctx context.Context, caller string, others []string) (Thread, error) {
	seen := map[string]bool{caller: true}
	members := []string{caller}
	for _, o := range others {
		o = strings.TrimSpace(o)
		if o == "" {
			return Thread{}, fmt.Errorf("%w: empty member id", ErrInvalid)
		}
		if !seen[o] {
			seen[o] = true
			members = append(members, o)
		}
	}
	if len(members) < 2 || len(members) > MaxMembers {
		return Thread{}, fmt.Errorf("%w: a thread needs 2 to %d people", ErrInvalid, MaxMembers)
	}
	pair := ""
	if len(members) == 2 {
		sorted := append([]string(nil), members...)
		sort.Strings(sorted)
		pair = sorted[0] + "|" + sorted[1]
	}
	t, _, err := s.Store.CreateThread(ctx, uuid.NewString(), members, pair)
	return t, err
}

func trimText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxText {
		return "", fmt.Errorf("%w: text must be 1 to %d characters", ErrInvalid, MaxText)
	}
	return text, nil
}

// add stores a message from a member and tells the others.
func (s *Service) add(ctx context.Context, m Message) (Message, error) {
	t, err := s.Store.Thread(ctx, m.SenderID, m.ThreadID)
	if err != nil {
		return Message{}, err
	}
	m.ID = uuid.NewString()
	stored, created, err := s.Store.AddMessage(ctx, m)
	if err != nil {
		return Message{}, err
	}
	if !created {
		if stored.Kind != m.Kind || stored.Body != m.Body || stored.AmountMinor != m.AmountMinor || stored.MediaID != m.MediaID {
			return Message{}, ErrKeyReused
		}
		return stored, nil
	}
	if s.Publisher != nil {
		var to []string
		for _, u := range t.Members {
			if u != m.SenderID {
				to = append(to, u)
			}
		}
		if err := s.Publisher.Publish(ctx, to, stored); err != nil {
			s.Logger.Warn("live delivery failed; clients will catch up", "thread", m.ThreadID, "seq", stored.Seq, "error", err)
		}
	}
	return stored, nil
}

// Send adds a text message.
func (s *Service) Send(ctx context.Context, caller, thread, key, text string) (Message, error) {
	text, err := trimText(text)
	if err != nil || key == "" {
		return Message{}, fmt.Errorf("%w: text and idempotency_key are required", ErrInvalid)
	}
	return s.add(ctx, Message{ThreadID: thread, SenderID: caller, Key: key, Kind: Text, Body: text})
}

// Messages returns what a member has not seen.
func (s *Service) Messages(ctx context.Context, caller, thread string, after int64, limit int) ([]Message, map[string]int64, error) {
	if _, err := s.Store.Thread(ctx, caller, thread); err != nil {
		return nil, nil, err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	ms, err := s.Store.Messages(ctx, thread, after, limit)
	if err != nil {
		return nil, nil, err
	}
	rs, err := s.Store.ReadSeqs(ctx, thread)
	if err != nil {
		return nil, nil, err
	}
	delete(rs, caller)
	return ms, rs, nil
}

// MarkRead records the caller's read position.
func (s *Service) MarkRead(ctx context.Context, caller, thread string, upTo int64) error {
	if _, err := s.Store.Thread(ctx, caller, thread); err != nil {
		return err
	}
	if upTo < 0 {
		return ErrInvalid
	}
	return s.Store.MarkRead(ctx, thread, caller, upTo)
}

// RequestMoney asks the thread for money.
func (s *Service) RequestMoney(ctx context.Context, caller, thread, key string, amountEUR int64, currency, purpose string) (Message, error) {
	purpose = strings.TrimSpace(purpose)
	if key == "" || currency != "EUR" || amountEUR <= 0 || amountEUR > MaxRequestEUR || utf8.RuneCountInString(purpose) > MaxPurpose {
		return Message{}, fmt.Errorf("%w: a positive EUR amount within limits, a key and a short purpose are required", ErrInvalid)
	}
	return s.add(ctx, Message{ThreadID: thread, SenderID: caller, Key: key, Kind: MoneyRequest, AmountMinor: amountEUR, Currency: "EUR", Purpose: purpose, Status: Pending})
}

// Respond approves or declines a money request. Approving creates the
// transfer, once, and puts a transfer card in the thread.
func (s *Service) Respond(ctx context.Context, caller, messageID string, approve bool, recipientID, declineReason string) (Message, error) {
	if _, err := uuid.Parse(messageID); err != nil {
		return Message{}, ErrNotFound
	}
	m, err := s.Store.Message(ctx, messageID)
	if err != nil {
		return Message{}, err
	}
	if _, err := s.Store.Thread(ctx, caller, m.ThreadID); err != nil {
		return Message{}, err
	}
	if m.Kind != MoneyRequest || m.SenderID == caller {
		return Message{}, fmt.Errorf("%w: only someone else's money request can be answered", ErrInvalid)
	}
	switch {
	case m.Status == Declined && !approve, m.Status == Approved && approve && m.TransferID != "":
		return m, nil // a retry of the same answer
	case m.Status == Approved && approve && m.DecidedBy == caller:
		// We reserved the approval and died before finishing: carry on below.
	case m.Status != Pending:
		return Message{}, ErrAlreadyDecided
	}
	if !approve {
		reason := strings.TrimSpace(declineReason)
		if utf8.RuneCountInString(reason) > MaxPurpose {
			return Message{}, ErrInvalid
		}
		if ok, err := s.Store.Decide(ctx, m.ID, Pending, Declined, caller, reason); err != nil {
			return Message{}, err
		} else if !ok {
			return Message{}, ErrAlreadyDecided
		}
		return s.Store.Message(ctx, m.ID)
	}
	if strings.TrimSpace(recipientID) == "" {
		return Message{}, fmt.Errorf("%w: recipient_id is required to approve", ErrInvalid)
	}
	// Reserve the decision BEFORE any money moves, so a concurrent decline or a
	// second approver cannot leave a sent transfer on a request that says
	// otherwise. Pending -> Approved is one compare-and-set.
	if m.Status == Pending {
		if ok, err := s.Store.Decide(ctx, m.ID, Pending, Approved, caller, ""); err != nil {
			return Message{}, err
		} else if !ok {
			return Message{}, ErrAlreadyDecided
		}
	}
	// The transfer is keyed by the request, so a retry can never send twice.
	tid, err := s.Transfers.Send(ctx, caller, recipientID, m.AmountMinor, m.Purpose, "chatreq:"+m.ID)
	if err != nil {
		var refused Refused
		if errors.As(err, &refused) {
			// Nothing was sent: give the request back so it can be answered again.
			if _, rerr := s.Store.Decide(ctx, m.ID, Approved, Pending, "", ""); rerr != nil {
				s.Logger.Error("could not reopen a refused request", "request", m.ID, "error", rerr)
			}
		}
		// Any other error leaves it Approved-by-caller; the same person's retry finishes it.
		return Message{}, err
	}
	if err := s.Store.SetTransfer(ctx, m.ID, tid); err != nil {
		return Message{}, err
	}
	if _, err := s.add(ctx, Message{ThreadID: m.ThreadID, SenderID: caller, Key: "card:" + m.ID, Kind: TransferCard, TransferID: tid}); err != nil {
		s.Logger.Warn("transfer card not posted", "request", m.ID, "error", err)
	}
	return s.Store.Message(ctx, m.ID)
}

// MaxMediaBytes is the largest upload.
const MaxMediaBytes = 5 << 20

// Upload scans and stores a file and posts it to the thread.
func (s *Service) Upload(ctx context.Context, caller, thread, key string, kind Kind, contentType, filename string, data []byte) (Message, error) {
	if (kind != BillPhoto && kind != VoiceNote) || key == "" || len(data) == 0 || len(data) > MaxMediaBytes {
		return Message{}, fmt.Errorf("%w: a kind, key and a file of up to %d MiB are required", ErrInvalid, MaxMediaBytes>>20)
	}
	if _, err := s.Store.Thread(ctx, caller, thread); err != nil {
		return Message{}, err
	}
	ok, reason, err := s.Scanner.Scan(ctx, contentType, data)
	if err != nil {
		return Message{}, err
	}
	if !ok {
		s.Logger.Warn("upload rejected", "thread", thread, "reason", reason)
		return Message{}, fmt.Errorf("%w: file rejected", ErrInvalid)
	}
	filename = strings.TrimSpace(filename)
	if utf8.RuneCountInString(filename) > 120 {
		filename = string([]rune(filename)[:120])
	}
	media := Media{ID: uuid.NewString(), ThreadID: thread, UploaderID: caller, Kind: kind, ContentType: contentType, SHA256: sha(data), Data: data}
	if err := s.Store.SaveMedia(ctx, media); err != nil {
		return Message{}, err
	}
	return s.add(ctx, Message{ThreadID: thread, SenderID: caller, Key: key, Kind: kind, MediaID: media.ID, Filename: filename, Body: media.SHA256})
}

// Media returns a file to a member of its thread.
func (s *Service) Media(ctx context.Context, caller, id string) (Media, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Media{}, ErrNotFound
	}
	m, err := s.Store.GetMedia(ctx, id)
	if err != nil {
		return Media{}, err
	}
	if _, err := s.Store.Thread(ctx, caller, m.ThreadID); err != nil {
		return Media{}, err
	}
	return m, nil
}
