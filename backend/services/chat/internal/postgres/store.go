package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/chat/internal/chat"
)

// Store implements chat.Store.
type Store struct{ Pool *pgxpool.Pool }

var _ chat.Store = (*Store)(nil)

func (s *Store) members(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT user_id FROM thread_members WHERE thread_id=$1 ORDER BY user_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateThread implements chat.Store.
func (s *Store) CreateThread(ctx context.Context, id string, members []string, pairKey string) (chat.Thread, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return chat.Thread{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var pk any
	if pairKey != "" {
		pk = pairKey
	}
	tag, err := tx.Exec(ctx, `INSERT INTO threads (id, pair_key) VALUES ($1,$2) ON CONFLICT (pair_key) DO NOTHING`, id, pk)
	if err != nil {
		return chat.Thread{}, false, err
	}
	created := tag.RowsAffected() == 1
	if created {
		for _, m := range members {
			if _, err := tx.Exec(ctx, `INSERT INTO thread_members (thread_id, user_id) VALUES ($1,$2)`, id, m); err != nil {
				return chat.Thread{}, false, err
			}
		}
	} else if err := tx.QueryRow(ctx, `SELECT id FROM threads WHERE pair_key=$1`, pairKey).Scan(&id); err != nil {
		return chat.Thread{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.Thread{}, false, err
	}
	t, err := s.Thread(ctx, members[0], id)
	return t, created, err
}

// Thread implements chat.Store.
func (s *Store) Thread(ctx context.Context, user, id string) (chat.Thread, error) {
	var t chat.Thread
	err := s.Pool.QueryRow(ctx, `SELECT t.id, t.last_seq, m.read_seq, t.created_at FROM threads t
		JOIN thread_members m ON m.thread_id = t.id AND m.user_id = $1 WHERE t.id = $2`, user, id).Scan(&t.ID, &t.LastSeq, &t.ReadSeq, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Thread{}, chat.ErrNotFound
	}
	if err != nil {
		return chat.Thread{}, err
	}
	t.Members, err = s.members(ctx, s.Pool, id)
	return t, err
}

// Threads implements chat.Store.
func (s *Store) Threads(ctx context.Context, user string) ([]chat.Thread, error) {
	rows, err := s.Pool.Query(ctx, `SELECT t.id FROM threads t JOIN thread_members m ON m.thread_id = t.id AND m.user_id = $1
		ORDER BY t.last_seq DESC, t.created_at DESC LIMIT 200`, user)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var out []chat.Thread
	for _, id := range ids {
		t, err := s.Thread(ctx, user, id)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

const msgCols = `id, thread_id, seq, sender_id, kind, body, idempotency_key, amount_minor, currency, purpose, request_status,
	decline_reason, decided_by, transfer_id, COALESCE(media_id::text,''), filename, created_at`

func scanMsg(row pgx.Row) (chat.Message, error) {
	var m chat.Message
	var kind, st string
	err := row.Scan(&m.ID, &m.ThreadID, &m.Seq, &m.SenderID, &kind, &m.Body, &m.Key, &m.AmountMinor, &m.Currency, &m.Purpose, &st,
		&m.DeclineReason, &m.DecidedBy, &m.TransferID, &m.MediaID, &m.Filename, &m.CreatedAt)
	m.Kind, m.Status = chat.Kind(kind), chat.RequestStatus(st)
	return m, err
}

// AddMessage implements chat.Store. The thread row is locked while the seq is
// taken, so seqs are dense and ordered even with concurrent senders.
func (s *Store) AddMessage(ctx context.Context, m chat.Message) (chat.Message, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return chat.Message{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE threads SET last_seq = last_seq + 1 WHERE id=$1 RETURNING last_seq`, m.ThreadID).Scan(&seq); err != nil {
		return chat.Message{}, false, err
	}
	var media any
	if m.MediaID != "" {
		media = m.MediaID
	}
	tag, err := tx.Exec(ctx, `INSERT INTO messages (id, thread_id, seq, sender_id, kind, body, idempotency_key, amount_minor, currency, purpose,
		request_status, transfer_id, media_id, filename) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (thread_id, sender_id, idempotency_key) DO NOTHING`,
		m.ID, m.ThreadID, seq, m.SenderID, string(m.Kind), m.Body, m.Key, m.AmountMinor, m.Currency, m.Purpose, string(m.Status), m.TransferID, media, m.Filename)
	if err != nil {
		return chat.Message{}, false, err
	}
	if tag.RowsAffected() == 0 {
		// A retry: undo the seq we took and return the original.
		_ = tx.Rollback(ctx)
		got, err := scanMsg(s.Pool.QueryRow(ctx, `SELECT `+msgCols+` FROM messages WHERE thread_id=$1 AND sender_id=$2 AND idempotency_key=$3`, m.ThreadID, m.SenderID, m.Key))
		return got, false, err
	}
	got, err := scanMsg(tx.QueryRow(ctx, `SELECT `+msgCols+` FROM messages WHERE id=$1`, m.ID))
	if err != nil {
		return chat.Message{}, false, err
	}
	return got, true, tx.Commit(ctx)
}

// Messages implements chat.Store.
func (s *Store) Messages(ctx context.Context, thread string, after int64, limit int) ([]chat.Message, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+msgCols+` FROM messages WHERE thread_id=$1 AND seq > $2 ORDER BY seq LIMIT $3`, thread, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Message
	for rows.Next() {
		m, err := scanMsg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Message implements chat.Store.
func (s *Store) Message(ctx context.Context, id string) (chat.Message, error) {
	m, err := scanMsg(s.Pool.QueryRow(ctx, `SELECT `+msgCols+` FROM messages WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Message{}, chat.ErrNotFound
	}
	return m, err
}

// ReadSeqs implements chat.Store.
func (s *Store) ReadSeqs(ctx context.Context, thread string) (map[string]int64, error) {
	rows, err := s.Pool.Query(ctx, `SELECT user_id, read_seq FROM thread_members WHERE thread_id=$1`, thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var u string
		var n int64
		if err := rows.Scan(&u, &n); err != nil {
			return nil, err
		}
		out[u] = n
	}
	return out, rows.Err()
}

// MarkRead implements chat.Store: it only moves forward, and never past the last message.
func (s *Store) MarkRead(ctx context.Context, thread, user string, upTo int64) error {
	_, err := s.Pool.Exec(ctx, `UPDATE thread_members SET read_seq = GREATEST(read_seq, LEAST($3, (SELECT last_seq FROM threads WHERE id=$1)))
		WHERE thread_id=$1 AND user_id=$2`, thread, user, upTo)
	return err
}

// Decide implements chat.Store.
func (s *Store) Decide(ctx context.Context, id string, from, to chat.RequestStatus, by, reason string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE messages SET request_status=$3, decided_by=$4, decline_reason=$5 WHERE id=$1 AND kind='MONEY_REQUEST' AND request_status=$2`,
		id, string(from), string(to), by, reason)
	return tag.RowsAffected() == 1, err
}

// SetTransfer implements chat.Store.
func (s *Store) SetTransfer(ctx context.Context, id, transferID string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE messages SET transfer_id=$2 WHERE id=$1 AND request_status='APPROVED'`, id, transferID)
	return err
}

// SaveMedia implements chat.Store.
func (s *Store) SaveMedia(ctx context.Context, m chat.Media) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO media (id, thread_id, uploader_id, kind, content_type, size_bytes, sha256, data) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		m.ID, m.ThreadID, m.UploaderID, string(m.Kind), m.ContentType, len(m.Data), m.SHA256, m.Data)
	return err
}

// GetMedia implements chat.Store.
func (s *Store) GetMedia(ctx context.Context, id string) (chat.Media, error) {
	var m chat.Media
	var kind string
	err := s.Pool.QueryRow(ctx, `SELECT id, thread_id, uploader_id, kind, content_type, sha256, data FROM media WHERE id=$1`, id).
		Scan(&m.ID, &m.ThreadID, &m.UploaderID, &kind, &m.ContentType, &m.SHA256, &m.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Media{}, chat.ErrNotFound
	}
	m.Kind = chat.Kind(kind)
	return m, err
}
