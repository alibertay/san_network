package main

import (
	"flag"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/alibertay/san_network/internal/soak"
)

func schedulerKinds(scheduler *activityScheduler, cycles int) []activityKind {
	sequence := make([]activityKind, 0, cycles)
	for i := 0; i < cycles; i++ {
		kind, _ := scheduler.Next()
		sequence = append(sequence, kind)
	}
	return sequence
}

func TestSchedulerFixedSeedIsReproducible(t *testing.T) {
	for _, longMode := range []bool{false, true} {
		first := schedulerKinds(newActivityScheduler(1, longMode, false), 30)
		second := schedulerKinds(newActivityScheduler(1, longMode, false), 30)
		if len(first) != len(second) {
			t.Fatal("sequence lengths differ")
		}
		for i := range first {
			if first[i] != second[i] {
				t.Fatalf("long=%v cycle %d: seed 1 schedules %q vs %q", longMode, i, first[i], second[i])
			}
		}
	}
}

func TestSchedulerCoversEveryEnabledCategoryEachRound(t *testing.T) {
	for _, longMode := range []bool{false, true} {
		for seed := int64(1); seed <= 20; seed++ {
			scheduler := newActivityScheduler(seed, longMode, false)
			enabled := scheduler.Enabled()
			for round := 0; round < 5; round++ {
				seen := map[activityKind]int{}
				for i := 0; i < len(enabled); i++ {
					kind, gotRound := scheduler.Next()
					if gotRound != round+1 {
						t.Fatalf("long=%v seed=%d: round=%d, want %d", longMode, seed, gotRound, round+1)
					}
					seen[kind]++
				}
				if len(seen) != len(enabled) {
					t.Fatalf("long=%v seed=%d round %d covered %d/%d categories: %v",
						longMode, seed, round+1, len(seen), len(enabled), seen)
				}
				for kind, count := range seen {
					if count != 1 {
						t.Fatalf("long=%v seed=%d round %d category %q selected %d times",
							longMode, seed, round+1, kind, count)
					}
				}
			}
		}
	}
}

func TestSchedulerMultipleSeedsVaryOrderAndPreserveCoverage(t *testing.T) {
	orders := map[string]bool{}
	scheduler := newActivityScheduler(1, false, false)
	enabled := scheduler.Enabled()
	for seed := int64(1); seed <= 10; seed++ {
		sequence := schedulerKinds(newActivityScheduler(seed, false, false), len(enabled))
		parts := make([]string, len(sequence))
		for i, kind := range sequence {
			parts[i] = string(kind)
		}
		orders[strings.Join(parts, ",")] = true
		seen := map[activityKind]bool{}
		for _, kind := range sequence {
			seen[kind] = true
		}
		if len(seen) != len(enabled) {
			t.Fatalf("seed %d did not cover all categories: %v", seed, sequence)
		}
	}
	if len(orders) < 2 {
		t.Fatalf("multiple seeds produced only one schedule order: %v", orders)
	}
}

func TestSchedulerShortAndLongEnabledSets(t *testing.T) {
	short := newActivityScheduler(1, false, false)
	shortEnabled := map[activityKind]bool{}
	for _, kind := range short.Enabled() {
		shortEnabled[kind] = true
	}
	for _, excluded := range []activityKind{activityGovernance, activityChurn} {
		if shortEnabled[excluded] {
			t.Fatalf("short mode must not enable %q", excluded)
		}
	}
	if len(shortEnabled) != 8 {
		t.Fatalf("short enabled categories = %d, want 8", len(shortEnabled))
	}
	for _, included := range []activityKind{
		activityTransfer, activitySANRC20, activitySANRC721, activitySANRC721Invalid,
		activityAMM, activityKVWrite, activityStake, activityRead,
	} {
		if !shortEnabled[included] {
			t.Fatalf("short mode missing enabled category %q", included)
		}
	}

	long := newActivityScheduler(1, true, false)
	longEnabled := map[activityKind]bool{}
	for _, kind := range long.Enabled() {
		longEnabled[kind] = true
	}
	for _, included := range []activityKind{
		activityTransfer, activitySANRC20, activitySANRC721, activitySANRC721Invalid,
		activityAMM, activityKVWrite, activityStake, activityRead, activityGovernance, activityChurn,
	} {
		if !longEnabled[included] {
			t.Fatalf("long mode missing enabled category %q", included)
		}
	}

	rpc := newActivityScheduler(1, true, true)
	if enabled := rpc.Enabled(); len(enabled) != 1 || enabled[0] != activityRead {
		t.Fatalf("RPC mode enabled categories = %v, want only read", enabled)
	}
}

func TestDeterministicRNGIsNotPeriodicForSmallModuli(t *testing.T) {
	rng := newDeterministicRNG(1)
	for _, modulus := range []int{5, 7} {
		seen := map[int]int{}
		for i := 0; i < 200; i++ {
			seen[rng.intn(modulus)]++
		}
		if len(seen) < modulus {
			t.Fatalf("intn(%d) only produced %d distinct values: %v", modulus, len(seen), seen)
		}
	}
	rngA := newDeterministicRNG(42)
	rngB := newDeterministicRNG(42)
	for i := 0; i < 50; i++ {
		if rngA.intn(1000) != rngB.intn(1000) {
			t.Fatalf("same-seed RNG diverged at draw %d", i)
		}
	}
}

func TestShortDurationFlagIsNotOverridden(t *testing.T) {
	flags := flag.NewFlagSet("sansoak", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	duration := flags.Duration("duration", 24*time.Hour, "")
	short := flags.Bool("short", false, "")
	interval := flags.Duration("interval", 0, "")
	if err := flags.Parse([]string{"--short", "--duration", "10s"}); err != nil {
		t.Fatal(err)
	}
	if !flagWasSet(flags, "duration") {
		t.Fatal("explicit --duration was not detected after Parse")
	}
	resolveMode(*short, flagWasSet(flags, "duration"), duration, interval)
	if *duration != 10*time.Second {
		t.Fatalf("--short overrode explicit --duration: got %s", *duration)
	}
	if *interval != 700*time.Millisecond {
		t.Fatalf("short default interval = %s, want 700ms", *interval)
	}

	defaultDuration := 24 * time.Hour
	defaultInterval := time.Duration(0)
	resolveMode(true, false, &defaultDuration, &defaultInterval)
	if defaultDuration != 70*time.Second || defaultInterval != 700*time.Millisecond {
		t.Fatalf("short defaults = duration %s interval %s", defaultDuration, defaultInterval)
	}
}

func TestActivityCoverageFailsWhenRequiredCategoryNeverSucceeds(t *testing.T) {
	stats := map[activityKind]*activityStats{}
	scheduler := newActivityScheduler(7, false, false)
	for _, kind := range scheduler.Enabled() {
		stats[kind] = &activityStats{Selected: 1, Eligible: 1, Submitted: 1, Verified: 1, Succeeded: 1}
	}
	stats[activityStake] = &activityStats{Selected: 1, Ineligible: 1, LastOutcome: "ineligible", LastDetail: "already staked"}
	state := &soakState{
		runner:        &runner{seed: 7},
		scheduler:     scheduler,
		activityOK:    7,
		activityStats: stats,
	}
	checks := state.activityChecks()
	coverage := findCheck(t, checks, "activity_coverage")
	if coverage.Passed {
		t.Fatalf("coverage passed without stake success: %+v", coverage)
	}
	if !strings.Contains(coverage.Detail, "stake never completed a verified scenario") ||
		!strings.Contains(coverage.Detail, "already staked") {
		t.Fatalf("coverage detail does not distinguish ineligibility: %s", coverage.Detail)
	}
	if !strings.Contains(coverage.Detail, "seed=7") {
		t.Fatalf("coverage detail does not record the seed: %s", coverage.Detail)
	}

	state.activityStats[activityStake] = &activityStats{Selected: 2, Eligible: 1, Submitted: 1, Verified: 1, Succeeded: 1, Ineligible: 1}
	checks = state.activityChecks()
	if coverage = findCheck(t, checks, "activity_coverage"); !coverage.Passed {
		t.Fatalf("coverage failed after every enabled category succeeded: %+v", coverage)
	}
	// An expected-rejected category satisfies coverage because its negative
	// scenario was verified; an unexpected failure does not.
	delete(state.activityStats, activitySANRC721Invalid)
	state.activityStats[activitySANRC721Invalid] = &activityStats{Selected: 1, Eligible: 1, Submitted: 2, Verified: 1, ExpectedRejected: 1}
	if coverage = findCheck(t, state.activityChecks(), "activity_coverage"); !coverage.Passed {
		t.Fatalf("coverage failed with a verified expected rejection: %+v", coverage)
	}
}

func TestActivitySubmittedFailsOnHighErrorRate(t *testing.T) {
	state := &soakState{
		runner:         &runner{seed: 3},
		scheduler:      newActivityScheduler(3, false, false),
		activityOK:     1,
		activityErrors: 4,
		activityStats:  map[activityKind]*activityStats{},
	}
	checks := state.activityChecks()
	submitted := findCheck(t, checks, "activity_submitted")
	if submitted.Passed {
		t.Fatalf("activity_submitted passed with 4/5 errors: %+v", submitted)
	}
}

func findCheck(t *testing.T, checks []soak.CheckResult, name string) soak.CheckResult {
	t.Helper()
	for _, check := range checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("check %q not found in %+v", name, checks)
	return soak.CheckResult{}
}
