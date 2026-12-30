package control

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const (
	// MaxValues is the size in bytes to which the old and the new values of a change are
	// cut, each.
	MaxValues = 500
	// wholeList is the size in bytes up to which a list is shown whole.
	wholeList = 100
)

// Value is a part of what an action changes, as it was before or is after it.
type Value struct {
	// Name may be empty if the thing has only this value.
	Name, Text string
	// List is set for a text with commas between its items. Of a long one, only what was
	// added and removed is shown.
	List bool
	// Secret is set for a password or what stands for one. That it changed is shown, and
	// never the text.
	Secret bool
}

type changeKey struct{}

// change is what an action replaced, for its entry in the journal.
type change struct{ action, old, new string }

// CollectChange returns a context for running req, in which NoteChange notes what it
// changes.
func CollectChange(ctx context.Context, req Request) context.Context {
	return context.WithValue(ctx, changeKey{}, &change{action: described(req).Action})
}

// NoteChange notes the values of the thing that an action is about, before and after it.
// Those that stayed the same are left out. Nothing is noted for another action than the one
// that the entry describes, such as a part of it. If there was no such thing before, the
// arguments of the action say what it is, and nothing is noted either. Only the goroutine
// of the action calls it.
func NoteChange(ctx context.Context, action string, before, after []Value) {
	noted, ok := ctx.Value(changeKey{}).(*change)
	if !ok || noted.action != action || len(before) == 0 {
		return
	}
	noted.old, noted.new = Changed(before, after)
}

// NotedChange returns the old and the new values that were noted in ctx.
func NotedChange(ctx context.Context) (old, new string) {
	if noted, ok := ctx.Value(changeKey{}).(*change); ok {
		return noted.old, noted.new
	}
	return "", ""
}

// Changed returns the values that differ, as they were before and as they are after.
func Changed(before, after []Value) (old, new string) {
	var olds, news []string
	add := func(parts *[]string, name, text string) {
		switch {
		case name != "":
			text = name + "=" + Quoted(cut(text, MaxValues))
		case text == "":
			text = Quoted(text) // Or it would look as if it was not known.
		}
		*parts = append(*parts, text)
	}
	names := slices.Concat(before, after)
	for i, value := range names {
		same := func(other Value) bool { return other.Name == value.Name }
		if slices.ContainsFunc(names[:i], same) {
			continue
		}
		was, had := find(before, same)
		is, has := find(after, same)
		if was.Text == is.Text && had == has {
			continue
		}
		if value.Secret {
			// One that came or went did so with the rest.
			if was.Text != "" && is.Text != "" {
				add(&news, value.Name, "changed")
			}
			continue
		}
		if value.List && max(len(was.Text), len(is.Text)) > wholeList {
			was.Text, is.Text = listChange(was.Text, is.Text)
		}
		if had {
			add(&olds, value.Name, was.Text)
		}
		if has {
			add(&news, value.Name, is.Text)
		}
	}
	return cut(strings.Join(olds, " "), MaxValues), cut(strings.Join(news, " "), MaxValues)
}

func find(values []Value, is func(Value) bool) (Value, bool) {
	if i := slices.IndexFunc(values, is); i >= 0 {
		return values[i], true
	}
	return Value{}, false
}

// listChange returns what of a list went, and what came.
func listChange(before, after string) (removed, added string) {
	was, is := strings.Split(before, ","), strings.Split(after, ",")
	without := func(items, others []string) (left []string) {
		there := make(map[string]bool, len(others))
		for _, item := range others {
			there[strings.TrimSpace(item)] = true
		}
		for _, item := range items {
			if item = strings.TrimSpace(item); item != "" && !there[item] {
				left = append(left, item)
			}
		}
		return left
	}
	say := func(what string, items []string) string {
		if len(items) == 0 {
			return "nothing " + what
		}
		return fmt.Sprintf("%s %s", what, strings.Join(items, ","))
	}
	went, came := without(was, is), without(is, was)
	if len(went)+len(came) == 0 {
		return "another order", "the same in this order: " + after
	}
	return say("removed", went), say("added", came)
}
