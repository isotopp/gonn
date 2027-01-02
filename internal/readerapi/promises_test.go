package readerapi

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/isotopp/gonn/internal/apirecord"
)

// Promises lists what the interface promises, from its registered calls and
// their types. needed tells whether a call refuses a request without a field.
func Promises(api http.Handler, needed func(pattern, path string) bool) (apirecord.Record, error) {
	var record apirecord.Record
	for _, call := range api.(*service).calls {
		method, path, _ := strings.Cut(call.pattern, " ")
		section := method + " " + strings.TrimSuffix(Prefix, "/") + path
		record = append(record, apirecord.Entry{Section: section})
		if call.in != reflect.TypeFor[none]() {
			fields, err := fieldsOf(call.in)
			if call.in == reflect.TypeFor[userSettings]() {
				// null removes the setting.
				fields, err = settingsFields(reflect.TypeFor[*postIdentity]())
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", section, err)
			}
			record = append(record, apirecord.Request(section, fields, func(path string) bool { return needed(call.pattern, path) })...)
		}
		answers, err := answersOf(section, call.out)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", section, err)
		}
		record = append(record, answers...)
	}

	fields, err := fieldsOf(reflect.TypeFor[errorAnswer]())
	if err != nil {
		return nil, err
	}
	record = append(record, apirecord.Entry{Section: apirecord.Errors})
	for _, field := range fields[1:] {
		value := field.Type
		if field.Omitted {
			value += ", may be missing"
		}
		record = append(record, apirecord.Entry{Section: apirecord.Errors, Name: "answer" + field.Path, Value: value})
	}
	for code := range errorCodes {
		record = append(record, apirecord.Error(errorCode(code).String(), errorCode(code).status()))
	}
	return record, nil
}

// answersOf lists what replyWith makes of a type.
func answersOf(section string, t reflect.Type) (apirecord.Record, error) {
	plain := func(status int, what string) (apirecord.Record, error) {
		return apirecord.Answer(section, "answer", status, []apirecord.Field{{Type: what}}), nil
	}
	body := func(name string, t reflect.Type) (apirecord.Record, error) {
		fields, err := fieldsOf(t)
		return apirecord.Answer(section, name, http.StatusOK, fields), err
	}
	switch t {
	case reflect.TypeFor[nothing](), reflect.TypeFor[loggedOut]():
		return plain(http.StatusNoContent, "no body")
	case reflect.TypeFor[data]():
		return plain(http.StatusOK, "a file and no JSON")
	case reflect.TypeFor[userSettings]():
		fields, err := settingsFields(reflect.TypeFor[postIdentity]())
		return apirecord.Answer(section, "answer", http.StatusOK, fields), err
	case reflect.TypeFor[groupsAnswer]():
		var forms groupsAnswer
		record, err := body("answer", reflect.TypeOf(forms.subscribed).Elem())
		if err != nil {
			return nil, err
		}
		all, err := body("answer with all=1", reflect.TypeOf(forms.all).Elem())
		return append(record, all...), err
	}
	if t.Implements(reflect.TypeFor[http.Handler]()) {
		return nil, fmt.Errorf("the type %v writes its own answer, so describe it here", t)
	}
	return body("answer", t)
}

func fieldsOf(t reflect.Type) ([]apirecord.Field, error) {
	return apirecord.Fields(t, map[reflect.Type]string{reflect.TypeFor[numbers](): "integer or [first, last]"})
}

// settingsFields are those of userSettings, with the one setting that gonn
// looks into.
func settingsFields(identity reflect.Type) ([]apirecord.Field, error) {
	fields, err := fieldsOf(reflect.TypeFor[userSettings]())
	if err != nil {
		return nil, err
	}
	known, err := fieldsOf(identity)
	for _, field := range known {
		field.Omitted = field.Path == ""
		field.Path = "." + postIdentitySetting + field.Path
		fields = append(fields, field)
	}
	return fields, err
}
