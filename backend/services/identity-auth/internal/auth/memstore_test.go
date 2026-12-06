package auth

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// memStore is an in-memory Store implementing the same atomicity
// contracts the Postgres store must (single-use spends, guarded
// rotation), so the domain tests exercise real invariants.
type memStore struct {
	mu         sync.Mutex
	otps       map[string]OTPRequest
	preAuths   map[string]*PreAuth // by hex(hash)
	spent      map[string]bool
	users      map[string]User
	failures   map[string]int
	sessions   map[string]Session
	refresh    map[string]RefreshToken // by string(hash)
	rotated    map[string]bool         // by refresh ID
	devices    map[string]Device
	challenges map[string]Challenge
	usedChal   map[string]bool
}

func newMemStore() *memStore {
	return &memStore{
		otps: map[string]OTPRequest{}, preAuths: map[string]*PreAuth{}, spent: map[string]bool{},
		users: map[string]User{}, failures: map[string]int{}, sessions: map[string]Session{},
		refresh: map[string]RefreshToken{}, rotated: map[string]bool{}, devices: map[string]Device{},
		challenges: map[string]Challenge{}, usedChal: map[string]bool{},
	}
}

func (m *memStore) LatestOTPRequest(_ context.Context, identifier string) (OTPRequest, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest OTPRequest
	found := false
	for _, r := range m.otps {
		if r.Identifier == identifier && (!found || r.CreatedAt.After(latest.CreatedAt)) {
			latest, found = r, true
		}
	}
	return latest, found, nil
}

func (m *memStore) CreateOTPRequest(_ context.Context, r OTPRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.otps[r.ID] = r
	return nil
}

func (m *memStore) GetOTPRequest(_ context.Context, id string) (OTPRequest, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.otps[id]
	return r, ok, nil
}

func (m *memStore) RecordOTPFailure(_ context.Context, id string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.otps[id]
	r.Attempts++
	m.otps[id] = r
	return r.Attempts, nil
}

func (m *memStore) ConsumeOTPRequest(_ context.Context, id string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.otps[id]
	if !ok || r.Consumed || now.After(r.ExpiresAt) {
		return false, nil
	}
	r.Consumed = true
	m.otps[id] = r
	return true, nil
}

func (m *memStore) CreatePreAuth(_ context.Context, p PreAuth) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.preAuths[string(p.TokenHash)] = &p
	return nil
}

func (m *memStore) GetPreAuth(_ context.Context, h []byte, now time.Time) (PreAuth, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.preAuths[string(h)]
	if !ok || m.spent[string(h)] || now.After(p.ExpiresAt) {
		return PreAuth{}, false, nil
	}
	return *p, true, nil
}

func (m *memStore) SpendPreAuth(_ context.Context, h []byte, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.preAuths[string(h)]
	if !ok || m.spent[string(h)] || now.After(p.ExpiresAt) {
		return false, nil
	}
	m.spent[string(h)] = true
	return true, nil
}

func (m *memStore) UserByIdentifier(_ context.Context, identifier string) (User, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Identifier == identifier {
			u.PinFailures = m.failures[u.ID]
			return u, true, nil
		}
	}
	return User{}, false, nil
}

func (m *memStore) UserByID(_ context.Context, id string) (User, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	u.PinFailures = m.failures[id]
	return u, ok, nil
}

func (m *memStore) CreateAccount(_ context.Context, a NewAccount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Identifier == a.User.Identifier {
			return errors.New("identifier taken")
		}
	}
	for _, d := range m.devices {
		if string(d.PublicKey) == string(a.Device.PublicKey) {
			return ErrDeviceAlreadyRegistered
		}
	}
	m.users[a.User.ID] = a.User
	m.devices[a.Device.ID] = a.Device
	m.sessions[a.Session.ID] = a.Session
	m.refresh[string(a.Refresh.TokenHash)] = a.Refresh
	return nil
}

func (m *memStore) DeviceKeyInUse(_ context.Context, publicKey []byte) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if string(d.PublicKey) == string(publicKey) {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) RecordPinFailure(_ context.Context, userID string, max int, lockFor time.Duration, now time.Time) (*time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures[userID]++
	if m.failures[userID] < max {
		return nil, nil
	}
	until := now.Add(lockFor)
	u := m.users[userID]
	u.LockedUntil = &until
	m.users[userID] = u
	m.failures[userID] = 0
	return &until, nil
}

func (m *memStore) ResetPinFailures(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures[userID] = 0
	u := m.users[userID]
	u.LockedUntil = nil
	m.users[userID] = u
	return nil
}

func (m *memStore) ResetPin(_ context.Context, userID, pinHash string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	u.PinHash = pinHash
	u.LockedUntil = nil
	m.users[userID] = u
	m.failures[userID] = 0
	for id, sess := range m.sessions {
		if sess.UserID == userID && sess.RevokedAt == nil {
			sess.RevokedAt = &now
			m.sessions[id] = sess
		}
	}
	return nil
}

func (m *memStore) UpdatePinHash(_ context.Context, userID, pinHash, keepSessionID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	u.PinHash = pinHash
	u.LockedUntil = nil
	m.users[userID] = u
	m.failures[userID] = 0
	for id, sess := range m.sessions {
		if sess.UserID == userID && id != keepSessionID && sess.RevokedAt == nil {
			sess.RevokedAt = &now
			m.sessions[id] = sess
		}
	}
	return nil
}

func (m *memStore) CreateSession(_ context.Context, s Session, first RefreshToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	m.refresh[string(first.TokenHash)] = first
	return nil
}

func (m *memStore) GetSession(_ context.Context, id string) (Session, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok, nil
}

func (m *memStore) RevokeSession(_ context.Context, id string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	s.RevokedAt = &now
	m.sessions[id] = s
	return nil
}

func (m *memStore) GetRefreshToken(_ context.Context, h []byte) (RefreshToken, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.refresh[string(h)]
	return t, ok, nil
}

func (m *memStore) RotateRefreshToken(_ context.Context, oldID string, next RefreshToken, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rotated[oldID] {
		return false, nil
	}
	m.rotated[oldID] = true
	m.refresh[string(next.TokenHash)] = next
	return true, nil
}

func (m *memStore) CreateDevice(_ context.Context, d Device) (Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.ID] = d
	return d, nil
}

func (m *memStore) GetDevice(_ context.Context, id string) (Device, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[id]
	return d, ok, nil
}

func (m *memStore) ListDevices(_ context.Context, userID string) ([]Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Device
	for _, d := range m.devices {
		if d.UserID == userID && d.RevokedAt == nil {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memStore) RevokeDevice(_ context.Context, userID, deviceID string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok || d.UserID != userID || d.RevokedAt != nil {
		return false, nil
	}
	d.RevokedAt = &now
	m.devices[deviceID] = d
	for id, s := range m.sessions {
		if s.DeviceID == deviceID {
			s.RevokedAt = &now
			m.sessions[id] = s
		}
	}
	return true, nil
}

func (m *memStore) TouchDevice(_ context.Context, id string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	d.LastSeenAt = now
	m.devices[id] = d
	return nil
}

func (m *memStore) CreateChallenge(_ context.Context, c Challenge) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.challenges[c.ID] = c
	return nil
}

func (m *memStore) ConsumeChallenge(_ context.Context, id, deviceID string, now time.Time) (Challenge, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.challenges[id]
	if !ok || c.DeviceID != deviceID || m.usedChal[id] || now.After(c.ExpiresAt) {
		return Challenge{}, false, nil
	}
	m.usedChal[id] = true
	return c, true, nil
}

func (m *memStore) FreezeUser(_ context.Context, userID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	u.Status = StatusFrozen
	m.users[userID] = u
	for id, s := range m.sessions {
		if s.UserID == userID {
			s.RevokedAt = &now
			m.sessions[id] = s
		}
	}
	for id, d := range m.devices {
		if d.UserID == userID {
			d.RevokedAt = &now
			m.devices[id] = d
		}
	}
	return nil
}

func (m *memStore) UnfreezeUser(_ context.Context, userID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return false, nil
	}
	u.Status = StatusActive
	m.users[userID] = u
	return true, nil
}
