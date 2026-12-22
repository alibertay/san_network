package main

import "fmt"

// activityKind identifies one soak workload category.
type activityKind string

const (
	activityTransfer        activityKind = "transfer"
	activitySANRC20         activityKind = "sanrc20_transfer"
	activitySANRC721        activityKind = "sanrc721_transfer"
	activitySANRC721Invalid activityKind = "sanrc721_rejected"
	activityAMM             activityKind = "amm"
	activityKVWrite         activityKind = "kv_set_get"
	activityStake           activityKind = "stake"
	activityRead            activityKind = "read"
	activityGovernance      activityKind = "governance"
	activityChurn           activityKind = "churn_restart"
)

// activitySpec describes one category's scheduling policy.
type activitySpec struct {
	kind     activityKind
	longOnly bool
}

// activityCatalog is the intended scheduling policy: every enabled category
// appears once per round. Short mode disables the long-running-only categories
// (governance and node restarts).
var activityCatalog = []activitySpec{
	{kind: activityTransfer},
	{kind: activitySANRC20},
	{kind: activitySANRC721},
	{kind: activitySANRC721Invalid},
	{kind: activityAMM},
	{kind: activityKVWrite},
	{kind: activityStake},
	{kind: activityRead},
	{kind: activityGovernance, longOnly: true},
	{kind: activityChurn, longOnly: true},
}

// deterministicRNG is a small fixed-state SplitMix64 generator. Unlike the
// previous LCG (`1103515245*x+12345 mod n`), its low bits are not periodic for
// small moduli such as 5 or 7, and its sequence is stable across platforms.
type deterministicRNG struct {
	state uint64
}

func newDeterministicRNG(seed int64) *deterministicRNG {
	return &deterministicRNG{state: uint64(seed)}
}

func (rng *deterministicRNG) nextUint64() uint64 {
	rng.state += 0x9E3779B97F4A7C15
	z := rng.state
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

func (rng *deterministicRNG) intn(max int) int {
	if max <= 0 {
		return 0
	}
	bound := uint64(max)
	limit := (^uint64(0) / bound) * bound
	for {
		value := rng.nextUint64()
		if value < limit {
			return int(value % bound)
		}
	}
}

// activityScheduler rotates through a seeded permutation of every enabled
// category. Each round covers every enabled category exactly once, so there is
// no silent starvation and the schedule is reproducible for a fixed seed.
type activityScheduler struct {
	seed    int64
	enabled []activityKind
	rng     *deterministicRNG
	round   int
	order   []activityKind
	cursor  int
}

func newActivityScheduler(seed int64, longMode, rpcMode bool) *activityScheduler {
	scheduler := &activityScheduler{seed: seed, rng: newDeterministicRNG(seed ^ 0x51A7E5)}
	if rpcMode {
		scheduler.enabled = []activityKind{activityRead}
	} else {
		for _, spec := range activityCatalog {
			if spec.longOnly && !longMode {
				continue
			}
			scheduler.enabled = append(scheduler.enabled, spec.kind)
		}
	}
	return scheduler
}

func (scheduler *activityScheduler) Enabled() []activityKind {
	return append([]activityKind{}, scheduler.enabled...)
}

func (scheduler *activityScheduler) Next() (activityKind, int) {
	if len(scheduler.enabled) == 0 {
		return activityRead, scheduler.round + 1
	}
	if scheduler.cursor >= len(scheduler.order) {
		scheduler.round++
		scheduler.order = scheduler.shuffledRound()
		scheduler.cursor = 0
	}
	kind := scheduler.order[scheduler.cursor]
	scheduler.cursor++
	return kind, scheduler.round
}

func (scheduler *activityScheduler) shuffledRound() []activityKind {
	order := append([]activityKind{}, scheduler.enabled...)
	for i := len(order) - 1; i > 0; i-- {
		j := scheduler.rng.intn(i + 1)
		order[i], order[j] = order[j], order[i]
	}
	return order
}

// activityStats is the per-category accounting requested for coverage checks.
// Selected is the scheduler's attempt count; Eligible counts attempts that
// actually ran against the chain; Submitted counts submitted transactions;
// Verified counts outcomes checked via receipt or state query; ExpectedRejected
// counts intentional invalid transactions that followed the specified error
// contract; Rejected counts unexpected failures and Ineligible counts
// legitimate precondition misses.
type activityStats struct {
	Selected         int64   `json:"selected"`
	Eligible         int64   `json:"eligible"`
	Submitted        int64   `json:"submitted"`
	Verified         int64   `json:"verified"`
	Succeeded        int64   `json:"succeeded"`
	ExpectedRejected int64   `json:"expected_rejected"`
	Rejected         int64   `json:"unexpected_failed"`
	Ineligible       int64   `json:"ineligible"`
	TotalLatencyMs   float64 `json:"total_latency_ms"`
	MaxLatencyMs     float64 `json:"max_latency_ms"`
	LastOutcome      string  `json:"last_outcome,omitempty"`
	LastDetail       string  `json:"last_detail,omitempty"`
}

type activityResult struct {
	eligible         bool
	detail           string
	err              error
	submitted        int64
	verified         bool
	expectedRejected bool
}

func activitySuccess(detail string) activityResult {
	return activityResult{eligible: true, detail: detail}
}

func activitySuccessVerified(detail string, submitted int64) activityResult {
	return activityResult{eligible: true, detail: detail, submitted: submitted, verified: true}
}

func activityExpectedRejection(detail string, submitted int64) activityResult {
	return activityResult{
		eligible:         true,
		detail:           detail,
		submitted:        submitted,
		verified:         true,
		expectedRejected: true,
	}
}

func activityFailure(err error) activityResult {
	return activityResult{eligible: true, err: err}
}

func activityIneligible(reason string) activityResult {
	return activityResult{eligible: false, detail: reason}
}

func (s *soakState) runActivity(kind activityKind) activityResult {
	switch kind {
	case activityTransfer:
		return s.actionTransfer()
	case activitySANRC20:
		return s.actionSANRC20()
	case activitySANRC721:
		return s.actionSANRC721()
	case activitySANRC721Invalid:
		return s.actionSANRC721Invalid()
	case activityAMM:
		return s.actionAMM()
	case activityKVWrite:
		return s.actionKVWrite()
	case activityStake:
		return s.actionStake()
	case activityRead:
		return s.actionRead()
	case activityGovernance:
		return s.actionGovernance()
	case activityChurn:
		return s.actionChurn()
	default:
		return activityFailure(fmt.Errorf("unknown activity %q", kind))
	}
}

func (s *soakState) recordActivity(cycle int64, round int, kind activityKind, result activityResult, elapsedMs float64) {
	if s.activityStats == nil {
		s.activityStats = map[activityKind]*activityStats{}
	}
	stats := s.activityStats[kind]
	if stats == nil {
		stats = &activityStats{}
		s.activityStats[kind] = stats
	}
	stats.Selected++
	stats.TotalLatencyMs += elapsedMs
	if elapsedMs > stats.MaxLatencyMs {
		stats.MaxLatencyMs = elapsedMs
	}
	eligibility := "eligible"
	outcome := "success"
	detail := result.detail
	switch {
	case !result.eligible:
		stats.Ineligible++
		s.activityIneligible++
		eligibility = "ineligible"
		outcome = "ineligible"
	case result.err != nil:
		stats.Eligible++
		stats.Submitted += result.submitted
		stats.Rejected++
		s.activityErrors++
		outcome = "unexpected_failed"
		detail = result.err.Error()
	case result.expectedRejected:
		stats.Eligible++
		stats.Submitted += result.submitted
		if result.verified {
			stats.Verified++
		}
		stats.ExpectedRejected++
		s.activityOK++
		outcome = "expected_rejected"
	default:
		stats.Eligible++
		stats.Submitted += result.submitted
		if result.verified {
			stats.Verified++
		}
		stats.Succeeded++
		s.activityOK++
	}
	stats.LastOutcome = outcome
	stats.LastDetail = detail
	s.runner.logf("activity seed=%d cycle=%d round=%d op=%s eligibility=%s outcome=%s submitted=%d detail=%q",
		s.runner.seed, cycle, round, kind, eligibility, outcome, result.submitted, detail)
}
