# third_party

`goravel-framework` is `github.com/goravel/framework v1.18.1` (MIT) copied from the module cache with test files removed, and `telemetry/instrumentation/log/{mapper,handler}.go` ported to the OpenTelemetry log v1.47 API (Value and KeyValue moved to `go.opentelemetry.io/otel/attribute`). It is used through the `replace` in `backend/go.mod` so that the patched otel modules (GO-2026-6974, GO-2026-6615, GO-2026-6508) can be required. Remove the directory and the `replace` when goravel releases a version that supports otel/log >= 1.47. See `qa/reports/SECURITY-FIXES.md` (SEC-001).
