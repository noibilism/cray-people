package core

import (
	"encoding/json"
	"net/http"
	"strings"

	contractshttp "github.com/goravel/framework/contracts/http"
)

type cookieSpec = contractshttp.Cookie

// Reply builds a response that is written only after the request transaction
// has been committed (or rolled back for status >= 400). Handlers return it.
type Reply struct {
	ctx         contractshttp.Context
	status      int
	body        []byte
	contentType string
	headers     [][2]string
	cookies     []cookieSpec
	abort       bool
}

// JSON builds a JSON reply.
func JSON(ctx contractshttp.Context, status int, v any) *Reply {
	b, err := json.Marshal(v)
	if err != nil {
		LogFor(ctx).Error("response marshal failed", "err", err.Error())
		return errorReply(ctx, ErrInternal(err))
	}
	return &Reply{ctx: ctx, status: status, body: b, contentType: "application/json; charset=utf-8"}
}

// OK replies 200 with {"data": v}.
func OK(ctx contractshttp.Context, v any) *Reply {
	return JSON(ctx, http.StatusOK, map[string]any{"data": v})
}

// Created replies 201 with {"data": v}.
func Created(ctx contractshttp.Context, v any) *Reply {
	return JSON(ctx, http.StatusCreated, map[string]any{"data": v})
}

// Raw replies with a JSON body exactly as given (for envelopes like {"user":...}).
func Raw(ctx contractshttp.Context, status int, v any) *Reply { return JSON(ctx, status, v) }

// NoContent replies 204.
func NoContent(ctx contractshttp.Context) *Reply {
	return &Reply{ctx: ctx, status: http.StatusNoContent}
}

// Bytes replies with arbitrary bytes (CSV, PDF...). Sensitive downloads should set
// Content-Disposition and nosniff (set globally) and be audited by the caller.
func Bytes(ctx contractshttp.Context, status int, contentType string, b []byte) *Reply {
	return &Reply{ctx: ctx, status: status, body: b, contentType: contentType}
}

// Page replies with {"data":[...],"page":{"next_cursor":..,"total":..}}.
func PageReply(ctx contractshttp.Context, data any, p PageInfo) *Reply {
	return JSON(ctx, http.StatusOK, map[string]any{"data": data, "page": p})
}

// Fail renders any error in the standard envelope.
func Fail(ctx contractshttp.Context, err error) contractshttp.Response {
	return errorReply(ctx, err)
}

func errorReply(ctx contractshttp.Context, err error) *Reply {
	ae := AsAppError(err)
	if ae.Status >= 500 {
		LogFor(ctx).Error("request failed", "code", ae.Code, "err", errString(ae.Err, ae))
	}
	body, _ := json.Marshal(errorBody{Error: errorInner{
		Code: ae.Code, Message: ae.Message, Details: ae.Details, RequestID: RequestIDFrom(ctx),
	}})
	r := &Reply{ctx: ctx, status: ae.Status, body: body, contentType: "application/json; charset=utf-8"}
	if ae.RetryAfter > 0 {
		r.headers = append(r.headers, [2]string{"Retry-After", ae.retryHeader()})
	}
	return r
}

func errString(inner error, outer error) string {
	if inner != nil {
		return inner.Error()
	}
	return outer.Error()
}

// Header adds a response header.
func (r *Reply) Header(k, v string) *Reply { r.headers = append(r.headers, [2]string{k, v}); return r }

// Cookie adds a Set-Cookie.
func (r *Reply) Cookie(c cookieSpec) *Reply { r.cookies = append(r.cookies, c); return r }

// Status returns the status the reply will carry.
func (r *Reply) Status() int { return r.status }

// Abort marks the reply as aborting the middleware chain.
func (r *Reply) Abort() error {
	r.abort = true
	return r.Render()
}

// Render finalises the request transaction, then writes the response.
func (r *Reply) Render() error {
	status, body := r.status, r.body
	if st := stateFrom(r.ctx); st != nil {
		st.mu.Lock()
		already := st.responseSent
		st.responseSent = true
		st.mu.Unlock()
		if already {
			return nil
		}
		if st.idem != nil && status < 500 {
			if err := st.idem.store(r.ctx, status, body, r.contentType); err != nil {
				LogFor(r.ctx).Error("idempotency store failed", "err", err.Error())
				status, body = http.StatusInternalServerError, internalBody(r.ctx)
			}
		}
		if err := st.closeTx(status < 400); err != nil {
			LogFor(r.ctx).Error("transaction commit failed", "err", err.Error())
			status, body = http.StatusInternalServerError, internalBody(r.ctx)
			r.contentType = "application/json; charset=utf-8"
		}
		st.statusWritten = status
	}
	resp := r.ctx.Response()
	for _, h := range r.headers {
		resp.Header(h[0], h[1])
	}
	for _, c := range r.cookies {
		resp.Cookie(c)
	}
	if status == http.StatusNoContent || len(body) == 0 && r.contentType == "" {
		resp.NoContent(status).Render()
		return nil
	}
	ct := r.contentType
	if ct == "" {
		ct = "application/json; charset=utf-8"
	}
	d := resp.Data(status, ct, body)
	if r.abort {
		return d.Abort()
	}
	return d.Render()
}

func internalBody(ctx contractshttp.Context) []byte {
	b, _ := json.Marshal(errorBody{Error: errorInner{Code: CodeInternal, Message: "Something went wrong", RequestID: RequestIDFrom(ctx)}})
	return b
}

// Abort writes err and stops the chain (for middleware).
func Abort(ctx contractshttp.Context, err error) {
	_ = errorReply(ctx, err).Abort()
}

// writeErrorHTTP writes the error envelope on a plain ResponseWriter (entry layer).
func writeErrorHTTP(w http.ResponseWriter, requestID string, err error) {
	ae := AsAppError(err)
	body, _ := json.Marshal(errorBody{Error: errorInner{Code: ae.Code, Message: ae.Message, Details: ae.Details, RequestID: requestID}})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", ae.retryHeader())
	}
	w.WriteHeader(ae.Status)
	_, _ = w.Write(body)
}

func isUnsafeMethod(m string) bool {
	switch strings.ToUpper(m) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}
