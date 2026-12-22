package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
	"github.com/bowen/peeling-machine/internal/rewrite"
)

// Rewrite rules (internal/rewrite, docs/rewrites.md) run at the same two
// seams as breakpoints, shared by the plain-HTTP path, the CONNECT loop and
// Replay. Rules are matched once per exchange, against the request as the
// client sent it. The order at each seam is fixed:
//
//	request:  rewrite headers / URL → request breakpoint → delay →
//	          upload throttle → upstream (or the local answer of
//	          return-status / mock-body, instead of upstream)
//	response: rewrite headers → response breakpoint → delay →
//	          body streams to the client through the download throttle
//
// So a breakpoint shows the exchange as rewritten, and an edit made there
// has the last word. Upgrades (101) are tunneled: only request-phase
// rewrites apply to their handshake.

// requestPhase matches the rewrite rules for req, applies the request
// rewrites and runs the request seam (forward). The plan carries on to
// responsePhase.
func (s *Server) requestPhase(ex *capture.Exchange, req *http.Request, upgrade bool) (*http.Response, *rewrite.Plan, error) {
	plan := s.Rewrites.Match(req)
	fx := plan.ApplyRequest(req)
	if fx.Changed {
		if upgrade {
			stripHopByHopKeepUpgrade(req.Header)
		} else {
			stripHopByHop(req.Header)
		}
		s.Store.SetRequest(ex, req.URL.Scheme, req, nil, false, s.BodyCap)
	}
	s.recordRewrites(ex, plan)
	resp, err := s.forward(ex, req, upgrade, fx)
	return resp, plan, err
}

// send is the last step of the request seam: the request delay, the upload
// throttle, then upstream (roundTrip) or the rule's local answer. Nothing
// goes on for a client that went away (errDropClient, exchange finished).
func (s *Server) send(ex *capture.Exchange, req *http.Request, fx rewrite.RequestEffects) (*http.Response, error) {
	if fx.Delay > 0 {
		sleepCtx(req.Context(), fx.Delay)
	}
	if gone := clientGoneErr(req.Context()); gone != nil {
		return nil, s.endGone(ex, gone, "before the request was sent")
	}
	if fx.Local != nil {
		// Nothing reads the request body now. Inside a tunnel, what the
		// capture peek left unread would be parsed as the next request:
		// finish discards a small rest, else the tunnel ends after this
		// answer (serveTunnel). On the plain path net/http's server bounds
		// the same; a replay's body is in memory.
		if tb := tunnelBodyFrom(req.Context()); tb != nil {
			tb.finish()
		} else if req.Body != nil {
			req.Body.Close()
		}
		return localResponse(req, fx.Local), nil
	}
	// Never wrap http.NoBody: see prepareRequestBody.
	if fx.UploadBPS > 0 && req.Body != nil && req.Body != http.NoBody {
		req.Body = rewrite.ThrottleContext(req.Context(), req.Body, fx.UploadBPS)
	}
	return s.roundTrip(ex, req)
}

// responsePhase runs the response seam: response rewrites, the response
// breakpoint (holdResponse), the response delay, and the download throttle
// on the body. Its results are holdResponse's.
func (s *Server) responsePhase(ex *capture.Exchange, req *http.Request, resp *http.Response, plan *rewrite.Plan) (*http.Response, func(), error) {
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return resp, nil, nil // tunneled, never rewritten
	}
	fx := plan.ApplyResponse(resp.Header, bodyAllowed(req.Method, resp.StatusCode))
	s.recordRewrites(ex, plan)
	resp, handoff, err := s.holdResponse(ex, req, resp)
	if err != nil {
		return nil, nil, err
	}
	if fx.Delay > 0 {
		sleepCtx(req.Context(), fx.Delay)
		if gone := clientGoneErr(req.Context()); gone != nil {
			resp.Body.Close()
			if handoff != nil {
				handoff()
			}
			return nil, nil, s.endGone(ex, gone, "during the response delay")
		}
	}
	if fx.DownloadBPS > 0 && bodyAllowed(req.Method, resp.StatusCode) {
		resp.Body = rewrite.ThrottleContext(req.Context(), resp.Body, fx.DownloadBPS)
	}
	return resp, handoff, nil
}

// recordRewrites stores the rules that touched ex so far, when that grew.
func (s *Server) recordRewrites(ex *capture.Exchange, plan *rewrite.Plan) {
	if !plan.TakeChanged() {
		return
	}
	hits := plan.Hits()
	out := make([]capture.RewriteHit, len(hits))
	for i, h := range hits {
		out[i] = capture.RewriteHit{RuleID: h.RuleID, Name: h.Name, Actions: h.Actions}
	}
	s.Store.SetRewrites(ex, out)
}

// localResponse builds the response a return-status / mock-body rule
// answers with. Statuses that carry no body (204, 304) get none.
func localResponse(req *http.Request, a *rewrite.LocalAnswer) *http.Response {
	h := http.Header{}
	body := a.Body
	if !bodyAllowed(http.MethodGet, a.Status) {
		body = nil
	} else {
		if a.ContentType != "" {
			h.Set("Content-Type", a.ContentType)
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", a.Status, http.StatusText(a.Status)),
		StatusCode:    a.Status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

// sleepCtx waits d, or until ctx is done (the client went away; the caller
// checks clientGoneErr).
func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
