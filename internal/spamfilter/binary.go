package spamfilter

import (
	"bytes"
	"strconv"
	"strings"
)

const (
	// maxBase64Lines is how many lines of base64 that is no text an article may
	// have.
	maxBase64Lines = 150
	// minBase64Line is the length of a line that begins a run of base64. A
	// shorter one is probably a word.
	minBase64Line = 40
	// fullBase64Line is the length up to which a line counts as one. A longer
	// one counts as several, or a file in one line would pass. MIME allows 76.
	fullBase64Line = 100
	// minBase64Run is how many lines a run must have to count.
	minBase64Run = 5
	// minShortLine is the length of the shortest lines that can be base64 if a run
	// has minShortRun of them, all equally long. Programs break base64 like that, and
	// lists of names do not. Each has a multiple of 4 characters, and among so many
	// there is a "+" or "/", which addresses, names and words lack.
	minShortLine = 20
	minShortRun  = 10
	// usualBase64Line is the length of most lines of base64. A run of shorter ones
	// counts as the lines that it would have with this length.
	usualBase64Line = 76
	// maxSignatureLines is how many lines of signatures an article may have
	// before they count like any base64. Anybody can write the marker of a
	// signature before a binary, so it is not more than real ones need. A PGP
	// signature has 12 lines with an RSA key of 4,096 bits, 45 with one of
	// 16,384, and about 100 with the largest key of ML-DSA. One of S/MIME with
	// its certificates has about 100.
	maxSignatureLines = 120
	// maxDecoded is how many characters of base64 are decoded in one article, to
	// find out whether they are text.
	maxDecoded = 256 << 10
	// minUURun is how many full lines of uuencode show it without a "begin", as
	// in the later parts of a file.
	minUURun = 10
)

// findBinary looks for a binary in an article that names a group which does not
// take them. The count is that of the lines of base64, and 0 for yEnc and
// uuencode, which are hits at any size.
func findBinary(s *subject) finding {
	if !s.wantsText() {
		return finding{}
	}
	return s.binary()
}

// binary returns what scanBinary finds in the body, which it scans once.
func (s *subject) binary() finding {
	if !s.scanned {
		s.scan, s.scanned = scanBinary(s.rawBody()), true
	}
	return s.scan
}

// wantsText reports whether the article names a group that does not take
// binaries.
func (s *subject) wantsText() bool {
	for _, name := range s.Parsed.Newsgroups {
		if !namesBinaries(name) && !s.settings.binaryGroups.Match(name) {
			return true
		}
	}
	return false
}

// namesBinaries reports whether "binaries" is a part of a group's name.
func namesBinaries(name string) bool {
	for part := range strings.SplitSeq(name, ".") {
		if part == "binaries" {
			return true
		}
	}
	return false
}

// scanBinary looks for yEnc, uuencode and base64 in a body, line by line. It does
// not read MIME: what base64 holds is seen from the bytes, whatever type the
// sender claims. It takes one pass over the body, and one more over at most
// maxDecoded characters of base64, and makes no copy.
func scanBinary(body []byte) finding {
	b := base64Scan{left: maxDecoded}
	uuLines := 0
	for rest := body; len(rest) > 0; {
		from := rest
		var line []byte
		line, rest = cutLine(rest)
		// Base64 and the marker of a signature stay what they are with blanks behind
		// them. In uuencode a blank is data.
		trimmed := trimBlanks(line)
		if len(line) > 0 {
			switch line[0] {
			case '=':
				if startsYEnc(line, rest) {
					return finding{hit: true}
				}
			case 'b':
				if startsUU(line, rest) {
					return finding{hit: true}
				}
			case '-':
				if string(trimmed) == "-----BEGIN PGP SIGNATURE-----" {
					b.end()
					b.signature = true
				}
			}
		}
		// M is the length of a full line of 45 bytes.
		if len(line) > 0 && line[0] == 'M' && isUULine(line) {
			if uuLines++; uuLines == minUURun {
				return finding{hit: true}
			}
		} else {
			uuLines = 0
		}
		if b.add(trimmed, from); b.count > maxBase64Lines {
			return counted(b.count, maxBase64Lines)
		}
	}
	b.end()
	return counted(b.count, maxBase64Lines)
}

// cutLine returns the first line without its end, and what follows it.
func cutLine(text []byte) (line, rest []byte) {
	end := bytes.IndexByte(text, '\n')
	if end < 0 {
		return text, nil
	}
	return bytes.TrimSuffix(text[:end], []byte("\r")), text[end+1:]
}

// trimBlanks returns a line without the blanks and tabs at its end.
func trimBlanks(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == ' ' || line[len(line)-1] == '\t') {
		line = line[:len(line)-1]
	}
	return line
}

// yEncLine returns the length of a line of yEnc data, as the header in line names
// it, or 0 if line is no such header.
func yEncLine(line []byte) int {
	if !bytes.HasPrefix(line, []byte("=ybegin ")) || !bytes.Contains(line, []byte(" size=")) {
		return 0
	}
	_, value, _ := bytes.Cut(line, []byte(" line="))
	value, _, _ = bytes.Cut(value, []byte(" "))
	if len(value) > 4 {
		return 0
	}
	length, err := strconv.Atoi(string(value))
	if err != nil {
		return 0
	}
	return max(length, 0)
}

// isYEncLine reports whether line may be data in lines of this length, by what
// follows it. It has one byte more if its last character is escaped.
func isYEncLine(line, rest []byte, length int) bool {
	return len(line) == length || len(line) == length+1 || len(line) > 0 && bytes.HasPrefix(rest, []byte("=yend "))
}

// startsYEnc reports whether line is the header of yEnc data that follows. A text
// about yEnc can have the header, but not a line of the length that it names.
func startsYEnc(line, rest []byte) bool {
	length := yEncLine(line)
	if length == 0 {
		return false
	}
	data, rest := cutLine(rest)
	if bytes.HasPrefix(data, []byte("=ypart ")) {
		data, rest = cutLine(rest)
	}
	return isYEncLine(data, rest, length)
}

// startsUU reports whether line is the header of a uuencoded file, such as
// "begin 644 name", and a line of data follows.
func startsUU(line, rest []byte) bool {
	mode, found := bytes.CutPrefix(line, []byte("begin "))
	if !found {
		return false
	}
	mode, _, found = bytes.Cut(mode, []byte(" "))
	if !found || len(mode) < 3 || len(mode) > 4 {
		return false
	}
	for _, c := range mode {
		if c < '0' || c > '7' {
			return false
		}
	}
	data, _ := cutLine(rest)
	return isUULine(data)
}

// isUULine reports whether a line is uuencoded data: its first character gives
// the number of bytes, and the length fits that, but for a checksum that some
// programs add.
func isUULine(line []byte) bool {
	if len(line) == 0 || line[0] <= ' ' || line[0] >= '`' {
		return false
	}
	length := 1 + (int(line[0]-' ')+2)/3*4
	if len(line) != length && len(line) != length+1 {
		return false
	}
	for _, c := range line {
		if c < ' ' || c > '`' {
			return false
		}
	}
	return true
}

// aroundBinary returns the lines of a body that are neither yEnc nor uuencode, as many
// as fit into limit bytes. Base64 stays, since it may be the text.
func aroundBinary(body []byte, limit int) []byte {
	var text []byte
	yEnc, uu := 0, false // yEnc is the length of a line of the data that is being read.
	for rest := body; len(rest) > 0; {
		from := rest
		var line []byte
		line, rest = cutLine(rest)
		switch {
		case startsYEnc(line, rest):
			yEnc = yEncLine(line)
			continue
		case startsUU(line, rest):
			uu = true
			continue
		case yEnc > 0 && bytes.HasPrefix(line, []byte("=yend ")):
			yEnc = 0
			continue
		case yEnc > 0 && (bytes.HasPrefix(line, []byte("=ypart ")) || isYEncLine(line, rest, yEnc)):
			continue
		case (uu || len(line) > 0 && line[0] == 'M') && isUULine(line):
			continue
		}
		from = from[:len(from)-len(rest)]
		if len(text)+len(from) > limit {
			break
		}
		text = append(text, from...)
	}
	return text
}

// base64Scan counts the lines of base64 in a body that hold no text and no
// signature.
type base64Scan struct {
	count int
	// left is how many characters may still be decoded.
	left int
	// signature says that the next run is a PGP signature.
	signature bool
	// signatures counts the lines of signatures.
	signatures int

	// width is the length of each line of a run of short ones, and 0 in another run.
	width        int
	run          []byte // From the first line of the run to the end of the body.
	size         int    // The size of the run in bytes.
	lines        int
	upper, lower bool
}

// add takes the next line, without blanks at its end. from is the body from that line
// on.
func (b *base64Scan) add(line, from []byte) {
	long := len(line) >= minBase64Line
	if b.width > 0 && len(line) != b.width {
		b.end()
	}
	short := !long && (b.lines == 0 || b.width > 0) // The run has short lines, or would.
	if len(line) == 0 || short && len(line) < minShortLine {
		b.end()
		return
	}
	upper, lower, ok := isBase64(line)
	// Only the last line of a file ends in "=". A list of checksums has it in each.
	if !ok || short && (line[len(line)-1] == '=' || len(line)%4 != 0) {
		b.end()
		return
	}
	if b.lines == 0 {
		b.run = from
		if short {
			b.width = len(line)
		}
	}
	b.lines += 1 + (len(line)-1)/fullBase64Line
	b.size = len(b.run) - len(from) + len(line)
	b.upper, b.lower = b.upper || upper, b.lower || lower
	if !long && !short {
		b.end() // Only the last line of a run is shorter.
	}
}

// end ends the run, and counts its lines if they hold a binary.
func (b *base64Scan) end() {
	if b.lines == 0 {
		return
	}
	run, lines := b.run[:b.size], b.lines
	mixed, signature, width := b.upper && b.lower, b.signature, b.width
	b.run, b.size, b.lines, b.upper, b.lower, b.signature, b.width = nil, 0, 0, false, false, false, 0
	least := minBase64Run
	if width > 0 {
		least = minShortRun
	}
	// Lists of checksums and of genes have letters of one case.
	if lines < least || !mixed || width > 0 && !bytes.ContainsAny(run, "+/") {
		return
	}
	if width > 0 {
		lines = (lines*width + usualBase64Line - 1) / usualBase64Line
	}
	if (signature || isPKCS7(run)) && b.signatures+lines <= maxSignatureLines {
		b.signatures += lines
		return
	}
	if b.isBinary(run) {
		b.count += lines
	}
}

// base64Value has the value of each character of base64, and notBase64 for the
// others.
var base64Value = func() (values [256]byte) {
	for i := range values {
		values[i] = notBase64
	}
	for i, c := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/") {
		values[c] = byte(i)
	}
	return values
}()

const notBase64 = 0xFF

// isBase64 reports whether a line has only characters of base64, with at most two
// "=" at the end, and whether it has letters of either case.
func isBase64(line []byte) (upper, lower, ok bool) {
	for range 2 {
		line = bytes.TrimSuffix(line, []byte("="))
	}
	for _, c := range line {
		value := base64Value[c]
		if value == notBase64 {
			return false, false, false
		}
		upper = upper || value < 26
		lower = lower || value >= 26 && value < 52
	}
	return upper, lower, len(line) > 0
}

// signedData is the object identifier that a PKCS #7 signature, as S/MIME has it,
// begins with (RFC 5652 section 5.1).
var signedData = []byte{0x06, 0x09, 0x2A, 0x86, 0x48, 0x86, 0xF7, 0x0D, 0x01, 0x07, 0x02}

// isPKCS7 reports whether base64 holds a PKCS #7 signature.
func isPKCS7(run []byte) bool {
	var start [24]byte
	n := 0
	decodeBase64(run[:min(len(run), 32)], func(b byte) bool {
		start[n] = b
		n++
		return n < len(start)
	})
	return start[0] == 0x30 && bytes.Contains(start[:n], signedData)
}

// isBinary reports whether base64 holds something else than text. In compressed
// data every tenth byte is a control character that no text has, whatever its
// character set. UTF-16 looks like a binary. After maxDecoded characters
// nothing counts as one.
func (b *base64Scan) isBinary(run []byte) bool {
	run = run[:min(len(run), b.left)]
	const enough = 4096 // Bytes that tell.
	size, controls := 0, 0
	above := func() bool { return controls*50 > size }
	read := decodeBase64(run, func(c byte) bool {
		size++
		if c < ' ' && textControls&(1<<c) == 0 {
			controls++
		}
		return size%enough != 0 || !above()
	})
	b.left -= read
	return above()
}

// textControls has a bit for each control character that texts have: tab, line
// feed, vertical tab, form feed, carriage return, and the three that switch
// between East Asian character sets.
const textControls uint32 = 1<<'\t' | 1<<'\n' | 1<<'\v' | 1<<'\f' | 1<<'\r' | 1<<0x0E | 1<<0x0F | 1<<0x1B

// decodeBase64 gives take the bytes of base64 until it returns false, and returns
// how many characters it read. A "=" ends a group of characters, but not the data.
func decodeBase64(encoded []byte, take func(byte) bool) (read int) {
	var bits uint32
	count := 0
	for i, c := range encoded {
		value := base64Value[c]
		if value == notBase64 {
			if c == '=' {
				count = 0
			}
			continue
		}
		bits = bits<<6 | uint32(value)
		if count++; count == 1 {
			continue
		}
		if !take(byte(bits >> (8 - 2*count))) {
			return i + 1
		}
		count %= 4
	}
	return len(encoded)
}
