package spamfilter

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spamrules"
)

const yEnc = "=ybegin line=128 size=20 name=a.bin\r\n)*+,-./0123456789:;<=\r\n=yend size=20\r\n"

// noise is n bytes that look compressed.
func noise(n int) []byte {
	random := rand.New(rand.NewPCG(1, 2))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(random.Uint32())
	}
	return data
}

// inLines breaks encoded data into lines of width characters.
func inLines(encoded string, width int) string {
	var out strings.Builder
	for len(encoded) > width {
		out.WriteString(encoded[:width] + "\r\n")
		encoded = encoded[width:]
	}
	return out.String() + encoded + "\r\n"
}

// base64Lines is data that makes n full lines of base64.
func base64Lines(data []byte, n int) string {
	for len(data) < n*57 {
		data = append(data, data...)
	}
	return inLines(base64.StdEncoding.EncodeToString(data[:n*57]), 76)
}

// uuLines is n full lines of uuencode.
func uuLines(n int) string {
	var out strings.Builder
	data := noise(n * 45)
	for line := range n {
		out.WriteByte('M')
		for i := range 15 {
			b := data[line*45+i*3:]
			for _, c := range []byte{b[0] >> 2, b[0]<<4&63 | b[1]>>4, b[1]<<2&63 | b[2]>>6, b[2] & 63} {
				if c == 0 {
					c = '`' - ' '
				}
				out.WriteByte(c + ' ')
			}
		}
		out.WriteString("\r\n")
	}
	return out.String()
}

func multipart(parts ...string) string {
	return "--b\r\n" + strings.Join(parts, "\r\n--b\r\n") + "\r\n--b--\r\n"
}

func TestBinaryForms(t *testing.T) {
	thai := []byte(strings.Repeat("สวัสดีชาวโลก นี่คือข้อความ\r\n", 9))
	latin1 := []byte(strings.Repeat("Gr\xfc\xdfe aus K\xf6ln, sch\xf6nes Wetter heute\r\n", 9))
	japanese := []byte(strings.Repeat("\x1b$B$3$s$K$A$O@$3&\x1b(B hello\r\n", 9))
	pkcs7 := append([]byte{0x30, 0x82, 0x20, 0x10}, signedData...)
	pkcs7 = append(pkcs7, noise(400*57)...)
	const jpeg = "Content-Type: image/jpeg\r\nContent-Transfer-Encoding: base64\r\n\r\n"
	pgp := func(lines int) string {
		return "-----BEGIN PGP SIGNATURE-----\r\nVersion: 1\r\n\r\n" + base64Lines(noise(100), lines) + "=abcd\r\n-----END PGP SIGNATURE-----\r\n"
	}
	for name, c := range map[string]struct {
		body  string
		hit   bool
		count int
	}{
		"text":                    {strings.Repeat("Some words, and a few more.\r\n", 500), false, 0},
		"empty":                   {"", false, 0},
		"yEnc":                    {"Look:\r\n" + yEnc, true, 0},
		"yEnc, full line":         {"=ybegin part=1 line=64 size=640 name=a b.bin\r\n=ypart begin=1 end=640\r\n" + strings.Repeat("\x9a", 64) + "\r\n", true, 0},
		"yEnc, escaped last byte": {"=ybegin line=64 size=640 name=a\r\n" + strings.Repeat("\x9a", 63) + "=@\r\n", true, 0},
		"about yEnc":              {"=ybegin line=128 size=123456 name=mybinary.dat\r\nis how it begins.\r\nThen the data.\r\n", false, 0},
		"uuencode":                {"begin 644 a.bin\r\n" + uuLines(1) + "`\r\nend\r\n", true, 0},
		"uuencode, short":         {"begin 0644 cat.txt\r\n#0V%T\r\n`\r\nend\r\n", true, 0},
		"about uuencode":          {"begin 644 days ago\r\nand it was good.\r\n", false, 0},
		"uuencode, 9 lines":       {uuLines(9), false, 0},
		"uuencode, 10 lines":      {uuLines(10), true, 0},
		"base64, 150 lines":       {base64Lines(noise(20000), 150), false, 150},
		"base64, 151 lines":       {base64Lines(noise(20000), 151), true, 151},
		"base64, a short last":    {base64Lines(noise(20000), 150) + "YWJjZA==\r\n", true, 151},
		"base64, long lines":      {inLines(base64.StdEncoding.EncodeToString(noise(20000)), 996), true, 268},
		"base64, one line":        {base64.StdEncoding.EncodeToString(noise(20000)), true, 267},
		"base64, two parts":       {multipart(jpeg+base64Lines(noise(9000), 80), jpeg+base64Lines(noise(9000), 80)), true, 160},
		"base64 as text/plain":    {multipart("Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n" + base64Lines(noise(20000), 200)), true, 200},
		"base64, not aligned":     {inLines(base64.StdEncoding.EncodeToString(noise(20000)), 75), true, 356},
		"text in base64":          {base64Lines([]byte("Many words, none of them binary.\r\n"), 1000), false, 0},
		"text, not aligned":       {inLines(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("Many words. "), 2000)), 75), false, 0},
		"Thai in base64":          {base64Lines(thai, 400), false, 0},
		"Latin-1 in base64":       {base64Lines(latin1, 400), false, 0},
		"Japanese in base64":      {base64Lines(japanese, 400), false, 0},
		"PGP signature":           {"Hello\r\n" + pgp(120), false, 0},
		"binary as PGP signature": {"Hello\r\n" + pgp(151), true, 151},
		"S/MIME signature":        {multipart("Hello", "Content-Type: application/pkcs7-signature\r\nContent-Transfer-Encoding: base64\r\n\r\n"+base64Lines(pkcs7, 120)), false, 0},
		"many signatures":         {strings.Repeat(pgp(100), 3), true, 200},
		"signature and binary":    {pgp(20) + base64Lines(noise(20000), 151), true, 151},
		"PGP message":             {"-----BEGIN PGP MESSAGE-----\r\n\r\n" + base64Lines(noise(20000), 151), true, 151},
		"checksums":               {strings.Repeat("d41d8cd98f00b204e9800998ecf8427ed41d8cd98f00b204e9800998ecf8427e\r\n", 300), false, 0},
		"short words":             {strings.Repeat("Word\r\n", 300), false, 0},
	} {
		got := scanBinary([]byte(c.body))
		count, limit, hit := got.count, got.limit, got.hit
		if hit != c.hit || count != c.count || hit && count > 0 != (limit == maxBase64Lines) {
			t.Errorf("%s: %d of %d, hit %t; want %d, %t", name, count, limit, hit, c.count, c.hit)
		}
	}
}

func TestBinaryGroups(t *testing.T) {
	settings := countless()
	settings.BinaryGroups = "local.files.*,!local.files.talk"
	f := New(settings)
	for groups, hit := range map[string]bool{
		"local.test":                       true,
		"alt.binaries.misc":                false,
		"local.binaries":                   false,
		"local.nobinaries":                 true,
		"local.files.misc":                 false,
		"local.files.talk":                 true,
		"local.files.misc,alt.binaries.x":  false,
		"alt.binaries.misc,local.test":     true,
		"local.files.misc,local.elsewhere": true,
	} {
		if got := f.Check(posted(t, groups, yEnc)); len(got.Hits) == 1 != hit {
			t.Errorf("%s: %+v; want a hit: %t", groups, got, hit)
		}
	}
}

// Whatever comes, the scan ends, and says the same again.
func FuzzScanBinary(f *testing.F) {
	for _, seed := range []string{"", yEnc, uuLines(12), base64Lines(noise(100), 160), "=ybegin line= size=\n", "begin 644 \n", "=\n==\n",
		"-----BEGIN PGP SIGNATURE-----\r\n" + base64Lines(noise(100), 6)} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		before := bytes.Clone(body)
		got := scanBinary(body)
		count, limit, hit := got.count, got.limit, got.hit
		if count < 0 || count > 0 && hit != (count > limit) {
			t.Errorf("%d of %d, hit %t", count, limit, hit)
		}
		if !bytes.Equal(before, body) {
			t.Error("the body changed")
		}
	})
}

// eightBit is noise in lines, as in the body of a yEnc article.
func eightBit(n int) string {
	return strings.NewReplacer("\r", "", "\n", "\r\n", "\x00", "").Replace(string(noise(n)))
}

func BenchmarkCheck(b *testing.B) {
	text := func(size int) string {
		return strings.Repeat("An ordinary line of text, as people write them in a newsgroup.\r\n", size/64)
	}
	encoded := base64Lines([]byte("An ordinary line of text, as people write them in a newsgroup.\r\n"), 1)
	settings := DefaultSettings()
	for _, c := range []struct{ name, body string }{
		{"text 2kB", text(2000)},
		{"text 100kB", text(100_000)},
		{"text in base64 2kB", strings.Repeat(encoded, 26)},
		{"text in base64 64kB", strings.Repeat(encoded, 840)},
		{"text in base64 100kB", strings.Repeat(encoded, 1282)},
		{"binary in base64 100kB", base64Lines(noise(75_000), 1282)},
		{"yEnc headers 100kB", strings.Repeat("=ybegin line=9 size=1\r\n", 4500)},
		{"text 64kB", text(64 << 10)},
		{"yEnc 64kB", "=ybegin line=128 size=65000 name=a.bin\r\n" + strings.Repeat("\x9a", 128) + "\r\n" + eightBit(64<<10)},
		{"yEnc without its header 64kB", eightBit(64 << 10)},
		{"Cyrillic 64kB", strings.Repeat("Обычная строка текста, как их пишут люди в группе новостей.\r\n", 585)},
	} {
		b.Run(fmt.Sprint(c.name), func(b *testing.B) {
			filter, candidate := New(settings), posted(b, "local.test", c.body)
			b.ReportAllocs()
			b.SetBytes(int64(len(candidate.Raw)))
			for b.Loop() {
				filter.Check(candidate)
			}
		})
	}
}

func TestUnusualBase64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString(noise(20_000)) // 351 lines of 76 characters.
	each := func(text, end string, n int) string {
		lines := strings.Split(strings.TrimSpace(text), "\r\n")
		for i := range lines {
			if i%n == n-1 {
				lines[i] += end
			}
		}
		return strings.Join(lines, "\r\n") + "\r\n"
	}
	// list has a line for each number.
	list := func(n int, line func(i int) string) string {
		var out strings.Builder
		for i := range n {
			out.WriteString(line(i) + "\r\n")
		}
		return out.String()
	}
	random := func(i, size int) string { return encoded[i*37%20_000:][:size] }
	names := []string{"getUserAccountInformation", "setDefaultCharacterEncoding", "src/main/java/ExampleParser", "HTMLDocumentBuilderFactory", "isAuthenticatedConnection"}
	for name, c := range map[string]struct {
		body string
		hit  bool
	}{
		"36 characters a line":       {inLines(encoded, 36), true},
		"20 characters a line":       {inLines(encoded, 20), true},
		"a blank at each fourth":     {each(inLines(encoded, 76), " ", 4), true},
		"blanks and tabs at each":    {each(inLines(encoded, 76), " \t ", 1), true},
		"short, with blanks":         {each(inLines(encoded, 36), " ", 3), true},
		"text, 36 characters a line": {inLines(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("Many words. ", 2000))), 36), false},

		"a small picture, 36 characters a line": {inLines(encoded[:11_000], 36), false},
		"a few lines":                           {strings.Repeat("Look at this:\r\n"+inLines(encoded[:9*36], 36)+"\r\n", 60), false},
		"names in a program":                    {list(1000, func(i int) string { return names[i%len(names)] }), false},
		"checksums in hexadecimal":              {list(1000, func(i int) string { return fmt.Sprintf("%032x", i*7919) }), false},
		"checksums in base64":                   {list(1000, func(i int) string { return random(i, 22) + "==" }), false},
		"addresses of a currency":               {list(1000, func(i int) string { return random(i, 33+i%2) }), false},
		"addresses of 34 characters":            {list(1000, func(i int) string { return random(i, 34) }), false},
		"identifiers of 24 characters":          {list(1000, func(i int) string { return strings.NewReplacer("+", "p", "/", "s").Replace(random(i, 24)) }), false},
		"a table of numbers":                    {list(1000, func(i int) string { return fmt.Sprintf("%024d", i) }), false},
		"a drawing":                             {list(1000, func(i int) string { return strings.Repeat("X", i%30) + strings.Repeat("o", 30-i%30) + "|" }), false},
		"signatures with blanks": {strings.Repeat("Hello\r\n", 3) + "-----BEGIN PGP SIGNATURE----- \r\n\r\n" + each(base64Lines(noise(100), 100), " ", 1) +
			"-----END PGP SIGNATURE-----\r\n" + base64Lines(noise(9000), 100), false},
	} {
		if got := scanBinary([]byte(c.body)); got.hit != c.hit {
			t.Errorf("%s: %+v; want a hit: %t", name, got, c.hit)
		}
	}
}

func BenchmarkUnusual(b *testing.B) {
	encoded := base64.StdEncoding.EncodeToString(noise(75_000))
	name := strings.Repeat("\r\n "+strings.Repeat("x", 70), 70)
	for _, c := range []struct {
		name string
		post post
	}{
		{"base64, 36 a line", post{body: inLines(encoded, 36)}},
		{"base64, 36 a line, another length each", post{body: strings.Repeat(encoded[:36]+"\r\n"+encoded[:35]+"\r\n", 1300)}},
		{"style 100kB", post{headers: "Content-Type: text/html\r\n", body: "<style>" + strings.Repeat("p { margin: 0 }\r\n", 6000) + "</style>"}},
		{"words of 25 letters", post{body: strings.Repeat("getUserAccountInformation\r\n", 3700)}},
		{"long fields", post{from: "Name" + name + " <a@example.net>", headers: "Injection-Info: news.example; x=\"" + name + "\"; posting-host=\"192.0.2.1\"\r\n", body: words}},
	} {
		b.Run(c.name, func(b *testing.B) {
			f := ruled(b, spamrules.Rule{Name: "from", Field: spamrules.From, Pattern: "casino"}, spamrules.Rule{Name: "host", Field: spamrules.Host, Pattern: "casino"})
			c.post.date = noon
			candidate := c.post.article(b)
			b.ReportAllocs()
			for b.Loop() {
				f.Check(candidate)
			}
		})
	}
}
