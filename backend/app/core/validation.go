package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"
	contractshttp "github.com/goravel/framework/contracts/http"
)

var (
	validate     *validator.Validate
	validateOnce sync.Once
	slugRe       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,38}[a-z0-9])$`)
)

func v() *validator.Validate {
	validateOnce.Do(func() {
		validate = validator.New(validator.WithRequiredStructEnabled())
		validate.RegisterTagNameFunc(func(f reflect.StructField) string {
			name := strings.SplitN(f.Tag.Get("json"), ",", 2)[0]
			if name == "-" || name == "" {
				return f.Name
			}
			return name
		})
		_ = validate.RegisterValidation("slug", func(fl validator.FieldLevel) bool { return slugRe.MatchString(fl.Field().String()) })
		_ = validate.RegisterValidation("notblank", func(fl validator.FieldLevel) bool { return strings.TrimSpace(fl.Field().String()) != "" })
	})
	return validate
}

// IsSlug reports whether s is a valid tenant slug.
func IsSlug(s string) bool { return slugRe.MatchString(s) }

// MaxJSONBytes is the default JSON body cap used by DecodeJSON.
const MaxJSONBytes = 1 << 20

// DecodeJSON strictly decodes the request body into dst: JSON content type
// required, unknown fields rejected, trailing data rejected, size capped.
func DecodeJSON(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	return DecodeJSONRequest(r, dst)
}

// DecodeJSONRequest is DecodeJSON on a plain request.
func DecodeJSONRequest(r *http.Request, dst any) error {
	if r.Body == nil || r.Body == http.NoBody {
		return ErrBadRequest("Request body is required")
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return ErrUnsupportedMedia()
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxJSONBytes+1))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return ErrPayloadTooLarge()
		}
		return ErrBadRequest("Could not read request body")
	}
	if len(raw) > MaxJSONBytes {
		return ErrPayloadTooLarge()
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return ErrBadRequest("Request body is required")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return jsonDecodeError(err)
	}
	if dec.More() {
		return ErrBadRequest("Request body must contain a single JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return ErrBadRequest("Request body must contain a single JSON object")
	}
	return nil
}

func jsonDecodeError(err error) error {
	var ute *json.UnmarshalTypeError
	var se *json.SyntaxError
	switch {
	case errors.As(err, &se):
		return ErrBadRequest("Malformed JSON")
	case errors.As(err, &ute):
		return ErrValidation(map[string]string{ute.Field: "has the wrong type"})
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return ErrValidation(map[string]string{name: "is not a known field"})
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return ErrBadRequest("Malformed JSON")
	}
	return ErrBadRequest("Invalid request body")
}

// Bind decodes strictly and validates struct tags (`validate:"required,email"`).
func Bind(ctx contractshttp.Context, dst any) error {
	if err := DecodeJSON(ctx, dst); err != nil {
		return err
	}
	if err := checkStrings(reflect.ValueOf(dst), 0); err != nil {
		return err
	}
	return Validate(dst)
}

// Validate validates a struct and maps failures to a 422 with per-field messages.
func Validate(dst any) error {
	err := v().Struct(dst)
	if err == nil {
		return nil
	}
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) {
		return ErrBadRequest("Invalid request")
	}
	fields := map[string]string{}
	for _, fe := range ve {
		name := strings.TrimPrefix(fe.Namespace(), reflect.TypeOf(dst).Elem().Name()+".")
		fields[name] = fieldMessage(fe)
	}
	return ErrValidation(fields)
}

func fieldMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required", "notblank":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "min":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at least %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at most %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at most %s", fe.Param())
	case "oneof":
		return "must be one of: " + strings.ReplaceAll(fe.Param(), " ", ", ")
	case "uuid", "uuid4":
		return "must be a valid UUID"
	case "slug":
		return "must be 3-40 lowercase letters, digits or hyphens"
	case "len":
		return fmt.Sprintf("must be exactly %s characters", fe.Param())
	}
	return "is invalid"
}

// checkStrings rejects NUL bytes and invalid UTF-8 in any string reachable from v.
// Postgres refuses both and would otherwise answer 500.
func checkStrings(v reflect.Value, depth int) error {
	if depth > 8 {
		return nil
	}
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface:
		if !v.IsNil() {
			return checkStrings(v.Elem(), depth+1)
		}
	case reflect.String:
		if s := v.String(); strings.ContainsRune(s, 0) || !utf8.ValidString(s) {
			return ErrValidation(map[string]string{"body": "contains invalid characters"})
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				if err := checkStrings(v.Field(i), depth+1); err != nil {
					return err
				}
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := checkStrings(v.Index(i), depth+1); err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if err := checkStrings(k, depth+1); err != nil {
				return err
			}
			if err := checkStrings(v.MapIndex(k), depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}
