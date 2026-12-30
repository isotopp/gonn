package sitefile

import (
	"strings"
	"testing"
)

func TestBufferCapacityAliasesAreBinary(t *testing.T) {
	for _, unit := range []struct {
		want      int64
		canonical string
		aliases   []string
	}{
		{1 << 10, "1 KiB", []string{"1K", "1KB", "1KiB"}},
		{1 << 20, "1 MiB", []string{"1M", "1MB", "1MiB"}},
		{1 << 30, "1 GiB", []string{"1G", "1GB", "1GiB"}},
	} {
		for _, alias := range unit.aliases {
			size, err := ParseCapacity(alias)
			if err != nil || size != unit.want || FormatCapacity(size) != unit.canonical {
				t.Fatalf("%s = %d, %v; want %d (%s)", alias, size, err, unit.want, unit.canonical)
			}
		}
	}
}

func TestParseCapacityAccepts(t *testing.T) {
	for input, want := range map[string]int64{
		"64KiB":          64 << 10,
		"64 KiB":         64 << 10,
		"64 MiB":         64 << 20,
		"2 GiB":          2 << 30,
		" 2gib ":         2 << 30,
		"1.5K":           1536,
		"0.5 KiB":        512,
		"1.25 M":         5 << 18,
		"3 kb":           3 << 10,
		"8589934591 GiB": 8589934591 << 30, // the largest whole GiB in an int64
	} {
		got, err := ParseCapacity(input)
		if err != nil || got != want {
			t.Errorf("ParseCapacity(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
}

func TestParseCapacityRefuses(t *testing.T) {
	for _, input := range []string{
		"",
		"1024",           // bare byte counts need a unit
		"1024 B",         // so does an explicit byte unit
		"0 KiB",          // not positive
		"0.1 KiB",        // not a whole number of bytes
		"-1 KiB",         // no sign
		"1 TiB",          // unknown unit
		"1e3 KiB",        // no exponent
		"KiB",            // no number
		"1 KiB 2",        // trailing text
		"9999999999 GiB", // overflows int64
	} {
		if got, err := ParseCapacity(input); err == nil {
			t.Errorf("ParseCapacity(%q) = %d, want an error", input, got)
		}
	}
}

// math/big does not read a number with more than 1,000,000 decimals. A long text
// is refused before that, and is not in the error.
func TestParseCapacityRefusesALongText(t *testing.T) {
	longest := "1." + strings.Repeat("0", maxCapacityBytes-3) + "M"
	if got, err := ParseCapacity(longest); err != nil || got != 1<<20 {
		t.Errorf("%d bytes: %d, %v", len(longest), got, err)
	}
	for _, input := range []string{
		"1.0" + longest[2:],
		"1." + strings.Repeat("0", 1_000_001) + "M",
		strings.Repeat("9", 1_000_001) + "K",
		strings.Repeat(" ", maxCapacityBytes) + "1M",
	} {
		if got, err := ParseCapacity(input); err == nil || len(err.Error()) > 100 {
			t.Errorf("%d bytes: %d, %.200v", len(input), got, err)
		}
	}
}

func TestFormatCapacityRoundTrips(t *testing.T) {
	for bytes, want := range map[int64]string{
		1:          "0.0009765625 KiB",
		512:        "0.5 KiB",
		1536:       "1.5 KiB",
		64 << 10:   "64 KiB",
		1 << 20:    "1 MiB",
		1536 << 10: "1536 KiB",
		3 << 30:    "3 GiB",
		1025 << 20: "1025 MiB",
	} {
		got := FormatCapacity(bytes)
		if got != want {
			t.Errorf("FormatCapacity(%d) = %q, want %q", bytes, got, want)
		}
		if back, err := ParseCapacity(got); err != nil || back != bytes {
			t.Errorf("ParseCapacity(%q) = %d, %v; want %d", got, back, err, bytes)
		}
	}
}

func TestParseExpiryTime(t *testing.T) {
	for _, input := range []string{"00:00", "03:14", "23:59"} {
		got, err := ParseExpiryTime(input)
		if err != nil || got.Format("15:04") != input {
			t.Errorf("ParseExpiryTime(%q) = %v, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "3:14", "03:4", "24:00", "25:99", "03:60", "03:14:00", "0314", " 03:14", "3pm"} {
		if got, err := ParseExpiryTime(input); err == nil {
			t.Errorf("ParseExpiryTime(%q) = %v, want an error", input, got)
		}
	}
}
