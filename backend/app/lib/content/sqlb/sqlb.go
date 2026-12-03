// Package sqlb is a tiny helper to assemble parameterised WHERE clauses. Conditions are static
// SQL fragments written by the developer with "?" markers; values are ALWAYS bound arguments.
package sqlb

import (
	"strconv"
	"strings"
)

// B accumulates conditions and their arguments.
type B struct {
	Args  []any
	conds []string
}

// New starts a builder with initial arguments already bound ($1..$n).
func New(args ...any) *B { return &B{Args: append([]any(nil), args...)} }

// Ph binds a value and returns its placeholder ("$3").
func (b *B) Ph(v any) string {
	b.Args = append(b.Args, v)
	return "$" + strconv.Itoa(len(b.Args))
}

// And adds a condition. Each "?" in cond is replaced by the next bound value.
func (b *B) And(cond string, vals ...any) *B {
	var sb strings.Builder
	vi := 0
	for _, r := range cond {
		if r == '?' && vi < len(vals) {
			sb.WriteString(b.Ph(vals[vi]))
			vi++
			continue
		}
		sb.WriteRune(r)
	}
	b.conds = append(b.conds, sb.String())
	return b
}

// Raw adds a condition that has no values (already contains placeholders bound earlier).
func (b *B) Raw(cond string) *B { b.conds = append(b.conds, cond); return b }

// Where returns " AND c1 AND c2" (leading AND) or "" when there are no conditions.
func (b *B) Where() string {
	if len(b.conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(b.conds, " AND ")
}

// Like turns user text into a safe ILIKE contains pattern (escapes % _ and backslash).
func Like(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.TrimSpace(s)) + "%"
}

// Prefix is Like without the leading wildcard.
func Prefix(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(strings.TrimSpace(s)) + "%"
}
