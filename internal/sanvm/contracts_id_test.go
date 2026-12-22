package sanvm

import (
	"strings"
	"testing"
)

const (
	maxUint256      = "115792089237316195423570985008687907853269984665640564039457584007913129639935"
	overflowUint256 = "115792089237316195423570985008687907853269984665640564039457584007913129639936"
	aboveUint256    = "115792089237316195423570985008687907853269984665640564039457584007913129639937"
)

func TestContractIDBoundaryTable(t *testing.T) {
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{"empty is rejected by deploy separately", "", true}, // helper accepts empty; deploy rejects empty
		{"zero", "0", true},
		{"all zeros", "000000", true},
		{"small decimal", "123", true},
		{"legacy named id", "sanrc721", true},
		{"leading zero legacy id", "000sanrc721", true},
		{"77 nines", strings.Repeat("9", 77), true},
		{"78 nines overflow", strings.Repeat("9", 78), false},
		{"max uint256", maxUint256, true},
		{"max uint256 with leading zeros", "000" + maxUint256, true},
		{"2^256 overflow", overflowUint256, false},
		{"2^256+1 overflow", aboveUint256, false},
		{"2^256 with leading zeros", "000" + overflowUint256, false},
		{"unicode fits in 77 utf-8 bytes", strings.Repeat("é", 38), true},
		{"unicode exceeds 78-byte boundary", strings.Repeat("é", 39), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Is256BitOrSmallerStr(tc.value); got != tc.valid {
				t.Fatalf("Is256BitOrSmallerStr(%q) = %v, want %v", tc.value, got, tc.valid)
			}
		})
	}
}

func TestContractIDDeployBoundaryAndRawKeyPreservation(t *testing.T) {
	manager := NewContractManager(NewStorage())
	if err := manager.DeployContract("000123", []any{}, nil); err != nil {
		t.Fatalf("leading-zero contract id rejected: %v", err)
	}
	if _, ok := manager.Storage.Contracts["000123"]; !ok {
		t.Fatalf("contract id was normalized/truncated; keys=%v", manager.Storage.Contracts)
	}
	for _, invalid := range []string{"", overflowUint256, aboveUint256, strings.Repeat("é", 39)} {
		m := NewContractManager(NewStorage())
		if err := m.DeployContract(invalid, []any{}, nil); err == nil {
			t.Fatalf("DeployContract(%q) succeeded, want rejection", invalid)
		}
	}
	for _, valid := range []string{"0", "0000", "token", maxUint256, "000" + maxUint256, strings.Repeat("é", 38)} {
		m := NewContractManager(NewStorage())
		if err := m.DeployContract(valid, []any{}, nil); err != nil {
			t.Fatalf("DeployContract(%q) failed: %v", valid, err)
		}
		if _, ok := m.Storage.Contracts[valid]; !ok {
			t.Fatalf("DeployContract(%q) did not preserve the exact key", valid)
		}
	}
}
