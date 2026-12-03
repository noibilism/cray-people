package files

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
)

// Form is a parsed multipart request: bounded text fields and at most one file.
type Form struct {
	Fields   map[string]string
	FileName string
	File     []byte // nil when absent
}

// FormSpec bounds a multipart parse.
type FormSpec struct {
	FileField string
	MaxFile   int64
	MaxField  int64            // default byte cap of a text field
	FieldMax  map[string]int64 // per field override
	Allowed   map[string]bool  // text fields accepted; others are returned in Unknown
	MaxParts  int
}

// ErrTooLarge is returned when the file part exceeds MaxFile.
var ErrTooLarge = errors.New("files: upload too large")

// ErrNotMultipart is returned when the request is not multipart/form-data.
var ErrNotMultipart = errors.New("files: multipart/form-data required")

// ParseForm reads r as multipart with hard limits. Unknown text field names are
// collected in unknown (their values are discarded) so callers can reject them.
func ParseForm(r *http.Request, spec FormSpec) (form *Form, unknown []string, err error) {
	mt, _, perr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if perr != nil || mt != "multipart/form-data" {
		return nil, nil, ErrNotMultipart
	}
	if spec.MaxParts == 0 {
		spec.MaxParts = 24
	}
	if spec.MaxField == 0 {
		spec.MaxField = 4096
	}
	// The web framework parses multipart bodies when the request wrapper is first created, so by
	// the time a handler runs the form is usually already parsed. Read it when it is, stream otherwise.
	if r.MultipartForm != nil {
		return fromParsed(r.MultipartForm, spec)
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, ErrNotMultipart
	}
	form = &Form{Fields: map[string]string{}}
	for i := 0; ; i++ {
		if i >= spec.MaxParts {
			return nil, nil, errors.New("files: too many parts")
		}
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return nil, nil, ErrTooLarge
			}
			return nil, nil, err
		}
		name := p.FormName()
		if p.FileName() != "" || name == spec.FileField {
			if name != spec.FileField || form.File != nil {
				_ = p.Close()
				return nil, nil, errors.New("files: unexpected file part")
			}
			form.FileName = p.FileName()
			b, err := io.ReadAll(io.LimitReader(p, spec.MaxFile+1))
			_ = p.Close()
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					return nil, nil, ErrTooLarge
				}
				return nil, nil, err
			}
			if int64(len(b)) > spec.MaxFile {
				return nil, nil, ErrTooLarge
			}
			if b == nil {
				b = []byte{}
			}
			form.File = b
			continue
		}
		limit := spec.MaxField
		if v, ok := spec.FieldMax[name]; ok {
			limit = v
		}
		b, err := io.ReadAll(io.LimitReader(p, limit+1))
		_ = p.Close()
		if err != nil {
			return nil, nil, err
		}
		if !spec.Allowed[name] {
			unknown = append(unknown, name)
			continue
		}
		if int64(len(b)) > limit {
			return nil, nil, errors.New("files: field too large: " + name)
		}
		if _, dup := form.Fields[name]; dup {
			return nil, nil, errors.New("files: duplicate field: " + name)
		}
		form.Fields[name] = strings.TrimSpace(string(b))
	}
	return form, unknown, nil
}

// fromParsed applies the same limits to a form the framework already parsed.
func fromParsed(mf *multipart.Form, spec FormSpec) (*Form, []string, error) {
	if len(mf.Value)+len(mf.File) > spec.MaxParts {
		return nil, nil, errors.New("files: too many parts")
	}
	form := &Form{Fields: map[string]string{}}
	var unknown []string
	names := make([]string, 0, len(mf.Value))
	for name := range mf.Value {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		vals := mf.Value[name]
		if !spec.Allowed[name] || name == spec.FileField {
			unknown = append(unknown, name)
			continue
		}
		if len(vals) != 1 {
			return nil, nil, errors.New("files: duplicate field: " + name)
		}
		limit := spec.MaxField
		if v, ok := spec.FieldMax[name]; ok {
			limit = v
		}
		if int64(len(vals[0])) > limit {
			return nil, nil, errors.New("files: field too large: " + name)
		}
		form.Fields[name] = strings.TrimSpace(vals[0])
	}
	for name, hs := range mf.File {
		if name != spec.FileField || len(hs) != 1 {
			return nil, nil, errors.New("files: unexpected file part")
		}
		h := hs[0]
		if h.Size > spec.MaxFile {
			return nil, nil, ErrTooLarge
		}
		f, err := h.Open()
		if err != nil {
			return nil, nil, err
		}
		b, err := io.ReadAll(io.LimitReader(f, spec.MaxFile+1))
		_ = f.Close()
		if err != nil {
			return nil, nil, err
		}
		if int64(len(b)) > spec.MaxFile {
			return nil, nil, ErrTooLarge
		}
		if b == nil {
			b = []byte{}
		}
		form.FileName = h.Filename
		form.File = b
	}
	return form, unknown, nil
}
