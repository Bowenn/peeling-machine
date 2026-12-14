package har

import (
	"encoding/json"
	"fmt"
	"time"
)

// Validate checks data against the HAR 1.2 structure: every required field
// present with the right JSON type (log, creator, entries, request,
// response, content, cache, timings, the name/value lists), dates in ISO
// 8601, sizes and timings numbers. It does not judge values (a status of 0
// is allowed, as browsers write it for failed requests). Tests and the
// export check use it; import is more lenient.
func Validate(data []byte) error {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	v := validator{}
	log := v.obj(root, "log", "")
	if log == nil {
		return v.err
	}
	v.str(log, "version", "log")
	if c := v.obj(log, "creator", "log"); c != nil {
		v.str(c, "name", "log.creator")
		v.str(c, "version", "log.creator")
	}
	if b, ok := log["browser"]; ok {
		if bo, ok := b.(map[string]any); ok {
			v.str(bo, "name", "log.browser")
			v.str(bo, "version", "log.browser")
		} else {
			v.fail("log.browser: want an object")
		}
	}
	entries := v.arr(log, "entries", "log")
	for i, e := range entries {
		at := fmt.Sprintf("log.entries[%d]", i)
		eo, ok := e.(map[string]any)
		if !ok {
			v.fail(at + ": want an object")
			continue
		}
		v.date(eo, "startedDateTime", at)
		v.num(eo, "time", at)
		if r := v.obj(eo, "request", at); r != nil {
			at := at + ".request"
			v.str(r, "method", at)
			v.str(r, "url", at)
			v.str(r, "httpVersion", at)
			v.cookies(r, at)
			v.nameValues(r, "headers", at)
			v.nameValues(r, "queryString", at)
			v.num(r, "headersSize", at)
			v.num(r, "bodySize", at)
			if _, ok := r["postData"]; ok {
				if pd := v.obj(r, "postData", at); pd != nil {
					v.str(pd, "mimeType", at+".postData")
					_, hasText := pd["text"]
					_, hasParams := pd["params"]
					if !hasText && !hasParams {
						v.fail(at + ".postData: want text or params")
					}
					if hasText {
						v.str(pd, "text", at+".postData")
					}
				}
			}
		}
		if r := v.obj(eo, "response", at); r != nil {
			at := at + ".response"
			v.num(r, "status", at)
			v.str(r, "statusText", at)
			v.str(r, "httpVersion", at)
			v.cookies(r, at)
			v.nameValues(r, "headers", at)
			if c := v.obj(r, "content", at); c != nil {
				v.num(c, "size", at+".content")
				v.str(c, "mimeType", at+".content")
				if _, ok := c["text"]; ok {
					v.str(c, "text", at+".content")
				}
			}
			v.str(r, "redirectURL", at)
			v.num(r, "headersSize", at)
			v.num(r, "bodySize", at)
		}
		v.obj(eo, "cache", at)
		if t := v.obj(eo, "timings", at); t != nil {
			for _, k := range []string{"send", "wait", "receive"} {
				v.num(t, k, at+".timings")
			}
		}
		if v.err != nil {
			break
		}
	}
	return v.err
}

type validator struct{ err error }

func (v *validator) fail(msg string) {
	if v.err == nil {
		v.err = fmt.Errorf("HAR 1.2: %s", msg)
	}
}

func path(at, k string) string {
	if at == "" {
		return k
	}
	return at + "." + k
}

func (v *validator) obj(m map[string]any, k, at string) map[string]any {
	o, ok := m[k].(map[string]any)
	if !ok {
		v.fail(path(at, k) + ": want an object")
	}
	return o
}

func (v *validator) arr(m map[string]any, k, at string) []any {
	a, ok := m[k].([]any)
	if !ok {
		v.fail(path(at, k) + ": want an array")
	}
	return a
}

func (v *validator) str(m map[string]any, k, at string) {
	if _, ok := m[k].(string); !ok {
		v.fail(path(at, k) + ": want a string")
	}
}

func (v *validator) num(m map[string]any, k, at string) {
	if _, ok := m[k].(float64); !ok {
		v.fail(path(at, k) + ": want a number")
	}
}

func (v *validator) date(m map[string]any, k, at string) {
	s, ok := m[k].(string)
	if !ok {
		v.fail(path(at, k) + ": want a string")
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
		v.fail(path(at, k) + ": want an ISO 8601 date-time, got " + s)
	}
}

func (v *validator) nameValues(m map[string]any, k, at string) {
	for i, x := range v.arr(m, k, at) {
		o, ok := x.(map[string]any)
		if !ok {
			v.fail(fmt.Sprintf("%s[%d]: want an object", path(at, k), i))
			return
		}
		v.str(o, "name", fmt.Sprintf("%s[%d]", path(at, k), i))
		v.str(o, "value", fmt.Sprintf("%s[%d]", path(at, k), i))
	}
}

func (v *validator) cookies(m map[string]any, at string) {
	for i, x := range v.arr(m, "cookies", at) {
		o, ok := x.(map[string]any)
		if !ok {
			v.fail(fmt.Sprintf("%s.cookies[%d]: want an object", at, i))
			return
		}
		v.str(o, "name", fmt.Sprintf("%s.cookies[%d]", at, i))
		v.str(o, "value", fmt.Sprintf("%s.cookies[%d]", at, i))
	}
}
