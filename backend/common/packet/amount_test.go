package packet

import (
	"testing"
)

func TestAmountsRejectLossyFormats(t *testing.T) {
	for input, want := range map[string]int64{"0.01": 1, "1": 100, "1.2": 120, "1.23": 123, "40000.00": 4000000} {
		got, err := ParseAmount(input)
		if err != nil || got != want {
			t.Fatalf("parse %q: %d %v", input, got, err)
		}
	}
	for _, input := range []string{"0", "0.00", ".01", "01.00", "-1", "+1", " 1", "1 ", "1e2", "1.001", "NaN", "9223372036854775808", "40000.01"} {
		if _, err := ParseAmount(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
func TestAllocationConservationAtMinimumAndMaximum(t *testing.T) {
	for _, count := range []int{1, 2, 3, 50, 200} {
		for _, total := range []int64{int64(count), int64(count) + 1, int64(count)*MaxShare - 1, int64(count) * MaxShare} {
			if total > int64(count)*MaxShare {
				continue
			}
			for _, kind := range []int{0, 1} {
				shares, err := Allocate(total, count, kind)
				if err != nil {
					t.Fatal(err)
				}
				var sum int64
				for _, share := range shares {
					if share < 1 || share > MaxShare {
						t.Fatal("share outside limit", share)
					}
					sum += share
				}
				if sum != total || len(shares) != count {
					t.Fatal("allocation lost money", total, shares)
				}
			}
		}
	}
	for _, args := range [][3]int64{{1, 2, 1}, {201, 201, 1}, {0, 1, 0}, {20001, 1, 1}, {100, 2, 2}, {100, 0, 0}} {
		if _, err := Allocate(args[0], int(args[1]), int(args[2])); err == nil {
			t.Fatal("accepted invalid allocation", args)
		}
	}
}
