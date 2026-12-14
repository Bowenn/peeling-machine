package rewrite

import (
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

func canonical(name string) string { return textproto.CanonicalMIMEHeaderKey(name) }

// Plan is what the matching rules do to one exchange. The proxy gets it from
// Manager.Match and applies it at its two seams; it is used by the one
// goroutine serving the exchange and is not safe for concurrent use.
type Plan struct {
	rules []*Rule
	hits  []Hit
	dirty bool
}

// Hit records which actions of a rule took effect on an exchange.
type Hit struct {
	RuleID  string   `json:"rule_id"`
	Name    string   `json:"name,omitempty"`
	Actions []string `json:"actions"` // action types, in the order they first applied
}

// LocalAnswer is a response made up by return-status / mock-body instead
// of asking upstream.
type LocalAnswer struct {
	Status      int // 200 when only mock-body was given
	Body        []byte
	ContentType string
}

// RequestEffects is what ApplyRequest leaves for the proxy to do.
type RequestEffects struct {
	// Changed is set when headers or the URL were rewritten.
	Changed bool
	// Delay is the latency to add before the request goes upstream (or is
	// answered locally). Delays of all matching rules add up.
	Delay time.Duration
	// UploadBPS throttles the request body, in bytes per second; 0 = off.
	// The lowest of all matching rules wins.
	UploadBPS int64
	// Local, when set, answers the request without contacting upstream.
	Local *LocalAnswer
}

// ResponseEffects is what ApplyResponse leaves for the proxy to do.
type ResponseEffects struct {
	Changed     bool          // response headers were rewritten
	Delay       time.Duration // before anything is written to the client
	DownloadBPS int64         // throttles the response body; 0 = off
}

// Target is what rules are matched against: the request as the client sent
// it.
type Target struct {
	Method string
	Host   string // host or host:port
	Path   string // URL path without query
	Header http.Header
	// HostHeader is the Host header (Go keeps it out of Header), for a
	// headers match on "Host".
	HostHeader string
}

// TargetOf builds the match target for req.
func TargetOf(req *http.Request) Target {
	host := req.URL.Host
	if host == "" {
		host = req.Host
	}
	hh := req.Host
	if hh == "" {
		hh = req.URL.Host
	}
	return Target{Method: req.Method, Host: host, Path: req.URL.Path, Header: req.Header, HostHeader: hh}
}

func match(rules []Rule, t Target) *Plan {
	var p *Plan
	for i := range rules {
		r := &rules[i]
		if !r.Enabled || !r.Match.matches(t) {
			continue
		}
		if p == nil {
			p = &Plan{}
		}
		p.rules = append(p.rules, r)
	}
	return p
}

// Rules lists the IDs of the matched rules, in order.
func (p *Plan) Rules() []string {
	if p == nil {
		return nil
	}
	out := make([]string, len(p.rules))
	for i, r := range p.rules {
		out[i] = r.ID
	}
	return out
}

// Hits returns a copy of what took effect so far.
func (p *Plan) Hits() []Hit {
	if p == nil || len(p.hits) == 0 {
		return nil
	}
	out := make([]Hit, len(p.hits))
	for i, h := range p.hits {
		out[i] = Hit{RuleID: h.RuleID, Name: h.Name, Actions: append([]string(nil), h.Actions...)}
	}
	return out
}

// TakeChanged reports whether Hits changed since the last call.
func (p *Plan) TakeChanged() bool {
	if p == nil {
		return false
	}
	d := p.dirty
	p.dirty = false
	return d
}

func (p *Plan) hit(r *Rule, action string) {
	for i := range p.hits {
		h := &p.hits[i]
		if h.RuleID != r.ID {
			continue
		}
		for _, a := range h.Actions {
			if a == action {
				return
			}
		}
		h.Actions = append(h.Actions, action)
		p.dirty = true
		return
	}
	p.hits = append(p.hits, Hit{RuleID: r.ID, Name: r.Name, Actions: []string{action}})
	p.dirty = true
}

// maxDelay bounds the total delay of one phase: per action and summed over
// every matching rule, a delay ends like a hold does.
const maxDelay = MaxDelayMS * time.Millisecond

// answersLocally reports whether a matched rule answers without upstream.
func (p *Plan) answersLocally() bool {
	for _, r := range p.rules {
		for i := range r.Actions {
			if t := r.Actions[i].Type; t == ActionReturnStatus || t == ActionMockBody {
				return true
			}
		}
	}
	return false
}

// ApplyRequest applies the request-phase actions to req, rule by rule and
// action by action: header and URL changes happen now, the rest is
// returned. For a local answer the first return-status and the first
// mock-body win. Delays add up, to at most MaxDelayMS.
func (p *Plan) ApplyRequest(req *http.Request) RequestEffects {
	var fx RequestEffects
	if p == nil {
		return fx
	}
	local := p.answersLocally()
	for _, r := range p.rules {
		for i := range r.Actions {
			a := &r.Actions[i]
			if a.Phase != PhaseRequest {
				continue
			}
			switch a.Type {
			case ActionSetHeader:
				if strings.EqualFold(a.Name, "Host") {
					req.Host = a.Value
				} else {
					req.Header.Set(a.Name, a.Value)
				}
				fx.Changed = true
			case ActionRemoveHeader:
				if len(headerValues(req.Header, a.Name)) == 0 {
					continue // nothing to remove: not a hit
				}
				req.Header.Del(a.Name)
				fx.Changed = true
			case ActionRewriteURL:
				if !rewriteURL(req, a) {
					continue
				}
				fx.Changed = true
			case ActionDelay:
				fx.Delay += time.Duration(a.MS) * time.Millisecond
			case ActionBandwidth:
				if local || req.Body == nil || req.Body == http.NoBody {
					continue // nothing is uploaded: not a hit
				}
				fx.UploadBPS = minRate(fx.UploadBPS, a.Kbps)
			case ActionReturnStatus:
				if fx.Local == nil {
					fx.Local = &LocalAnswer{}
				}
				if fx.Local.Status != 0 {
					continue
				}
				fx.Local.Status = a.Status
			case ActionMockBody:
				if fx.Local == nil {
					fx.Local = &LocalAnswer{}
				}
				if fx.Local.Body != nil {
					continue
				}
				fx.Local.Body = []byte(a.Body)
				fx.Local.ContentType = a.ContentType
			default:
				continue
			}
			p.hit(r, a.Type)
		}
	}
	if fx.Local != nil {
		if fx.Local.Status == 0 {
			fx.Local.Status = http.StatusOK
		}
		if fx.Local.Body == nil {
			fx.Local.Body = []byte{}
		}
		if fx.Local.ContentType == "" && len(fx.Local.Body) > 0 {
			fx.Local.ContentType = "text/plain; charset=utf-8"
		}
	}
	fx.Delay = min(fx.Delay, maxDelay)
	return fx
}

// ApplyResponse applies the response-phase actions to the response headers
// h (from upstream, or of a local answer). hasBody says whether the response
// carries a body at all (not for HEAD, 1xx, 204, 304): a download throttle
// on one without is not a hit. Delays add up, to at most MaxDelayMS.
func (p *Plan) ApplyResponse(h http.Header, hasBody bool) ResponseEffects {
	var fx ResponseEffects
	if p == nil {
		return fx
	}
	for _, r := range p.rules {
		for i := range r.Actions {
			a := &r.Actions[i]
			if a.Phase != PhaseResponse {
				continue
			}
			switch a.Type {
			case ActionSetHeader:
				h.Set(a.Name, a.Value)
				fx.Changed = true
			case ActionRemoveHeader:
				if len(headerValues(h, a.Name)) == 0 {
					continue
				}
				h.Del(a.Name)
				fx.Changed = true
			case ActionDelay:
				fx.Delay += time.Duration(a.MS) * time.Millisecond
			case ActionBandwidth:
				if !hasBody {
					continue
				}
				fx.DownloadBPS = minRate(fx.DownloadBPS, a.Kbps)
			default:
				continue
			}
			p.hit(r, a.Type)
		}
	}
	fx.Delay = min(fx.Delay, maxDelay)
	return fx
}

// minRate folds a kbps limit into a bytes-per-second one (0 = no limit yet).
func minRate(cur, kbps int64) int64 {
	bps := kbps * 1000 / 8
	if bps < 1 {
		bps = 1
	}
	if cur == 0 || bps < cur {
		return bps
	}
	return cur
}

// rewriteURL applies a rewrite-url action. With url, its scheme and host
// replace the request's, and its path and query too when it has them. With
// from/to, the regexp rewrites the whole URL (default ports dropped, so
// "https://example.com/x" is what a pattern sees for a tunneled request);
// a result that is not an absolute http(s) URL is ignored. It reports
// whether the URL changed.
func rewriteURL(req *http.Request, a *Action) bool {
	before := req.URL.String()
	beforeHost := req.Host
	if a.url != nil {
		u := *req.URL
		u.Scheme = a.url.Scheme
		u.Host = a.url.Host
		if a.url.Path != "" {
			u.Path, u.RawPath = a.url.Path, a.url.RawPath
		}
		if a.url.RawQuery != "" || a.url.ForceQuery {
			u.RawQuery = a.url.RawQuery
		}
		req.URL = &u
		req.Host = u.Host
		return req.URL.String() != before || req.Host != beforeHost
	}
	src := displayURL(req.URL)
	out := a.re.ReplaceAllString(src, a.To)
	if out == src {
		return false
	}
	u, err := parseTarget(out)
	if err != nil {
		return false
	}
	req.URL = u
	req.Host = u.Host
	return true
}

// displayURL is u as a string with the scheme's default port dropped.
func displayURL(u *url.URL) string {
	c := *u
	if p := c.Port(); (c.Scheme == "https" && p == "443") || (c.Scheme == "http" && p == "80") {
		c.Host = strings.TrimSuffix(c.Host, ":"+p)
	}
	return c.String()
}
