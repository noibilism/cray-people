// Package clean rejects text that Postgres cannot store (NUL bytes) or that must never reach SQL
// patterns unescaped, so hostile input becomes a 422 instead of a 500.
package clean

import (
	"reflect"
	"strings"
	"unicode/utf8"

	"crayhr/app/core"
)

// Fields validates request text fields: no NUL bytes and valid UTF-8. The map key is the JSON field name.
func Fields(fields map[string]string) error {
	bad := map[string]string{}
	for k, v := range fields {
		if strings.ContainsRune(v, 0) || !utf8.ValidString(v) {
			bad[k] = "contains characters that are not allowed"
		}
	}
	if len(bad) > 0 {
		return core.ErrValidation(bad)
	}
	return nil
}

// Query validates a search or filter query string (max length, no NUL) and returns it trimmed.
func Query(name, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if len(v) > max {
		return "", core.ErrValidation(map[string]string{name: "is too long"})
	}
	if err := Fields(map[string]string{name: v}); err != nil {
		return "", err
	}
	return v, nil
}

// Struct validates every string, *string and []string field of a bound request (recursively through
// structs and pointers to structs). It is meant to run right after core.Bind so no handler can forget a field.
func Struct(v any) error {
	bad := map[string]string{}
	walk(reflect.ValueOf(v), "", bad)
	if len(bad) > 0 {
		return core.ErrValidation(bad)
	}
	return nil
}

func walk(v reflect.Value, name string, bad map[string]string) {
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.String:
		if s := v.String(); strings.ContainsRune(s, 0) || !utf8.ValidString(s) {
			bad[name] = "contains characters that are not allowed"
		}
	case reflect.Slice:
		for i := 0; i < v.Len() && i < 1000; i++ {
			walk(v.Index(i), name, bad)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			key := strings.Split(f.Tag.Get("json"), ",")[0]
			if key == "" || key == "-" {
				key = f.Name
			}
			if name != "" {
				key = name + "." + key
			}
			walk(v.Field(i), key, bad)
		}
	}
}
