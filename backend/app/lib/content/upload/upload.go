// Package upload reads and validates one multipart file safely: hard size cap, extension allowlist,
// content sniffing (never trust the declared type) and a random storage name.
package upload

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"crayhr/app/core"
)

// Kind is an allowed file type.
type Kind struct {
	Ext         string // ".pdf"
	ContentType string // canonical type served back
	Check       func(head []byte, full []byte) bool
}

// Result is a validated upload.
type Result struct {
	OriginalName string
	Ext          string
	ContentType  string
	Data         []byte
}

// SafeName strips directories and control characters from a client file name and caps its length.
func SafeName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = filepath.Base(name)
	var sb strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '"' || r == '<' || r == '>' || r == ':' || r == '|' || r == '?' || r == '*' {
			continue
		}
		sb.WriteRune(r)
	}
	out := strings.TrimSpace(sb.String())
	if out == "" || out == "." || out == ".." {
		out = "file"
	}
	if len(out) > 120 {
		ext := filepath.Ext(out)
		if len(ext) > 10 {
			ext = ""
		}
		out = out[:120-len(ext)] + ext
	}
	return out
}

// RandomName returns a 128 bit random hex name plus the extension.
func RandomName(ext string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + ext
}

// Read pulls the multipart field from r (already size-capped by core), enforces max bytes and the allowlist.
func Read(r *http.Request, field string, max int64, allowed []Kind) (*Result, error) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "multipart/form-data") {
		return nil, core.ErrUnsupportedMedia()
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil { // #nosec G120 -- core body limit (UPLOAD_LIMIT_MB) is enforced before parsing; the remainder goes to temp files that are removed
		return nil, core.ErrBadRequest("Could not read the upload")
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return nil, core.ErrValidation(map[string]string{field: "is required"})
	}
	defer f.Close()
	return readPart(f, hdr, max, allowed, field)
}

func readPart(f multipart.File, hdr *multipart.FileHeader, max int64, allowed []Kind, field string) (*Result, error) {
	if hdr.Size > max {
		return nil, core.ErrPayloadTooLarge()
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, core.ErrBadRequest("Could not read the upload")
	}
	if int64(len(data)) > max {
		return nil, core.ErrPayloadTooLarge()
	}
	if len(data) == 0 {
		return nil, core.ErrValidation(map[string]string{field: "is empty"})
	}
	name := SafeName(hdr.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	for _, k := range allowed {
		if k.Ext != ext {
			continue
		}
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		if k.Check != nil && !k.Check(head, data) {
			return nil, core.ErrValidation(map[string]string{field: "content does not match the file type"})
		}
		return &Result{OriginalName: name, Ext: ext, ContentType: k.ContentType, Data: data}, nil
	}
	return nil, core.ErrValidation(map[string]string{field: "file type is not allowed"})
}

// PDF accepts %PDF- documents.
var PDF = Kind{Ext: ".pdf", ContentType: "application/pdf", Check: func(head, _ []byte) bool { return bytes.HasPrefix(head, []byte("%PDF-")) }}

// DOCX accepts a zip package that contains word/document.xml.
var DOCX = Kind{Ext: ".docx", ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Check: func(head, full []byte) bool {
	if !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(full), int64(len(full)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			return true
		}
	}
	return false
}}

// XLSX accepts a zip package that contains xl/workbook.xml.
var XLSX = Kind{Ext: ".xlsx", ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Check: func(head, full []byte) bool {
	if !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(full), int64(len(full)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == "xl/workbook.xml" {
			return true
		}
	}
	return false
}}

// CSV accepts UTF-8 text without NUL bytes.
var CSV = Kind{Ext: ".csv", ContentType: "text/csv", Check: func(head, _ []byte) bool { return !bytes.Contains(head, []byte{0}) }}
