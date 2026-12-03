package people

import (
	"sort"
	"strings"
)

func lower(s string) string  { return strings.ToLower(s) }
func sortStrings(a []string) { sort.Strings(a) }
func splitName(n string) (string, string) {
	p := strings.SplitN(strings.TrimSpace(n), " ", 2)
	if len(p) == 1 {
		return p[0], p[0]
	}
	return p[0], p[1]
}
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
