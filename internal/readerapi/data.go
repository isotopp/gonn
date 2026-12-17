package readerapi

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// data is a result made from an article. Articles come from anybody, and the
// apps where passwords are typed have the same origin, so its headers let a
// browser take it only as data: run nothing in it, load nothing from it,
// guess no other type, and put it on no page of another site.
//
// An article does not change, but it can be cancelled, and the reader can
// lose the access to it. So the browser may keep the reply, but asks each
// time whether it is still good. By then the call has run and found the
// article again; only the body is saved.
type data struct {
	contentType string
	// disposition is the value of Content-Disposition, or empty.
	disposition string
	body        []byte
}

func (d data) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256(d.body)
	tag := `"` + base64.RawURLEncoding.EncodeToString(sum[:16]) + `"`
	header := w.Header()
	header.Set("Cache-Control", "private, no-cache")
	header.Set("ETag", tag)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Content-Type", d.contentType)
	if d.disposition != "" {
		header.Set("Content-Disposition", d.disposition)
	}
	if matchesTag(r, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	header.Set("Content-Length", strconv.Itoa(len(d.body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(d.body)
}

// matchesTag reports whether the browser has the reply with a tag already
// (RFC 9110 section 13.1.2). gonn's tags contain no comma.
func matchesTag(r *http.Request, tag string) bool {
	for _, value := range r.Header.Values("If-None-Match") {
		for known := range strings.SplitSeq(value, ",") {
			if strings.TrimPrefix(strings.TrimSpace(known), "W/") == tag {
				return true
			}
		}
	}
	return false
}

// isImage reports whether content is an image that a browser may show, and
// of the type its sender claims. SVG is not one, as it can hold scripts.
func isImage(mediaType string, content []byte) bool {
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return http.DetectContentType(content) == mediaType
	}
	return false
}

// downloadName is the name to save an attachment under. It leaves out
// control characters and those that change the direction of writing, with
// which "exe.jpg" can stand at the end of the name of a program.
func downloadName(name string, part int) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, name)
	if strings.Trim(name, ". ") == "" {
		return "part-" + strconv.Itoa(part)
	}
	return name
}

// fileNameParameters gives the parameters of Content-Disposition with a file
// name (RFC 6266 section 4.3). A name that a quoted string cannot safely
// hold is there a second time, in the encoding of RFC 8187, which browsers
// prefer.
func fileNameParameters(name string) string {
	plain := strings.Map(func(r rune) rune {
		// Some browsers undo "%41" in the plain form (RFC 6266 appendix D).
		if r < ' ' || r > '~' || strings.ContainsRune(`"\%`, r) {
			return '_'
		}
		return r
	}, name)
	parameters := `; filename="` + plain + `"`
	if plain == name {
		return parameters
	}
	var encoded strings.Builder
	for _, c := range []byte(name) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			encoded.WriteByte(c)
			continue
		}
		const digits = "0123456789ABCDEF"
		encoded.Write([]byte{'%', digits[c>>4], digits[c&15]})
	}
	return parameters + "; filename*=UTF-8''" + encoded.String()
}
