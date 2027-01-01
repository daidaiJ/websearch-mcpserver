package academic

import (
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"time"

	"websearch/pkg/admission"
	"websearch/pkg/antirobot"
	webclient "websearch/pkg/client"
)

// Metadata queries and DOI lookup use different transports but the same
// upstream quota. Additional repositories share their configured public client.
// Keys never contain an email, query, credential or arbitrary article URL.
type apiRoute struct {
	source, host string
	publicClient *http.Client
	// Loading a different default transport starts a new outbound route. A
	// RoundTripper can be a function, so use its comparable reflect.Value.
	transport reflect.Value
}

type apiCooldown struct {
	code int
	left time.Duration
}

func (e *apiCooldown) Error() string {
	return fmt.Sprintf("HTTP %d cooldown retry_after=%d", e.code, (e.left+time.Second-1)/time.Second)
}

type apiGate struct {
	turn  chan struct{}
	until time.Time
	delay time.Duration
	code  int
}

var apiGates sync.Map // apiRoute -> *apiGate, one per configured upstream

// apiRetryAfterMax caps a server-provided Retry-After so a pathological header
// cannot disable an upstream for hours or days inside this process.
const apiRetryAfterMax = 5 * time.Minute

func academicRequest(client *http.Client, req *http.Request, source string) (*http.Response, error) {
	ctx := req.Context()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if admission.IsDiagnostic(ctx) {
		return webclient.Do(client, req)
	}
	key := apiRoute{source: source, host: req.URL.Host, transport: reflect.ValueOf(http.DefaultTransport)}
	if source == "public" {
		key.publicClient = client
	}
	v, ok := apiGates.Load(key)
	if !ok {
		v, _ = apiGates.LoadOrStore(key, &apiGate{turn: make(chan struct{}, 1)})
	}
	return v.(*apiGate).do(client, req)
}

// Serialize only up to response headers. Waiting requests see the new deadline
// before they can hit the same exhausted API. Other sources remain concurrent.
func (g *apiGate) do(client *http.Client, req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	select {
	case g.turn <- struct{}{}:
		defer func() { <-g.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if left := time.Until(g.until); left > 0 {
		return nil, &apiCooldown{code: g.code, left: left}
	}
	resp, err := webclient.Do(client, req)
	if err != nil || ctx.Err() != nil {
		return resp, err
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		// Do not add another retry on top of the configured transport. A server's
		// explicit deadline takes precedence over the local exponential window.
		wait := antirobot.ParseRetryAfter(resp.Header.Get("Retry-After"))
		if wait > apiRetryAfterMax {
			wait = apiRetryAfterMax
		}
		g.delay = antirobot.NextCooldownDuration(g.delay, 3*time.Second, time.Minute, 0)
		if wait <= 0 {
			wait = g.delay
		}
		g.code = resp.StatusCode
		g.until = time.Now().Add(wait)
	case http.StatusOK, http.StatusNotFound:
		g.delay = 0
	}
	return resp, nil
}
