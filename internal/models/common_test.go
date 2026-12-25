package models

import (
	"math"
	"testing"
)

func TestSizeUnits(t *testing.T) {
	const padded = " 1.5 KB "
	for input, want := range map[string]int64{
		"0b": 0, "15": 15, "128b": 128, padded: 1536, "2mb": 2 << 20, "9.5gb": 19 << 29, "3tb": 3 << 40,
		"4pb": 4 << 50, "2eb": 2 << 60, "-1kb": 0, "-": 0, "NaN": 0, "9223372036854775807": math.MaxInt64,
	} {
		if n := ParseSize(input); n != want {
			t.Errorf("%q = %d, expected %d", input, n, want)
		}
	}
	if FormatBytes(1<<50) != "1.0pb" || FormatBytes(1<<60) != "1.0eb" {
		t.Fatal("large byte sizes")
	}
}
