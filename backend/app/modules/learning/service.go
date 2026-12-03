package learning

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------------------------
// Grading
// ---------------------------------------------------------------------------------------------

// GradeQuestion is the server side view of a question: the full set of correct option ids.
type GradeQuestion struct {
	ID      uuid.UUID
	Options map[uuid.UUID]bool // option id -> is correct
}

// Submitted is one answer from the client: the options the person ticked for a question.
type Submitted struct {
	QuestionID uuid.UUID
	OptionIDs  []uuid.UUID
}

// Grade scores an attempt: the percentage of questions answered exactly right (every correct option
// ticked and no wrong one). Unknown questions or options are errors. Questions that are missing from
// the submission count as wrong, so an empty submission scores 0. Duplicate answers for the same
// question are rejected.
func Grade(qs []GradeQuestion, answers []Submitted) (score int, blank bool, err error) {
	byQ := map[uuid.UUID]GradeQuestion{}
	for _, q := range qs {
		byQ[q.ID] = q
	}
	seen := map[uuid.UUID]bool{}
	given := map[uuid.UUID]map[uuid.UUID]bool{}
	for _, a := range answers {
		q, ok := byQ[a.QuestionID]
		if !ok {
			return 0, false, fmt.Errorf("unknown question %s", a.QuestionID)
		}
		if seen[a.QuestionID] {
			return 0, false, fmt.Errorf("question %s answered twice", a.QuestionID)
		}
		seen[a.QuestionID] = true
		set := map[uuid.UUID]bool{}
		for _, o := range a.OptionIDs {
			if _, ok := q.Options[o]; !ok {
				return 0, false, fmt.Errorf("unknown option %s", o)
			}
			set[o] = true
		}
		given[a.QuestionID] = set
	}
	if len(qs) == 0 {
		return 0, true, nil
	}
	right, ticked := 0, 0
	for _, q := range qs {
		set := given[q.ID]
		ticked += len(set)
		if len(set) == 0 {
			continue
		}
		ok := true
		for o, correct := range q.Options {
			if correct != set[o] {
				ok = false
				break
			}
		}
		if ok {
			right++
		}
	}
	return int(math.Round(float64(right) * 100 / float64(len(qs)))), ticked == 0, nil
}

// Passed compares a score with the pass mark.
func Passed(score, passMark int) bool { return score >= passMark }

// InCooldown decides whether a new attempt must wait. After maxFailures consecutive failed attempts
// (blank submissions do not count) the person waits cooldownMinutes after the last failure. It returns
// the time when they may try again, or the zero time when they may attempt now.
func InCooldown(consecutiveFailures, maxFailures, cooldownMinutes int, lastFailure, now time.Time) time.Time {
	if cooldownMinutes <= 0 || maxFailures <= 0 || consecutiveFailures < maxFailures {
		return time.Time{}
	}
	until := lastFailure.Add(time.Duration(cooldownMinutes) * time.Minute)
	if now.Before(until) {
		return until
	}
	return time.Time{}
}

// ---------------------------------------------------------------------------------------------
// Progress, completion, expiry
// ---------------------------------------------------------------------------------------------

// Percent is done over total as a whole percent, 0 when there is nothing to do.
func Percent(done, total int) int {
	if total <= 0 {
		return 0
	}
	if done > total {
		done = total
	}
	return int(math.Round(float64(done) * 100 / float64(total)))
}

// CourseProgress is the progress of an enrolment: lessons and the quiz are equal steps.
func CourseProgress(lessonsDone, lessons int, hasQuiz, quizPassed bool) int {
	total, done := lessons, lessonsDone
	if hasQuiz {
		total++
		if quizPassed {
			done++
		}
	}
	return Percent(done, total)
}

// IsComplete: every lesson is done and the quiz (if any) is passed.
func IsComplete(lessonsDone, lessons int, hasQuiz, quizPassed bool) bool {
	return lessonsDone >= lessons && (!hasQuiz || quizPassed)
}

// Expiry returns when a certificate issued at t lapses, or nil when it never does.
func Expiry(t time.Time, months *int) *time.Time {
	if months == nil || *months <= 0 {
		return nil
	}
	e := t.AddDate(0, *months, 0)
	return &e
}

// Valid reports whether a completion still counts for compliance at now.
func Valid(completed bool, expires *time.Time, now time.Time) bool {
	return completed && (expires == nil || expires.After(now))
}

// Overdue: not validly complete and past the due date.
func Overdue(valid bool, due *time.Time, now time.Time) bool {
	return !valid && due != nil && due.Before(now.Truncate(24*time.Hour))
}

// Status derives the employee facing status of an enrolment.
func Status(enrolled bool, progress int, completed, expired bool) string {
	switch {
	case completed && !expired:
		return "completed"
	case completed && expired:
		return "expired"
	case progress > 0:
		return "in_progress"
	case enrolled:
		return "enrolled"
	}
	return "not_started"
}

// ---------------------------------------------------------------------------------------------
// Certificates
// ---------------------------------------------------------------------------------------------

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 symbols, no I, O, 0 or 1

var codeRe = regexp.MustCompile(`^CP-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$`)

// NewCode returns a random verification code such as CP-7KQ2-M9XD-4WTB (60 bits of entropy).
func NewCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 0, 15)
	for i, x := range b {
		if i > 0 && i%4 == 0 {
			out = append(out, '-')
		}
		out = append(out, codeAlphabet[int(x)&31])
	}
	return "CP-" + string(out), nil
}

// NormalizeCode upper cases and trims a code typed by a person and reports whether it is well formed.
func NormalizeCode(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	return s, codeRe.MatchString(s)
}

// MaskName shows a first name and the initial of the last name for the public verification page.
func MaskName(full string) string {
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	r := []rune(parts[len(parts)-1])
	return parts[0] + " " + string(r[0]) + "."
}

// ---------------------------------------------------------------------------------------------
// Signed URLs
// ---------------------------------------------------------------------------------------------

// Token is the payload of a signed content URL.
type Token struct {
	Tenant uuid.UUID `json:"t"`
	File   uuid.UUID `json:"f"`
	User   uuid.UUID `json:"u"`
	Expiry int64     `json:"e"`
}

var (
	// ErrTokenInvalid covers malformed and tampered tokens.
	ErrTokenInvalid = errors.New("invalid token")
	// ErrTokenExpired is returned for a correctly signed token that is past its expiry.
	ErrTokenExpired = errors.New("token expired")
)

// SignToken encodes the payload and appends an HMAC-SHA256 tag made with key.
func SignToken(key []byte, t Token) string {
	body, _ := json.Marshal(t)
	p := base64.RawURLEncoding.EncodeToString(body)
	return p + "." + base64.RawURLEncoding.EncodeToString(mac(key, p))
}

// ParseToken checks the tag in constant time, then the expiry. It never returns a payload for a bad tag.
func ParseToken(key []byte, s string, now time.Time) (Token, error) {
	var t Token
	i := strings.IndexByte(s, '.')
	if i <= 0 || i == len(s)-1 || len(s) > 600 {
		return t, ErrTokenInvalid
	}
	p, tag := s[:i], s[i+1:]
	want, err := base64.RawURLEncoding.DecodeString(tag)
	if err != nil || !hmac.Equal(want, mac(key, p)) {
		return t, ErrTokenInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil || json.Unmarshal(body, &t) != nil {
		return Token{}, ErrTokenInvalid
	}
	if now.Unix() >= t.Expiry {
		return Token{}, ErrTokenExpired
	}
	return t, nil
}

func mac(key []byte, p string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("learning-file:"))
	h.Write([]byte(p))
	return h.Sum(nil)
}

// ---------------------------------------------------------------------------------------------
// Upload validation
// ---------------------------------------------------------------------------------------------

// Upload kinds and their limits. The global UPLOAD_LIMIT_MB still applies on top.
type kindSpec struct {
	Kind        string
	ContentType string
	Max         int64
}

var (
	// ErrUploadType is returned for a type that is not allowed.
	ErrUploadType = errors.New("file type is not allowed")
	// ErrUploadMismatch: the extension does not match the content.
	ErrUploadMismatch = errors.New("file content does not match its extension")
	// ErrUploadSize: too big or empty.
	ErrUploadSize = errors.New("file is empty or too large")
	// ErrUploadUnsafe: the scanner or the package checks rejected the file.
	ErrUploadUnsafe = errors.New("file failed the safety checks")
)

const (
	mb = int64(1) << 20
	gb = int64(1) << 30
)

var allowedExt = map[string]kindSpec{
	".pdf":  {"document", "application/pdf", 100 * mb},
	".mp4":  {"video", "video/mp4", 2 * gb},
	".webm": {"video", "video/webm", 2 * gb},
	".zip":  {"scorm", "application/zip", 500 * mb},
}

// ValidateUpload checks a file by its extension and its magic bytes (never by the client supplied
// content type). head is the first bytes of the file (at least 16 when available). It returns the
// lesson kind and the content type to store and serve.
func ValidateUpload(name string, size int64, head []byte, limit int64) (kind, contentType string, err error) {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/")))
	spec, ok := allowedExt[ext]
	if !ok {
		return "", "", ErrUploadType
	}
	max := spec.Max
	if limit > 0 && limit < max {
		max = limit
	}
	if size <= 0 || size > max {
		return "", "", ErrUploadSize
	}
	if isExecutable(head) {
		return "", "", ErrUploadType
	}
	switch ext {
	case ".pdf":
		if !bytes.HasPrefix(head, []byte("%PDF-")) {
			return "", "", ErrUploadMismatch
		}
	case ".mp4":
		if len(head) < 12 || string(head[4:8]) != "ftyp" {
			return "", "", ErrUploadMismatch
		}
	case ".webm":
		if !bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}) {
			return "", "", ErrUploadMismatch
		}
	case ".zip":
		if !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return "", "", ErrUploadMismatch
		}
	}
	return spec.Kind, spec.ContentType, nil
}

// isExecutable spots executables and scripts whatever the extension says.
func isExecutable(b []byte) bool {
	switch {
	case bytes.HasPrefix(b, []byte("MZ")), // Windows PE
		bytes.HasPrefix(b, []byte("\x7fELF")),
		bytes.HasPrefix(b, []byte("#!")),
		bytes.HasPrefix(b, []byte{0xCA, 0xFE, 0xBA, 0xBE}), // Mach-O fat / Java class
		bytes.HasPrefix(b, []byte{0xFE, 0xED, 0xFA, 0xCE}), bytes.HasPrefix(b, []byte{0xFE, 0xED, 0xFA, 0xCF}),
		bytes.HasPrefix(b, []byte{0xCF, 0xFA, 0xED, 0xFE}), bytes.HasPrefix(b, []byte{0xCE, 0xFA, 0xED, 0xFE}):
		return true
	}
	return false
}

// SafeFilename keeps a download name harmless: base name only, no control characters, quotes or
// separators, bounded length.
func SafeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32 || r == 127 || r == '"' || r == '/' || r == ';' || r == '\\' || r == '%':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." || s == ".." {
		return "file"
	}
	if len(s) > 120 {
		ext := path.Ext(s)
		if len(ext) > 10 {
			ext = ""
		}
		s = s[:120-len(ext)] + ext
	}
	return s
}

// ---------------------------------------------------------------------------------------------
// Scanning
// ---------------------------------------------------------------------------------------------

// Scanner inspects an uploaded file before it is stored. Implementations must fail closed.
type Scanner interface {
	Name() string
	Scan(name string, data []byte) error
}

var eicar = []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)

// builtinScanner is the always on first line of defence: the EICAR test signature, active PDF content
// (JavaScript, launch actions, embedded files) and the SCORM package rules.
type builtinScanner struct{}

func (builtinScanner) Name() string { return "builtin" }

var pdfActive = [][]byte{[]byte("/JavaScript"), []byte("/JS "), []byte("/JS("), []byte("/Launch"), []byte("/EmbeddedFile"), []byte("/OpenAction"), []byte("/RichMedia")}

func (builtinScanner) Scan(name string, data []byte) error {
	if bytes.Contains(data, eicar) {
		return fmt.Errorf("%w: malware signature", ErrUploadUnsafe)
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		for _, p := range pdfActive {
			if bytes.Contains(data, p) {
				return fmt.Errorf("%w: PDF contains active content", ErrUploadUnsafe)
			}
		}
	case ".zip":
		return CheckPackage(data)
	}
	return nil
}

// Package limits for SCORM zips.
const (
	maxPackageFiles        = 5000
	maxPackageUncompressed = 1 << 30
	maxCompressionRatio    = 200
)

var blockedInZip = map[string]bool{".exe": true, ".dll": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true, ".msi": true, ".sh": true,
	".jar": true, ".ps1": true, ".vbs": true, ".app": true, ".so": true, ".dylib": true, ".php": true, ".jsp": true}

// CheckPackage validates a SCORM-lite zip without extracting it: no path traversal or absolute paths,
// bounded file count and size (zip bombs), no executables, and an imsmanifest.xml or index.html entry point.
func CheckPackage(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("%w: not a valid zip", ErrUploadUnsafe)
	}
	if len(zr.File) == 0 || len(zr.File) > maxPackageFiles {
		return fmt.Errorf("%w: package has %d files", ErrUploadUnsafe, len(zr.File))
	}
	var total uint64
	entry := false
	for _, f := range zr.File {
		n := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(n, "/") || strings.Contains(n, "../") || n == ".." || strings.Contains(n, "\x00") || (len(n) > 1 && n[1] == ':') {
			return fmt.Errorf("%w: unsafe path in package", ErrUploadUnsafe)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: special file in package", ErrUploadUnsafe)
		}
		if blockedInZip[strings.ToLower(path.Ext(n))] {
			return fmt.Errorf("%w: executable content in package", ErrUploadUnsafe)
		}
		total += f.UncompressedSize64
		if total > maxPackageUncompressed {
			return fmt.Errorf("%w: package expands too far", ErrUploadUnsafe)
		}
		if f.CompressedSize64 > 0 && f.UncompressedSize64/f.CompressedSize64 > maxCompressionRatio && f.UncompressedSize64 > 10<<20 {
			return fmt.Errorf("%w: suspicious compression ratio", ErrUploadUnsafe)
		}
		low := strings.ToLower(n)
		if low == "imsmanifest.xml" || low == "index.html" {
			entry = true
		}
	}
	if !entry {
		return fmt.Errorf("%w: package has no imsmanifest.xml or index.html", ErrUploadUnsafe)
	}
	return nil
}

// ---------------------------------------------------------------------------------------------
// Compliance maths
// ---------------------------------------------------------------------------------------------

// CompliancePct is valid completions over mandatory enrolments as a whole percent. With nobody
// assigned there is nothing to be non compliant with, so it is 100.
func CompliancePct(valid, total int) int {
	if total <= 0 {
		return 100
	}
	return Percent(valid, total)
}
