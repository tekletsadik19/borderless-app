package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/compliance/internal/screening"
)

// ScreeningStore is the Postgres implementation of screening.Store.
type ScreeningStore struct {
	pool  *pgxpool.Pool
	vault *piivault.Vault
}

// NewScreeningStore returns a ScreeningStore backed by the pool.
func NewScreeningStore(pool *pgxpool.Pool) *ScreeningStore {
	return &ScreeningStore{pool: pool}
}

// NewSecureScreeningStore returns the production store. Screening PII is
// sealed with the compliance subject key, so the existing privacy shredder
// erases it without rewriting append-only screening evidence.
func NewSecureScreeningStore(pool *pgxpool.Pool, vault *piivault.Vault) (*ScreeningStore, error) {
	if vault == nil {
		return nil, errors.New("postgres: screening piivault is required")
	}
	return &ScreeningStore{pool: pool, vault: vault}, nil
}

var _ screening.Store = (*ScreeningStore)(nil)

// severityRank orders outcomes so a HIT never joins a POTENTIAL_MATCH case.
func severityRank(o screening.Outcome) int {
	switch o {
	case screening.OutcomeHit:
		return 2
	case screening.OutcomePotentialMatch:
		return 1
	default:
		return 0
	}
}

// SaveScreening implements screening.Store. It runs in one transaction
// under a per-subject advisory lock, so two screenings of one subject
// (onboarding racing the daily run, say) cannot both open a case.
func (s *ScreeningStore) SaveScreening(ctx context.Context, sc screening.Screening) (screening.Screening, error) {
	if s.vault == nil {
		return screening.Screening{}, errors.New("postgres: screening piivault is not configured")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		subj := sc.Subject
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('screening:' || $1 || ':' || $2))`, string(subj.Kind), subj.ID); err != nil {
			return err
		}

		if sc.Trigger == screening.TriggerDaily {
			var done bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM screenings WHERE trigger = 'DAILY' AND kind = $1 AND subject_id = $2 AND run_date = $3)
			`, string(subj.Kind), subj.ID, sc.RunDate).Scan(&done); err != nil {
				return err
			}
			if done {
				return screening.ErrAlreadyScreened
			}
		}

		subjectRow, err := s.currentSubjectRow(ctx, tx, subj, sc.ScreenedAt)
		if err != nil {
			return err
		}

		if sc.Outcome.Blocking() {
			if err := s.attachCase(ctx, tx, &sc); err != nil {
				return err
			}
		}

		matches, err := json.Marshal(nonNil(sc.Matches))
		if err != nil {
			return err
		}
		var runDate *time.Time
		if sc.Trigger == screening.TriggerDaily {
			runDate = &sc.RunDate
		}
		var caseID *string
		if sc.CaseID != "" {
			caseID = &sc.CaseID
		}
		names, err := json.Marshal(nonNilNames(sc.Names))
		if err != nil {
			return err
		}
		namesCiphertext, err := s.vault.Seal(ctx, subj.OwnerUserID, "screening.names", names)
		if err != nil {
			return err
		}
		matchesCiphertext, err := s.vault.Seal(ctx, subj.OwnerUserID, "screening.matches", matches)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
		INSERT INTO screenings (id, subject_row_id, kind, subject_id, owner_user_id, trigger, run_date,
			provider, dataset, list_version, list_updated_at, outcome, top_score,
			hit_threshold, review_threshold, case_id, case_opened, suppressed, audit_record_id, screened_at,
			screened_names_ciphertext, matches_ciphertext)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
		`, sc.ID, subjectRow, string(subj.Kind), subj.ID, subj.OwnerUserID, string(sc.Trigger), runDate,
			sc.List.Provider, sc.Dataset, sc.List.Version, sc.List.UpdatedAt, string(sc.Outcome), sc.TopScore,
			sc.Thresholds.Hit, sc.Thresholds.Review, caseID, sc.CaseOpened, sc.Suppressed, sc.AuditRecordID, sc.ScreenedAt, namesCiphertext, matchesCiphertext)
		return err
	})
	if errors.Is(err, screening.ErrAlreadyScreened) {
		return screening.Screening{}, err
	}
	if err != nil {
		return screening.Screening{}, fmt.Errorf("postgres: save screening: %w", err)
	}
	return sc, nil
}

// currentSubjectRow returns the subject's current details row, inserting
// a new one if the details differ from the latest.
func (s *ScreeningStore) currentSubjectRow(ctx context.Context, tx pgx.Tx, subj screening.Subject, at time.Time) (string, error) {
	var (
		id, owner                                  string
		nameCipher, birthCipher, nationalityCipher []byte
	)
	err := tx.QueryRow(ctx, `
		SELECT id, owner_user_id, full_name_ciphertext, birth_date_ciphertext, nationality_ciphertext FROM screening_subjects
		WHERE kind = $1 AND subject_id = $2 ORDER BY created_at DESC, id DESC LIMIT 1
	`, string(subj.Kind), subj.ID).Scan(&id, &owner, &nameCipher, &birthCipher, &nationalityCipher)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err == nil {
		namePlain, e := s.vault.Open(ctx, owner, "screening.full_name", nameCipher)
		if e != nil {
			return "", e
		}
		birthPlain, e := s.vault.Open(ctx, owner, "screening.birth_date", birthCipher)
		if e != nil {
			return "", e
		}
		natPlain, e := s.vault.Open(ctx, owner, "screening.nationality", nationalityCipher)
		if e != nil {
			return "", e
		}
		if owner == subj.OwnerUserID && string(namePlain) == subj.FullName && string(natPlain) == subj.Nationality && string(birthPlain) == subj.BirthDate {
			return id, nil
		}
	}
	id = uuid.NewString()
	nameCipher, err = s.vault.Seal(ctx, subj.OwnerUserID, "screening.full_name", []byte(subj.FullName))
	if err != nil {
		return "", err
	}
	birthCipher, err = s.vault.Seal(ctx, subj.OwnerUserID, "screening.birth_date", []byte(subj.BirthDate))
	if err != nil {
		return "", err
	}
	natCipher, err := s.vault.Seal(ctx, subj.OwnerUserID, "screening.nationality", []byte(subj.Nationality))
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO screening_subjects (id, kind, subject_id, owner_user_id, created_at, full_name_ciphertext, birth_date_ciphertext, nationality_ciphertext)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, string(subj.Kind), subj.ID, subj.OwnerUserID, at, nameCipher, birthCipher, natCipher)
	return id, err
}

// attachCase joins the subject's open or confirmed case of at least this
// severity, or opens a new case unless every flagged match was already
// discounted for this subject.
func (s *ScreeningStore) attachCase(ctx context.Context, tx pgx.Tx, sc *screening.Screening) error {
	subj := sc.Subject
	rows, err := tx.Query(ctx, `
		SELECT c.id, c.severity FROM screening_cases c
		LEFT JOIN screening_case_decisions d ON d.case_id = c.id
		WHERE c.kind = $1 AND c.subject_id = $2 AND (d.case_id IS NULL OR d.decision = 'TRUE_MATCH')
		ORDER BY c.opened_at, c.id
	`, string(subj.Kind), subj.ID)
	if err != nil {
		return err
	}
	type existing struct{ id, severity string }
	cases, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (existing, error) {
		var e existing
		return e, r.Scan(&e.id, &e.severity)
	})
	if err != nil {
		return err
	}
	for _, c := range cases {
		if severityRank(screening.Outcome(c.severity)) >= severityRank(sc.Outcome) {
			sc.CaseID = c.id
			return nil
		}
	}

	rows, err = tx.Query(ctx, `
		SELECT s.matches_ciphertext, s.owner_user_id
		FROM screening_cases c
		JOIN screening_case_decisions d ON d.case_id = c.id AND d.decision = 'FALSE_POSITIVE'
		JOIN screenings s ON s.case_id = c.id
		WHERE c.kind = $1 AND c.subject_id = $2
	`, string(subj.Kind), subj.ID)
	if err != nil {
		return err
	}
	discounted := map[string]float64{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var cipher []byte
		var owner string
		if err := r.Scan(&cipher, &owner); err != nil {
			return struct{}{}, err
		}
		plain, err := s.vault.Open(ctx, owner, "screening.matches", cipher)
		if err != nil {
			return struct{}{}, err
		}
		var matches []screening.Match
		if err := json.Unmarshal(plain, &matches); err != nil {
			return struct{}{}, err
		}
		for _, match := range matches {
			if match.Score > discounted[match.EntityID] {
				discounted[match.EntityID] = match.Score
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return err
	}
	if !screening.NeedsCase(sc.Thresholds.Flagged(sc.Matches), discounted) {
		sc.Suppressed = true
		return nil
	}

	sc.CaseID = uuid.NewString()
	sc.CaseOpened = true
	_, err = tx.Exec(ctx, `
		INSERT INTO screening_cases (id, kind, subject_id, owner_user_id, severity, opened_by_screening_id, opened_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, sc.CaseID, string(subj.Kind), subj.ID, subj.OwnerUserID, string(sc.Outcome), sc.ID, sc.ScreenedAt)
	return err
}

func nonNil(m []screening.Match) []screening.Match {
	if m == nil {
		return []screening.Match{}
	}
	return m
}

func nonNilNames(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

// MarkAudited implements screening.Store.
func (s *ScreeningStore) MarkAudited(ctx context.Context, screeningID string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO screening_audits (screening_id, audited_at) VALUES ($1, $2) ON CONFLICT (screening_id) DO NOTHING
	`, screeningID, at)
	if err != nil {
		return fmt.Errorf("postgres: mark audited: %w", err)
	}
	return nil
}

const screeningColumns = `
	sc.id, sc.kind, sc.subject_id, sc.owner_user_id, ss.full_name_ciphertext, ss.birth_date_ciphertext, ss.nationality_ciphertext,
	sc.trigger, sc.run_date, sc.provider, sc.dataset, sc.list_version, sc.list_updated_at, sc.screened_names_ciphertext,
	sc.outcome, sc.top_score, sc.hit_threshold, sc.review_threshold, sc.matches_ciphertext, sc.case_id, sc.case_opened,
	sc.suppressed, sc.audit_record_id, sc.screened_at`

func (s *ScreeningStore) scanScreening(ctx context.Context, r pgx.CollectableRow) (screening.Screening, error) {
	var (
		sc                                                                     screening.Screening
		kind, trig, outc                                                       string
		runDate                                                                *time.Time
		nameCipher, birthCipher, nationalityCipher, namesCipher, matchesCipher []byte
		caseID                                                                 *string
	)
	err := r.Scan(&sc.ID, &kind, &sc.Subject.ID, &sc.Subject.OwnerUserID, &nameCipher, &birthCipher, &nationalityCipher,
		&trig, &runDate, &sc.List.Provider, &sc.Dataset, &sc.List.Version, &sc.List.UpdatedAt, &namesCipher,
		&outc, &sc.TopScore, &sc.Thresholds.Hit, &sc.Thresholds.Review, &matchesCipher, &caseID, &sc.CaseOpened,
		&sc.Suppressed, &sc.AuditRecordID, &sc.ScreenedAt)
	if err != nil {
		return screening.Screening{}, err
	}
	sc.Subject.Kind, sc.Trigger, sc.Outcome = screening.SubjectKind(kind), screening.Trigger(trig), screening.Outcome(outc)
	namePlain, err := s.vault.Open(ctx, sc.Subject.OwnerUserID, "screening.full_name", nameCipher)
	if err != nil {
		return screening.Screening{}, err
	}
	sc.Subject.FullName = string(namePlain)
	if birthPlain, e := s.vault.Open(ctx, sc.Subject.OwnerUserID, "screening.birth_date", birthCipher); e != nil {
		return screening.Screening{}, e
	} else {
		sc.Subject.BirthDate = string(birthPlain)
	}
	if natPlain, e := s.vault.Open(ctx, sc.Subject.OwnerUserID, "screening.nationality", nationalityCipher); e != nil {
		return screening.Screening{}, e
	} else {
		sc.Subject.Nationality = string(natPlain)
	}
	namesPlain, err := s.vault.Open(ctx, sc.Subject.OwnerUserID, "screening.names", namesCipher)
	if err != nil {
		return screening.Screening{}, err
	}
	if err := json.Unmarshal(namesPlain, &sc.Names); err != nil {
		return screening.Screening{}, err
	}
	sc.List.Dataset = sc.Dataset
	if runDate != nil {
		sc.RunDate = *runDate
	}
	if caseID != nil {
		sc.CaseID = *caseID
	}
	matchesPlain, err := s.vault.Open(ctx, sc.Subject.OwnerUserID, "screening.matches", matchesCipher)
	if err != nil {
		return screening.Screening{}, err
	}
	if err := json.Unmarshal(matchesPlain, &sc.Matches); err != nil {
		return screening.Screening{}, err
	}
	return sc, nil
}

// Unaudited implements screening.Store.
func (s *ScreeningStore) Unaudited(ctx context.Context, before time.Time, limit int) ([]screening.Screening, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+screeningColumns+`
		FROM screenings sc JOIN screening_subjects ss ON ss.id = sc.subject_row_id
		JOIN pii_subject_keys pk ON pk.subject_id = sc.owner_user_id AND pk.shredded_at IS NULL
		WHERE sc.screened_at < $1 AND NOT EXISTS (SELECT 1 FROM screening_audits a WHERE a.screening_id = sc.id)
		ORDER BY sc.screened_at, sc.id LIMIT $2
	`, before, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: unaudited: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (screening.Screening, error) { return s.scanScreening(ctx, r) })
	if err != nil {
		return nil, fmt.Errorf("postgres: unaudited: %w", err)
	}
	return out, nil
}

// HasScreening implements screening.Store.
func (s *ScreeningStore) HasScreening(ctx context.Context, ref screening.SubjectRef) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM screenings WHERE kind = $1 AND subject_id = $2)`,
		string(ref.Kind), ref.ID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("postgres: has screening: %w", err)
	}
	return ok, nil
}

const caseColumns = `
	c.id, c.kind, c.subject_id, c.owner_user_id, c.severity, c.opened_at, c.opened_by_screening_id,
	s.matches_ciphertext, s.list_version, COALESCE(d.decision, 'OPEN'), COALESCE(d.decided_by, ''), d.decided_at, COALESCE(d.note, '')`

const caseFrom = `
	FROM screening_cases c
	JOIN screenings s ON s.id = c.opened_by_screening_id
	JOIN pii_subject_keys pk ON pk.subject_id = c.owner_user_id AND pk.shredded_at IS NULL
	LEFT JOIN screening_case_decisions d ON d.case_id = c.id`

func (s *ScreeningStore) scanCase(ctx context.Context, r pgx.CollectableRow) (screening.Case, error) {
	var (
		c                      screening.Case
		kind, severity, status string
		matches                []byte
	)
	if err := r.Scan(&c.ID, &kind, &c.SubjectID, &c.OwnerUserID, &severity, &c.OpenedAt, &c.ScreeningID,
		&matches, &c.ListVersion, &status, &c.DecidedBy, &c.DecidedAt, &c.Note); err != nil {
		return screening.Case{}, err
	}
	c.Kind, c.Severity, c.Status = screening.SubjectKind(kind), screening.Outcome(severity), screening.CaseStatus(status)
	plain, err := s.vault.Open(ctx, c.OwnerUserID, "screening.matches", matches)
	if err != nil {
		return screening.Case{}, err
	}
	if err := json.Unmarshal(plain, &c.Matches); err != nil {
		return screening.Case{}, err
	}
	return c, nil
}

// BlockingCases implements screening.Store.
func (s *ScreeningStore) BlockingCases(ctx context.Context, refs []screening.SubjectRef) ([]screening.Case, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	kinds, ids := make([]string, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		kinds[i], ids[i] = string(r.Kind), r.ID
	}
	rows, err := s.pool.Query(ctx, `SELECT `+caseColumns+caseFrom+`
		WHERE (c.kind, c.subject_id) IN (SELECT * FROM unnest($1::text[], $2::text[]))
		  AND (d.case_id IS NULL OR d.decision = 'TRUE_MATCH')
		ORDER BY c.opened_at, c.id
	`, kinds, ids)
	if err != nil {
		return nil, fmt.Errorf("postgres: blocking cases: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (screening.Case, error) { return s.scanCase(ctx, r) })
	if err != nil {
		return nil, fmt.Errorf("postgres: blocking cases: %w", err)
	}
	return out, nil
}

// ResolveCase implements screening.Store. The decision row's primary key
// makes the first decision win; audit runs before commit, so a decision
// that cannot be audited is never made.
func (s *ScreeningStore) ResolveCase(ctx context.Context, caseID string, status screening.CaseStatus, by, note string, at time.Time, audit func(context.Context, screening.Case) error) (screening.Case, error) {
	if _, err := uuid.Parse(caseID); err != nil {
		return screening.Case{}, screening.ErrCaseNotFound
	}
	var out screening.Case
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM screening_cases WHERE id = $1)`, caseID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return screening.ErrCaseNotFound
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO screening_case_decisions (case_id, decision, decided_by, note, decided_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (case_id) DO NOTHING
		`, caseID, string(status), by, note, at)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return screening.ErrCaseDecided
		}
		rows, err := tx.Query(ctx, `SELECT `+caseColumns+caseFrom+` WHERE c.id = $1`, caseID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (screening.Case, error) { return s.scanCase(ctx, r) })
		if err != nil {
			return err
		}
		return audit(ctx, out)
	})
	if errors.Is(err, screening.ErrCaseNotFound) || errors.Is(err, screening.ErrCaseDecided) || errors.Is(err, screening.ErrAuditUnavailable) {
		return screening.Case{}, err
	}
	if err != nil {
		return screening.Case{}, fmt.Errorf("postgres: resolve case: %w", err)
	}
	return out, nil
}

// ListCases implements screening.Store.
func (s *ScreeningStore) ListCases(ctx context.Context, status screening.CaseStatus, afterID string, limit int) ([]screening.Case, error) {
	var after *string
	if afterID != "" {
		if _, err := uuid.Parse(afterID); err != nil {
			return nil, fmt.Errorf("%w: bad page token", screening.ErrInvalid)
		}
		after = &afterID
	}
	rows, err := s.pool.Query(ctx, `SELECT `+caseColumns+caseFrom+`
		WHERE COALESCE(d.decision, 'OPEN') = $1
		  AND ($2::uuid IS NULL OR (c.opened_at, c.id) > (SELECT opened_at, id FROM screening_cases WHERE id = $2::uuid))
		ORDER BY c.opened_at, c.id LIMIT $3
	`, string(status), after, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list cases: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (screening.Case, error) { return s.scanCase(ctx, r) })
	if err != nil {
		return nil, fmt.Errorf("postgres: list cases: %w", err)
	}
	return out, nil
}

// RecordListVersion implements screening.Store.
func (s *ScreeningStore) RecordListVersion(ctx context.Context, v screening.ListVersion, observedAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sanctions_list_versions (dataset, version, updated_at, provider, observed_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (dataset, version) DO NOTHING
	`, v.Dataset, v.Version, v.UpdatedAt, v.Provider, observedAt)
	if err != nil {
		return fmt.Errorf("postgres: record list version: %w", err)
	}
	return nil
}

// CurrentListVersion implements screening.Store.
func (s *ScreeningStore) CurrentListVersion(ctx context.Context, dataset string) (screening.ListVersion, bool, error) {
	v := screening.ListVersion{Dataset: dataset}
	err := s.pool.QueryRow(ctx, `
		SELECT version, updated_at, provider FROM sanctions_list_versions
		WHERE dataset = $1 ORDER BY observed_at DESC, updated_at DESC LIMIT 1
	`, dataset).Scan(&v.Version, &v.UpdatedAt, &v.Provider)
	if errors.Is(err, pgx.ErrNoRows) {
		return screening.ListVersion{}, false, nil
	}
	if err != nil {
		return screening.ListVersion{}, false, fmt.Errorf("postgres: current list version: %w", err)
	}
	return v, true, nil
}

// DueForRescreen implements screening.Store.
func (s *ScreeningStore) DueForRescreen(ctx context.Context, day time.Time, limit int) ([]screening.Subject, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, subject_id, owner_user_id, full_name_ciphertext, birth_date_ciphertext, nationality_ciphertext
		FROM (
			SELECT DISTINCT ON (ss.kind, ss.subject_id) ss.kind, ss.subject_id, ss.owner_user_id, ss.full_name_ciphertext, ss.birth_date_ciphertext, ss.nationality_ciphertext
			FROM screening_subjects ss JOIN pii_subject_keys pk ON pk.subject_id = ss.owner_user_id AND pk.shredded_at IS NULL
			ORDER BY ss.kind, ss.subject_id, ss.created_at DESC, ss.id DESC
		) latest
		WHERE NOT EXISTS (
			SELECT 1 FROM screenings d
			WHERE d.trigger = 'DAILY' AND d.kind = latest.kind AND d.subject_id = latest.subject_id AND d.run_date = $1
		)
		ORDER BY kind, subject_id LIMIT $2
	`, day, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: due for rescreen: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (screening.Subject, error) {
		var (
			subj                               screening.Subject
			kind                               string
			nameCipher, birthCipher, natCipher []byte
		)
		if err := r.Scan(&kind, &subj.ID, &subj.OwnerUserID, &nameCipher, &birthCipher, &natCipher); err != nil {
			return screening.Subject{}, err
		}
		name, err := s.vault.Open(ctx, subj.OwnerUserID, "screening.full_name", nameCipher)
		if err != nil {
			return screening.Subject{}, err
		}
		birth, err := s.vault.Open(ctx, subj.OwnerUserID, "screening.birth_date", birthCipher)
		if err != nil {
			return screening.Subject{}, err
		}
		nat, err := s.vault.Open(ctx, subj.OwnerUserID, "screening.nationality", natCipher)
		if err != nil {
			return screening.Subject{}, err
		}
		subj.Kind, subj.FullName, subj.BirthDate, subj.Nationality = screening.SubjectKind(kind), string(name), string(birth), string(nat)
		return subj, nil
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: due for rescreen: %w", err)
	}
	return out, nil
}

// Locker implements screening.Locker with a session advisory lock.
type Locker struct {
	Pool *pgxpool.Pool
}

var _ screening.Locker = Locker{}

// TryLock implements screening.Locker.
func (l Locker) TryLock(ctx context.Context, key string) (func(), bool, error) {
	conn, err := l.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext($1))`, key).Scan(&got); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !got {
		conn.Release()
		return nil, false, nil
	}
	return func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext($1))`, key)
		conn.Release()
	}, true, nil
}
