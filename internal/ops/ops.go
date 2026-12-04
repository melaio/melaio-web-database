// SPDX-License-Identifier: AGPL-3.0-only

// Package ops keeps melaio-web-db's long data operations: reviewed plans bound to
// one user and a digest, the runs started from them, progress counters,
// masking keys and saved recipes (US-DBS1.4.2).
package ops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/melaio/melaio-web-db/internal/secret"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// Side names one connection and the database and schema a plan works in.
type Side struct {
	Conn     string `json:"conn"`
	Database string `json:"database,omitempty"`
	Schema   string `json:"schema"`
}

// Error is a refusal the client can act on: Code is stable, Message is shown.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Errorf builds an Error.
func Errorf(code, format string, args ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Code returns the code of an Error, or "" for another error.
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// PlanKind is what a reviewed plan is for.
type PlanKind string

const (
	PlanTransfer PlanKind = "transfer"
	PlanSeed     PlanKind = "seed"
	PlanSubset   PlanKind = "subset"
	PlanMask     PlanKind = "mask"
)

// PlanTTL is how long a reviewed plan may be started.
const PlanTTL = 30 * time.Minute

// Plan is one reviewed configuration bound to the user who analyzed it.
type Plan struct {
	ID             string               `json:"planId"`
	Kind           PlanKind             `json:"kind"`
	Digest         string               `json:"digest"`
	ExpiresAt      int64                `json:"expiresAt"`
	Src            Side                 `json:"src"`
	Dst            Side                 `json:"dst,omitempty"`
	RecipeID       string               `json:"recipeId,omitempty"`
	RecipeRevision int64                `json:"recipeRevision,omitempty"`
	Transfer       dbc.DataTransferPlan `json:"transfer,omitempty"`
	Seed           dbc.DataSeedPlan     `json:"seed,omitempty"`
	Subset         dbc.DataSubsetPlan   `json:"subset,omitempty"`
	Mask           dbc.DataMaskPlan     `json:"mask,omitempty"`
}

type planEntry struct {
	plan      Plan
	userID    string
	expiresAt time.Time
}

// State is where a run is.
type State string

const (
	StateQueued            State = "queued"
	StateValidating        State = "validating"
	StateRunning           State = "running"
	StateVerifying         State = "verifying"
	StateSucceeded         State = "succeeded"
	StateSucceededWarnings State = "succeeded_with_warnings"
	StateFailed            State = "failed"
	StateCancelling        State = "cancelling"
	StateCancelled         State = "cancelled"
	StateInterrupted       State = "interrupted"
	StateOutcomeUnknown    State = "outcome_unknown"
)

// Terminal reports whether nothing more happens to a run in this state.
func (s State) Terminal() bool {
	switch s {
	case StateSucceeded, StateSucceededWarnings, StateFailed, StateCancelled, StateInterrupted, StateOutcomeUnknown:
		return true
	}
	return false
}

// WriteOutcome is what a run can prove it committed.
type WriteOutcome string

const (
	WriteNone     WriteOutcome = "none"
	WritePartial  WriteOutcome = "partial"
	WriteComplete WriteOutcome = "complete"
	WriteUnknown  WriteOutcome = "unknown"
)

// Issue is one problem a plan or a run reports.
type Issue struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Side       string `json:"side,omitempty"`
	Scope      string `json:"scope,omitempty"`
	Table      string `json:"table,omitempty"`
	Column     string `json:"column,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Batch      int64  `json:"batch,omitempty"`
	Message    string `json:"message"`
}

// TableProgress counts committed work of one table.
type TableProgress struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Read      int64  `json:"read"`
	Inserted  int64  `json:"inserted"`
	Deleted   int64  `json:"deleted,omitempty"`
	Updated   int64  `json:"updated"`
	Unchanged int64  `json:"unchanged"`
	Skipped   int64  `json:"skipped"`
	Failed    int64  `json:"failed"`
}

// Run is one data operation the backend owns.
type Run struct {
	ID             string                `json:"id"`
	UserID         string                `json:"-"`
	RequestID      string                `json:"requestId,omitempty"`
	Kind           string                `json:"kind"`
	PlanID         string                `json:"planId"`
	Digest         string                `json:"digest"`
	Plan           *dbc.DataTransferPlan `json:"plan,omitempty"`
	SeedPlan       *dbc.DataSeedPlan     `json:"seedPlan,omitempty"`
	RecipeID       string                `json:"recipeId,omitempty"`
	RecipeRevision int64                 `json:"recipeRevision,omitempty"`
	Src            Side                  `json:"src"`
	Dst            Side                  `json:"dst"`
	State          State                 `json:"state"`
	WriteOutcome   WriteOutcome          `json:"writeOutcome"`
	CreatedAt      int64                 `json:"createdAt"`
	StartedAt      int64                 `json:"startedAt,omitempty"`
	EndedAt        int64                 `json:"endedAt,omitempty"`
	ElapsedMs      int64                 `json:"elapsedMs,omitempty"`
	Phase          string                `json:"phase,omitempty"`
	Table          string                `json:"table,omitempty"`
	RowsRead       int64                 `json:"rowsRead"`
	Inserted       int64                 `json:"inserted"`
	Updated        int64                 `json:"updated"`
	Deleted        int64                 `json:"deleted"`
	Unchanged      int64                 `json:"unchanged"`
	Skipped        int64                 `json:"skipped"`
	Failed         int64                 `json:"failed"`
	Copied         int64                 `json:"copied,omitempty"`
	Tables         []TableProgress       `json:"tables"`
	Issues         []Issue               `json:"issues"`
	Error          string                `json:"error,omitempty"`
}

// RunHandle is a live run; its fields change while it executes.
type RunHandle struct {
	mu     sync.Mutex
	run    Run
	cancel context.CancelFunc
}

func cloneRun(r Run) Run {
	out := r
	out.Tables = append([]TableProgress(nil), r.Tables...)
	out.Issues = append([]Issue(nil), r.Issues...)
	return out
}

// Snapshot is the run as it is now.
func (h *RunHandle) Snapshot() Run {
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneRun(h.run)
}

// Update changes the run under its lock and returns the new snapshot.
func (h *RunHandle) Update(fn func(*Run)) Run {
	h.mu.Lock()
	fn(&h.run)
	out := cloneRun(h.run)
	h.mu.Unlock()
	return out
}

// SetCancel gives the run its stop function.
func (h *RunHandle) SetCancel(cancel context.CancelFunc) {
	h.mu.Lock()
	h.cancel = cancel
	h.mu.Unlock()
}

// Cancel asks the run to stop; batches already committed stay.
func (h *RunHandle) Cancel() Run {
	h.mu.Lock()
	if h.run.State.Terminal() {
		out := cloneRun(h.run)
		h.mu.Unlock()
		return out
	}
	if h.run.State != StateCancelling {
		h.run.State = StateCancelling
		h.run.Phase = "cancelling"
	}
	cancel := h.cancel
	out := cloneRun(h.run)
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return out
}

// Service keeps this process's plans, runs, progress counters, keys and recipes.
type Service struct {
	st       *store.Store
	box      *secret.Box
	mu       sync.Mutex
	recipeMu sync.Mutex
	plans    map[string]*planEntry
	runs     map[string]*RunHandle
	requests map[string]string
	progress map[string]*atomic.Int64
}

// New builds an empty service.
func New(st *store.Store, box *secret.Box) *Service {
	return &Service{
		st: st, box: box,
		plans: map[string]*planEntry{}, runs: map[string]*RunHandle{},
		requests: map[string]string{}, progress: map[string]*atomic.Int64{},
	}
}

// NewID is a random id for a plan, a run or a recipe.
func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

// PutPlan stores a reviewed plan for userID and assigns its id and expiry.
func (s *Service) PutPlan(userID string, p Plan) Plan {
	now := time.Now()
	p.ID = NewID()
	p.ExpiresAt = now.Add(PlanTTL).UnixMilli()
	switch p.Kind {
	case PlanTransfer:
		p.Digest = p.Transfer.Digest
	case PlanSeed:
		p.Digest = p.Seed.Digest
	case PlanSubset:
		p.Digest = p.Subset.Digest
	case PlanMask:
		p.Digest = p.Mask.Digest
	}
	s.mu.Lock()
	for id, e := range s.plans {
		if now.After(e.expiresAt) {
			delete(s.plans, id)
		}
	}
	s.plans[p.ID] = &planEntry{plan: p, userID: userID, expiresAt: now.Add(PlanTTL)}
	s.mu.Unlock()
	return p
}

// PlanFor reads a reviewed plan of userID, refusing another user's, an expired
// one and a digest that no longer matches.
func (s *Service) PlanFor(userID string, kind PlanKind, id, digest string) (Plan, error) {
	id, digest = strings.TrimSpace(id), strings.TrimSpace(digest)
	if id == "" {
		return Plan{}, Errorf("PLAN_NOT_FOUND", "a request needs a plan id")
	}
	if digest == "" {
		return Plan{}, Errorf("DIGEST_REQUIRED", "a request needs the reviewed plan's digest")
	}
	s.mu.Lock()
	e := s.plans[id]
	if e == nil {
		s.mu.Unlock()
		return Plan{}, Errorf("PLAN_NOT_FOUND", "the plan is not available; analyze it again")
	}
	if time.Now().After(e.expiresAt) {
		delete(s.plans, id)
		s.mu.Unlock()
		return Plan{}, Errorf("PLAN_EXPIRED", "the plan expired; analyze it again")
	}
	p, owner := e.plan, e.userID
	s.mu.Unlock()
	if owner != userID || p.Kind != kind {
		return Plan{}, Errorf("PLAN_NOT_FOUND", "the plan is not available; analyze it again")
	}
	if digest != p.Digest {
		return Plan{}, Errorf("PLAN_STALE", "the reviewed plan changed; analyze it again")
	}
	return p, nil
}

// StartRun registers a run. The request id makes a retry the same run; a
// different plan with the same id is refused. started is false for a retry.
func (s *Service) StartRun(run Run) (h *RunHandle, started bool, err error) {
	if run.ID == "" {
		run.ID = NewID()
	}
	key := ""
	if strings.TrimSpace(run.RequestID) != "" {
		key = run.UserID + "\x00" + run.RequestID
	}
	s.mu.Lock()
	if key != "" {
		if id := s.requests[key]; id != "" {
			h := s.runs[id]
			if h == nil {
				s.mu.Unlock()
				return nil, false, Errorf("REQUEST_CONFLICT", "the request id belongs to a run that is no longer available")
			}
			snap := h.Snapshot()
			if snap.PlanID != run.PlanID || snap.Digest != run.Digest {
				s.mu.Unlock()
				return nil, false, Errorf("REQUEST_CONFLICT", "the request id was already used for another plan")
			}
			s.mu.Unlock()
			return h, false, nil
		}
	}
	h = &RunHandle{run: run}
	s.pruneRunsLocked()
	s.runs[run.ID] = h
	if key != "" {
		s.requests[key] = run.ID
	}
	s.mu.Unlock()
	return h, true, nil
}

func (s *Service) pruneRunsLocked() {
	if len(s.runs) <= 400 {
		return
	}
	type done struct {
		id, request string
		created     int64
	}
	finished := make([]done, 0, len(s.runs))
	for id, h := range s.runs {
		snap := h.Snapshot()
		if snap.State.Terminal() {
			request := ""
			if snap.RequestID != "" {
				request = snap.UserID + "\x00" + snap.RequestID
			}
			finished = append(finished, done{id: id, request: request, created: snap.CreatedAt})
		}
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].created < finished[j].created })
	for _, d := range finished {
		if len(s.runs) <= 200 {
			break
		}
		delete(s.runs, d.id)
		if d.request != "" && s.requests[d.request] == d.id {
			delete(s.requests, d.request)
		}
	}
}

// LookupRun is a run of userID, or any run for an admin (AC5).
func (s *Service) LookupRun(userID, id string, admin bool) (Run, error) {
	s.mu.Lock()
	h := s.runs[id]
	s.mu.Unlock()
	if h == nil {
		return Run{}, Errorf("OPERATION_NOT_FOUND", "no data operation has the id %s", id)
	}
	snap := h.Snapshot()
	if !admin && snap.UserID != userID {
		return Run{}, Errorf("OPERATION_NOT_FOUND", "no data operation has the id %s", id)
	}
	return snap, nil
}

// CancelRun asks a run of userID, or any run for an admin, to stop.
func (s *Service) CancelRun(userID, id string, admin bool) (Run, error) {
	s.mu.Lock()
	h := s.runs[id]
	s.mu.Unlock()
	if h == nil {
		return Run{}, Errorf("OPERATION_NOT_FOUND", "no data operation has the id %s", id)
	}
	snap := h.Snapshot()
	if !admin && snap.UserID != userID {
		return Run{}, Errorf("OPERATION_NOT_FOUND", "no data operation has the id %s", id)
	}
	return h.Cancel(), nil
}

// ListRuns is the user's runs, newest first; an admin sees every run.
func (s *Service) ListRuns(userID string, admin bool, limit int) []Run {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	s.mu.Lock()
	hs := make([]*RunHandle, 0, len(s.runs))
	for _, h := range s.runs {
		hs = append(hs, h)
	}
	s.mu.Unlock()
	out := make([]Run, 0, len(hs))
	for _, h := range hs {
		snap := h.Snapshot()
		if !admin && snap.UserID != userID {
			continue
		}
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// RetentionDefault is how many days a finished run's report is kept.
const RetentionDefault = 30

const retentionKey = "db.operation.retention"

// Retention is how many days a finished run's report is kept.
func (s *Service) Retention(ctx context.Context) (int, error) {
	v, ok, err := s.st.Setting(ctx, retentionKey)
	if err != nil {
		return 0, err
	}
	if !ok {
		return RetentionDefault, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 {
		return RetentionDefault, nil
	}
	return n, nil
}

// SetRetention changes the retention; 1 to 3650 days.
func (s *Service) SetRetention(ctx context.Context, days int) (int, error) {
	if days < 1 || days > 3650 {
		return 0, Errorf("RETENTION_INVALID", "keep run reports for 1 to 3650 days")
	}
	if err := s.st.SetSetting(ctx, retentionKey, strconv.Itoa(days)); err != nil {
		return 0, err
	}
	return days, nil
}

func progressKey(userID, token string) string { return userID + "\x00" + token }

// StartProgress begins counting rows under token for userID.
func (s *Service) StartProgress(userID, token string) {
	s.mu.Lock()
	s.progress[progressKey(userID, token)] = new(atomic.Int64)
	s.mu.Unlock()
}

// SetProgress records how many rows a running export, import, dump or script
// has written.
func (s *Service) SetProgress(userID, token string, n int64) {
	s.mu.Lock()
	c := s.progress[progressKey(userID, token)]
	s.mu.Unlock()
	if c != nil {
		c.Store(n)
	}
}

// Progress is how many rows run under token so far (0: none runs under it).
func (s *Service) Progress(userID, token string) int64 {
	s.mu.Lock()
	c := s.progress[progressKey(userID, token)]
	s.mu.Unlock()
	if c == nil {
		return 0
	}
	return c.Load()
}

// DropProgress forgets a finished token.
func (s *Service) DropProgress(userID, token string) {
	s.mu.Lock()
	delete(s.progress, progressKey(userID, token))
	s.mu.Unlock()
}
