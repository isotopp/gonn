package moderators_test

import (
	"bytes"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/submission"
)

// FuzzMail checks that a post can add no field to the mail to a moderator beside
// its own in plain form, and none at all in wrapped form.
func FuzzMail(f *testing.F) {
	const head = "From: A <a@example.org>\r\nNewsgroups: local.mod\r\n"
	for _, extra := range []string{"Subject: x\r\n", "Subject: =?utf-8?q?a=0D=0ABcc:_b@example.org?=\r\n",
		"Subject: x\r\nReply-To: =?utf-8?q?x=0D=0ABcc?= <b@example.org>\r\n", "Subject: x\r\nTo: c@example.org\r\nX-Original-From: d@example.org\r\n",
		"Subject: x\r\nReply-To:\r\n \"a\\\r\n b\" <c@example.org>\r\n"} {
		f.Add([]byte(head + extra + "\r\nbody\r\n"))
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, raw []byte) {
		proto, err := article.CompletePost(raw, "news.example.net", now)
		if err != nil {
			return
		}
		for _, form := range []groups.Submission{groups.SubmissionWrapped, groups.SubmissionPlain} {
			text := moderators.Mail(groups.Group{Name: "local.mod", Moderated: true, Submission: form}, "gonn@example.net", "mod@example.net",
				"news.example.net", proto.Raw, proto.Parsed.Headers, now)
			header, body, found := bytes.Cut(text, []byte("\r\n\r\n"))
			if !found || strings.Count(string(header), "\n") != strings.Count(string(header), "\r\n") ||
				strings.Count(string(header), "\r") != strings.Count(string(header), "\r\n") {
				t.Fatalf("%s: header %q", form, header)
			}
			var names []string
			for line := range strings.SplitSeq(string(header), "\r\n") {
				if line != "" && line[0] != ' ' && line[0] != '\t' {
					name, _, _ := strings.Cut(line, ":")
					names = append(names, name)
				}
			}
			message, err := mail.ReadMessage(bytes.NewReader(text))
			if err != nil {
				t.Fatalf("%s: %v in %q", form, err, text)
			}
			if from, err := message.Header.AddressList("From"); err != nil || len(from) != 1 || from[0].Address != "gonn@example.net" {
				t.Errorf("%s: From %v, %v", form, from, err)
			}
			if form == groups.SubmissionWrapped {
				want := []string{"From", "To", "Subject", "Date", "Message-ID", "Reply-To", "MIME-Version", "Content-Type", "Content-Transfer-Encoding"}
				if !slices.Equal(names, want) {
					t.Errorf("fields %q", names)
				}
				continue
			}
			if _, post, _ := bytes.Cut(proto.Raw, []byte("\r\n\r\n")); !bytes.Equal(post, body) {
				t.Errorf("body %q, want %q", body, post)
			}
			for _, name := range []string{"From", "Reply-To", "X-Original-From"} {
				if n := len(message.Header[name]); n != 1 && name == "From" || n > 1 {
					t.Errorf("%d fields %s in %q", n, name, header)
				}
			}
		}
	})
}

// FuzzList checks that every address of a list that is read can be used.
func FuzzList(f *testing.F) {
	f.Add([]byte(moderators.Default), "de.comp.lang.go")
	f.Add([]byte("a.*,!a.b:%s@example.org\n"), "a.b")
	f.Fuzz(func(t *testing.T, data []byte, group string) {
		list, err := moderators.Parse(data)
		if err != nil {
			return
		}
		if address, err := list.Address(group); err == nil && submission.CheckAddress(address) != nil {
			t.Errorf("address %q", address)
		}
	})
}
