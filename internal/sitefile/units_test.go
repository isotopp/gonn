package sitefile

import "testing"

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
