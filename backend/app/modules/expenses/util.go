package expenses

import (
	"context"

	"crayhr/app/core"
	"encoding/json"
	"regexp"
	"strconv"
	"time"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func timeNow() time.Time { return time.Now().UTC() }

func itoa(i int) string { return strconv.Itoa(i) }

var categoryCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

// dbFor is the request transaction. Tests wrap it to count the module's queries.
var dbFor = func(ctx context.Context) core.DBTX { return core.DBFor(ctx) }
