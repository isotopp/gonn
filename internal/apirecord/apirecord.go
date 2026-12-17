// Package apirecord guards what a version of a JSON interface promises. Tests
// use it, and nothing else.
//
// The record of each interface is a text file beside this one. The test of
// the interface makes the same list from the code, and Compare says where the
// two differ and what that means under ADR 0001 (versions of interfaces and
// apps): what is gone or different breaks the promise, and what is new has to
// be recorded.
//
// A record has a section for each call, whose line begins at the margin, and
// one for the errors. Below it, indented, each line is an entry with its
// value after the last ": ". Lines with # are comments.
//
//	PUT /readers/api/v1/subscriptions
//	  request: object, required
//	  request.version: string, required
//	  answer: 200, object
//
// A path names a field as in JavaScript: groups[] is each element of groups,
// and {} each value of an object with any names.
package apirecord

import (
	"cmp"
	"encoding"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Record is what an interface promises, in the order of the file.
type Record []Entry

// Entry is a line of a record. The line of a section has only the section.
type Entry struct{ Section, Name, Value string }

func (e Entry) String() string {
	if e.Name == "" {
		return e.Section
	}
	return e.Section + " | " + e.Name + ": " + e.Value
}

// The ends of the values of fields.
const (
	required   = ", required"
	mayMissing = ", may be missing"
)

// Parse reads a record.
func Parse(text string) (Record, error) {
	var record Record
	seen := make(map[Entry]bool)
	section := ""
	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimRight(line, "\n")
		content := strings.TrimSpace(line)
		if content == "" || strings.HasPrefix(content, "#") {
			continue
		}
		var entry Entry
		if content == line {
			section = content
			entry.Section = section
		} else {
			at := strings.LastIndex(content, ": ")
			if section == "" || at <= 0 {
				return nil, fmt.Errorf("line %d: expected a section, or an entry of one with a value: %q", number, line)
			}
			entry = Entry{section, content[:at], content[at+2:]}
		}
		key := Entry{Section: entry.Section, Name: entry.Name}
		if seen[key] {
			return nil, fmt.Errorf("line %d: %s is there twice", number, key)
		}
		seen[key] = true
		record = append(record, entry)
	}
	return record, nil
}

// Check compares the record in a file with the code, and returns a message
// for each difference.
func Check(path string, code Record) ([]string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	recorded, err := Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return Compare("internal/apirecord/"+filepath.Base(path), recorded, code), nil
}

// Compare returns a message for each difference between a record, which file
// names, and the code.
func Compare(file string, recorded, code Record) []string {
	promised, present := recorded.values(), code.values()
	var problems []string
	broken := func(what string) {
		problems = append(problems, "breaks the version: "+what+"\n\tAuthors of clients rely on this. By ADR 0001 (versions of interfaces and apps; see AGENTS.md) "+
			"the change needs a new version of the interface, and the operator's approval before it is built. Do not change the record instead.")
	}
	gone := make(map[string]bool)
	for _, entry := range recorded {
		value, found := present[entry.key()]
		switch {
		case gone[entry.Section]:
			// The message for the call says it all.
		case !found:
			gone[entry.Section] = entry.Name == ""
			broken("gone: " + entry.String())
		case value != entry.Value:
			broken("changed: " + entry.String() + "\n\tto: " + value)
		}
	}
	for _, entry := range code {
		if _, found := promised[entry.key()]; found {
			continue
		}
		if _, known := promised[parent(entry)]; known && strings.HasPrefix(entry.Name, "request") && strings.HasSuffix(entry.Value, required) {
			broken("newly required: " + entry.String())
			continue
		}
		line := entry.Section
		if entry.Name != "" {
			line = "  " + entry.Name + ": " + entry.Value + "\n\tbelow " + entry.Section
		}
		problems = append(problems, "not recorded: "+entry.String()+
			"\n\tAn addition keeps the version, but is a promise from now on. If it is meant, describe it in the reference page and add to "+file+"\n\t"+line)
	}
	return problems
}

func (e Entry) key() Entry { return Entry{Section: e.Section, Name: e.Name} }

func (r Record) values() map[Entry]string {
	values := make(map[Entry]string, len(r))
	for _, entry := range r {
		values[entry.key()] = entry.Value
	}
	return values
}

// parent is the key of what a field is in: an object, the body, or the call.
func parent(e Entry) Entry {
	return Entry{Section: e.Section, Name: e.Name[:max(0, strings.LastIndexByte(e.Name, '.'))]}
}

// Field is a part of a JSON value, or with an empty path the whole value.
type Field struct {
	Path string
	// Type is what it is, such as "string or null".
	Type string
	// Omitted says that gonn leaves the field out when it is empty.
	Omitted bool
}

// Errors is the section for the errors of an interface.
const Errors = "errors"

// Error returns the entry of an error: its status, under its code, or under
// its text in quotes for an interface whose errors have no code.
func Error(name string, status int) Entry {
	return Entry{Errors, name, strconv.Itoa(status)}
}

// Answer returns the entries of an answer, under a name that begins with
// "answer".
func Answer(section, name string, status int, fields []Field) Record {
	var record Record
	for _, field := range fields {
		value := field.Type
		if field.Path == "" {
			value = fmt.Sprintf("%d, %s", status, value)
		}
		if field.Omitted {
			value += mayMissing
		}
		record = append(record, Entry{section, name + field.Path, value})
	}
	return record
}

// Request returns the entries of a request's body. needed tells of each field
// whether a request without it is refused, which its type does not say.
func Request(section string, fields []Field, needed func(path string) bool) Record {
	var record Record
	for _, field := range fields {
		value := field.Type
		switch {
		case strings.HasSuffix(field.Path, "]") || strings.HasSuffix(field.Path, "}"):
			// An element is neither.
		case field.Path == "" || needed(field.Path):
			value += required
		default:
			value += mayMissing
		}
		record = append(record, Entry{section, "request" + field.Path, value})
	}
	return record
}

// Fields returns the parts of the JSON that encoding/json makes of a type, or
// reads into it. special describes the types that do this themselves. It is
// an error if a type does not tell what the JSON is.
func Fields(t reflect.Type, special map[reflect.Type]string) ([]Field, error) {
	w := walk{special: special, open: make(map[reflect.Type]string)}
	err := w.add("", t, false)
	return w.fields, err
}

type walk struct {
	special map[reflect.Type]string
	fields  []Field
	// open has the paths of the structs around the present one. One of them
	// inside itself is not described again.
	open map[reflect.Type]string
}

func (w *walk) add(path string, t reflect.Type, omitted bool) error {
	orNull := ""
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
		if !omitted {
			orNull = " or null"
		}
	}
	note := func(what string) { w.fields = append(w.fields, Field{path, what + orNull, omitted}) }
	unknown := func() error { return fmt.Errorf("the field %q has the type %v, whose JSON is not known", path, t) }

	if what, ok := w.special[t]; ok {
		note(what)
		return nil
	}
	switch t {
	case reflect.TypeFor[time.Time]():
		note("time")
		return nil
	case reflect.TypeFor[json.RawMessage]():
		note("any JSON")
		return nil
	}
	for _, own := range []reflect.Type{
		reflect.TypeFor[json.Marshaler](), reflect.TypeFor[json.Unmarshaler](),
		reflect.TypeFor[encoding.TextMarshaler](), reflect.TypeFor[encoding.TextUnmarshaler](),
	} {
		if reflect.PointerTo(t).Implements(own) {
			return unknown()
		}
	}
	switch t.Kind() {
	case reflect.String:
		note("string")
	case reflect.Bool:
		note("true or false")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		note("integer")
	case reflect.Float32, reflect.Float64:
		note("number")
	case reflect.Array:
		note(fmt.Sprintf("array of %d", t.Len()))
		return w.add(path+"[]", t.Elem(), false)
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return unknown()
		}
		note("array")
		return w.add(path+"[]", t.Elem(), false)
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return unknown()
		}
		note("object with any names")
		return w.add(path+"{}", t.Elem(), false)
	case reflect.Struct:
		if outer, ok := w.open[t]; ok {
			note("object as " + cmp.Or(strings.TrimPrefix(outer, "."), "the whole"))
			return nil
		}
		note("object")
		w.open[t] = path
		defer delete(w.open, t)
		return w.addStruct(path, t)
	default:
		return unknown()
	}
	return nil
}

// addStruct adds the fields of a struct, and those of one embedded in it as
// its own.
func (w *walk) addStruct(path string, t reflect.Type) error {
	for field := range t.Fields() {
		tag := field.Tag.Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if tag == "-" {
			continue
		}
		if field.Anonymous && name == "" && field.Type.Kind() == reflect.Struct {
			if err := w.addStruct(path, field.Type); err != nil {
				return err
			}
			continue
		}
		if !field.IsExported() {
			continue
		}
		if name == "" {
			name = field.Name
		}
		omitted := false
		for option := range strings.SplitSeq(options, ",") {
			switch option {
			case "":
			case "omitempty", "omitzero":
				omitted = true
			default:
				return fmt.Errorf("the field %q has the unknown option %q", path+"."+name, option)
			}
		}
		if err := w.add(path+"."+name, field.Type, omitted); err != nil {
			return err
		}
	}
	return nil
}
