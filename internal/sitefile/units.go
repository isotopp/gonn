package sitefile

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

// maxCapacityBytes bounds the text of a size. FormatCapacity writes at most 31 bytes.
const maxCapacityBytes = 64

var capacityPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(K|KB|KIB|M|MB|MIB|G|GB|GIB)$`)

// ParseCapacity parses a size such as "64 MiB" or "1.5G" into bytes. Units
// are binary (K, KB and KiB all mean 1024), and the result must be a positive
// whole number of bytes. A text of more than maxCapacityBytes is refused, and not
// repeated in the error: the time to read a number grows faster than its length.
func ParseCapacity(input string) (int64, error) {
	if len(input) > maxCapacityBytes {
		return 0, fmt.Errorf("invalid capacity of %d bytes, more than %d; use KiB, MiB, or GiB", len(input), maxCapacityBytes)
	}
	parts := capacityPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(input)))
	if parts == nil {
		return 0, fmt.Errorf("invalid capacity %q; use KiB, MiB, or GiB", input)
	}

	scale := int64(1 << 10)
	if parts[2][0] == 'M' {
		scale = 1 << 20
	} else if parts[2][0] == 'G' {
		scale = 1 << 30
	}

	value, ok := new(big.Rat).SetString(parts[1])
	if !ok {
		return 0, fmt.Errorf("invalid capacity %q; use KiB, MiB, or GiB", input)
	}
	value.Mul(value, big.NewRat(scale, 1))
	if value.Sign() <= 0 || !value.IsInt() || !value.Num().IsInt64() {
		return 0, fmt.Errorf("capacity %q must represent a whole number of bytes in range", input)
	}
	return value.Num().Int64(), nil
}

// FormatCapacity writes bytes in the canonical form ParseCapacity reads back:
// whole GiB or MiB where exact, otherwise KiB with a decimal fraction.
func FormatCapacity(bytes int64) string {
	for _, unit := range []struct {
		size int64
		name string
	}{{1 << 30, "GiB"}, {1 << 20, "MiB"}} {
		if bytes >= unit.size && bytes%unit.size == 0 {
			return fmt.Sprintf("%d %s", bytes/unit.size, unit.name)
		}
	}
	// The binary fraction of a KiB needs at most ten decimal digits.
	value := big.NewRat(bytes, 1<<10).FloatString(10)
	return strings.TrimRight(strings.TrimRight(value, "0"), ".") + " KiB"
}

// ParseExpiryTime parses the daily expiry time, a local time in HH:MM form.
// Only the clock of the result is meaningful.
func ParseExpiryTime(value string) (time.Time, error) {
	parsed, err := time.Parse("15:04", value)
	if err != nil || len(value) != len("15:04") {
		return time.Time{}, errors.New("articles.expire-at requires a local time in HH:MM format")
	}
	return parsed, nil
}
