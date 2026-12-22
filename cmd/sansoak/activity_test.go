package main

import "testing"

func TestAMMAmountOutMatchesSpecification(t *testing.T) {
	if got := ammAmountOut(10, 1000, 1000, 30); got != 9 {
		t.Fatalf("ammAmountOut(10,1000,1000,30) = %d, want 9", got)
	}
	if got := ammAmountOut(0, 1000, 1000, 30); got != 0 {
		t.Fatalf("ammAmountOut zero input = %d, want 0", got)
	}
	if got := ammAmountOut(10, 0, 1000, 30); got != 0 {
		t.Fatalf("ammAmountOut zero reserve = %d, want 0", got)
	}
	if productAtLeast(1000, 1000, 1010, 991) != true {
		t.Fatal("swap with fee must not decrease the constant product")
	}
	if productAtLeast(1000, 1000, 990, 990) != false {
		t.Fatal("product comparison accepted a shrinking product")
	}
}
