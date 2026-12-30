package pgpcontrol

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// ParseKeyBlocks reads the public keys in a text that has many armored blocks
// with prose between them, as hierarchies and the ISC publish them. Each block
// stands alone: one that cannot be read, such as a key with an algorithm that
// gonn does not know, gives an error in refused and spoils no other.
func ParseKeyBlocks(text []byte) (keys []Key, refused []error) {
	lines := strings.SplitAfter(string(text), "\n")
	begin := -1
	read := func(end int) {
		if begin < 0 {
			return
		}
		found, err := parseBlock(strings.Join(lines[begin:end], ""))
		if err != nil {
			refused = append(refused, fmt.Errorf("the block at line %d: %w", begin+1, err))
		}
		keys = append(keys, found...)
	}
	// A block reaches to the start of the next, so one without an end takes
	// nothing with it.
	for i, line := range lines {
		if strings.HasPrefix(line, armorBegin) {
			read(i)
			begin = i
		}
	}
	read(len(lines))
	return keys, refused
}

func parseBlock(block string) ([]Key, error) {
	data, err := dearmor([]byte(block))
	if err != nil {
		return nil, err
	}
	return ParseKeyring(data)
}

// Armor returns the key as text (RFC 4880 §6.2). The same key always gives the
// same text.
func (k Key) Armor() []byte {
	const width = 64
	var text strings.Builder
	text.WriteString(armorBegin + publicKey + "\n\n")
	encoded := base64.StdEncoding.EncodeToString(k.Data)
	for len(encoded) > width {
		text.WriteString(encoded[:width] + "\n")
		encoded = encoded[width:]
	}
	text.WriteString(encoded + "\n=" + base64.StdEncoding.EncodeToString(crc24(k.Data)) + "\n" + armorEnd + publicKey + "\n")
	return []byte(text.String())
}
