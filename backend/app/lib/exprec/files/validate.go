package files

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Kind is an allowed upload family.
type Kind struct {
	Name        string
	MaxBytes    int64
	Extensions  map[string]string // allowed file extension -> canonical stored extension
	ContentType map[string]string // canonical extension -> content type
}

// Receipt is the allowlist for expense receipts (5 MB).
var Receipt = Kind{
	Name: "receipt", MaxBytes: 5 << 20,
	Extensions:  map[string]string{"pdf": "pdf", "png": "png", "jpg": "jpg", "jpeg": "jpg", "webp": "webp"},
	ContentType: map[string]string{"pdf": "application/pdf", "png": "image/png", "jpg": "image/jpeg", "webp": "image/webp"},
}

// CV is the allowlist for candidate CVs (5 MB).
var CV = Kind{
	Name: "cv", MaxBytes: 5 << 20,
	Extensions:  map[string]string{"pdf": "pdf", "doc": "doc", "docx": "docx"},
	ContentType: map[string]string{"pdf": "application/pdf", "doc": "application/msword", "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
}

// Upload is a validated file.
type Upload struct {
	Data        []byte
	Ext         string // canonical extension without dot
	ContentType string
	SHA256      string // hex of the content
}

// Rejection is a user facing validation failure.
type Rejection struct{ Reason string }

func (r *Rejection) Error() string { return r.Reason }

func reject(reason string) error { return &Rejection{Reason: reason} }

// IsRejection reports whether err is a validation failure (a client error).
func IsRejection(err error) bool {
	var r *Rejection
	return errors.As(err, &r)
}

// Scanner is the malware scanner seam (for example ClamAV). Default is none.
type Scanner interface{ Scan(data []byte) error }

var scanner Scanner

// SetScanner installs a malware scanner; a non nil error from Scan rejects the file.
func SetScanner(s Scanner) { scanner = s }

var dangerousExt = map[string]bool{
	"exe": true, "dll": true, "bat": true, "cmd": true, "com": true, "msi": true, "scr": true, "js": true, "mjs": true, "vbs": true,
	"ps1": true, "sh": true, "bash": true, "php": true, "php3": true, "php5": true, "phtml": true, "phar": true, "asp": true, "aspx": true,
	"jsp": true, "jar": true, "py": true, "pl": true, "rb": true, "html": true, "htm": true, "xhtml": true, "svg": true, "swf": true,
	"hta": true, "lnk": true, "cgi": true, "docm": true, "xlsm": true, "pptm": true, "zip": true, "rar": true, "7z": true, "gz": true, "tar": true,
}

// ExtensionOf validates a client supplied file name and returns its lower case last extension.
// Only the base name is considered (any path part is dropped, never used for storage).
func ExtensionOf(name string) (string, error) {
	if name == "" {
		return "", reject("file name is required")
	}
	if !utf8.ValidString(name) || len(name) > 255 {
		return "", reject("file name is not valid")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", reject("file name contains control characters")
		}
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	parts := strings.Split(strings.ToLower(name), ".")
	if len(parts) < 2 {
		return "", reject("file has no extension")
	}
	ext := parts[len(parts)-1]
	for _, p := range parts[1 : len(parts)-1] {
		if dangerousExt[p] {
			return "", reject("file name has a disallowed double extension")
		}
	}
	return ext, nil
}

// Check validates name and content against kind and returns the sanitised upload.
func (k Kind) Check(name string, data []byte) (*Upload, error) {
	ext, err := ExtensionOf(name)
	if err != nil {
		return nil, err
	}
	canon, ok := k.Extensions[ext]
	if !ok {
		return nil, reject("file type is not allowed")
	}
	if len(data) == 0 {
		return nil, reject("file is empty")
	}
	if int64(len(data)) > k.MaxBytes {
		return nil, reject("file is too large")
	}
	sniffed, err := sniff(data)
	if err != nil {
		return nil, err
	}
	if _, allowed := k.ContentType[sniffed]; !allowed || sniffed != canon {
		return nil, reject("file content does not match its type")
	}
	if err := deepCheck(sniffed, data); err != nil {
		return nil, err
	}
	if scanner != nil {
		if err := scanner.Scan(data); err != nil {
			return nil, reject("file failed the malware scan")
		}
	}
	sum := sha256.Sum256(data)
	return &Upload{Data: data, Ext: canon, ContentType: k.ContentType[canon], SHA256: hex.EncodeToString(sum[:])}, nil
}

// sniff returns the canonical extension implied by the leading bytes.
func sniff(b []byte) (string, error) {
	switch {
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return "pdf", nil
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png", nil
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpg", nil
	case len(b) > 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp", nil
	case bytes.HasPrefix(b, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}):
		return "doc", nil
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return "docx", nil
	}
	return "", reject("file content is not a supported type")
}

func deepCheck(kind string, b []byte) error {
	switch kind {
	case "pdf":
		for _, tok := range [][]byte{[]byte("/JavaScript"), []byte("/JS"), []byte("/Launch"), []byte("/EmbeddedFile"), []byte("/RichMedia"), []byte("/XFA")} {
			if bytes.Contains(b, tok) {
				return reject("PDF contains active content")
			}
		}
	case "doc":
		if bytes.Contains(b, []byte("_VBA_PROJECT")) || bytes.Contains(b, utf16le("_VBA_PROJECT")) || bytes.Contains(b, utf16le("Macros")) {
			return reject("document contains macros")
		}
	case "docx":
		return checkDocx(b)
	}
	return nil
}

func utf16le(s string) []byte {
	out := make([]byte, 0, len(s)*2)
	for _, r := range s {
		out = append(out, byte(r), 0) // #nosec G115 -- ASCII marker search: runes are ASCII, the UTF-16LE byte is the low byte only
	}
	return out
}

func checkDocx(b []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return reject("document is not a valid docx")
	}
	if len(zr.File) == 0 || len(zr.File) > 2000 {
		return reject("document is not a valid docx")
	}
	var total uint64
	var hasTypes, hasDoc bool
	for _, f := range zr.File {
		n := f.Name
		if strings.Contains(n, "..") || strings.HasPrefix(n, "/") || strings.Contains(n, `\`) {
			return reject("document is not a valid docx")
		}
		ln := strings.ToLower(n)
		if strings.Contains(ln, "vbaproject") || strings.HasSuffix(ln, ".exe") || strings.HasSuffix(ln, ".dll") {
			return reject("document contains macros or executables")
		}
		if n == "[Content_Types].xml" {
			hasTypes = true
		}
		if n == "word/document.xml" {
			hasDoc = true
		}
		total += f.UncompressedSize64
		if total > 100<<20 {
			return reject("document expands too much")
		}
		if f.CompressedSize64 > 0 && f.UncompressedSize64/f.CompressedSize64 > 1000 && f.UncompressedSize64 > 1<<20 {
			return reject("document expands too much")
		}
	}
	if !hasTypes || !hasDoc {
		return reject("document is not a valid docx")
	}
	// Reading the main part proves the archive is readable and bounded.
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return reject("document is not a valid docx")
			}
			_, err = io.Copy(io.Discard, io.LimitReader(rc, 50<<20))
			_ = rc.Close()
			if err != nil {
				return reject("document is not a valid docx")
			}
		}
	}
	return nil
}
