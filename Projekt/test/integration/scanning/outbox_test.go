package scanning_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"iacscanner/internal/platform/identity"
	"iacscanner/internal/scanning/app"
	"iacscanner/test/integration/findingsserver"
)

var findingsReader = identity.Identity{UserID: 50, Permissions: []string{"findings:read"}}

type finding struct {
	RuleID   string `json:"rule_id"`
	Resource string `json:"resource"`
	Status   string `json:"status"`
}

// findingsOf lists the findings of the repository straight from the findings module.
func findingsOf(t *testing.T, findingsURL string) []finding {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, findingsURL+"/findings?repository="+url.QueryEscape(repo), nil)
	if err != nil {
		t.Fatal(err)
	}
	findingsReader.WriteHeaders(req.Header)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []finding
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// switchable forwards to findings while up and answers 503 while down.
type switchable struct {
	up   atomic.Bool
	next http.Handler
}

func newSwitchable(t *testing.T, findingsURL string) (*switchable, string) {
	t.Helper()
	target, err := url.Parse(findingsURL)
	if err != nil {
		t.Fatal(err)
	}
	s := &switchable{next: httputil.NewSingleHostReverseProxy(target)}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv.URL
}

func (s *switchable) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.up.Load() {
		http.Error(w, "findings is down", http.StatusServiceUnavailable)
		return
	}
	s.next.ServeHTTP(w, r)
}

func TestScanEventCreatesFindings(t *testing.T) {
	t.Parallel()
	findings := findingsserver.Start(t)
	a := newAPI(t, findings.URL)

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated)
	if n := a.DeliverPending(t); n != 1 {
		t.Fatalf("relay tried %d events, want 1", n)
	}

	got := findingsOf(t, findings.URL)
	if len(got) != 3 {
		t.Fatalf("findings = %+v, want 3", got)
	}
	for _, f := range got {
		if f.Status != "open" {
			t.Errorf("finding %s is %s, want open", f.Resource, f.Status)
		}
	}
	if rows := a.outbox(t); len(rows) != 1 || !rows[0].delivered {
		t.Errorf("outbox = %+v, want the event delivered", rows)
	}
	if a.DeliverPending(t) != 0 {
		t.Error("a delivered event was sent again")
	}
}

func TestFixedProblemIsResolvedByNextScan(t *testing.T) {
	t.Parallel()
	findings := findingsserver.Start(t)
	a := newAPI(t, findings.URL)

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated)
	a.DeliverPending(t)
	a.Clock.Advance(time.Minute) // the next scan is newer
	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: secureTerraform})).
		Expect(t, http.StatusCreated)
	a.DeliverPending(t)

	for _, f := range findingsOf(t, findings.URL) {
		if f.Status != "resolved" {
			t.Errorf("finding %s is %s, want resolved", f.Resource, f.Status)
		}
	}
}

func TestEventWaitsWhileFindingsIsDownAndArrivesLater(t *testing.T) {
	t.Parallel()
	findings := findingsserver.Start(t)
	link, linkURL := newSwitchable(t, findings.URL)
	a := newAPI(t, linkURL)

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated)
	a.DeliverPending(t)

	if rows := a.outbox(t); len(rows) != 1 || rows[0].delivered || rows[0].attempts != 1 {
		t.Fatalf("outbox = %+v, want one pending event after one failed attempt", rows)
	}
	if a.DeliverPending(t) != 0 {
		t.Error("the event was retried before its retry delay")
	}

	link.up.Store(true)
	a.Clock.Advance(app.RetryDelay(1))
	a.DeliverPending(t)

	if rows := a.outbox(t); !rows[0].delivered {
		t.Errorf("outbox = %+v, want the event delivered", rows)
	}
	if got := findingsOf(t, findings.URL); len(got) != 3 {
		t.Errorf("findings = %+v, want 3", got)
	}
}

func TestEventRejectedByFindingsIsNotRetried(t *testing.T) {
	t.Parallel()
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"bad event"}`, http.StatusBadRequest)
	}))
	t.Cleanup(rejecting.Close)
	a := newAPI(t, rejecting.URL)

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf"})).Expect(t, http.StatusCreated)
	a.DeliverPending(t)
	a.Clock.Advance(time.Hour)

	if n := a.DeliverPending(t); n != 0 {
		t.Errorf("relay tried %d events, want 0", n)
	}
	if rows := a.outbox(t); len(rows) != 1 || !rows[0].rejected || rows[0].delivered {
		t.Errorf("outbox = %+v, want the event rejected", rows)
	}
}

// crashingPublisher stops the relay in the middle of a delivery, as a killed process would:
// the event is claimed but never marked.
type crashingPublisher struct{ stop context.CancelFunc }

func (p crashingPublisher) Publish(ctx context.Context, _ app.OutboxEvent) error {
	p.stop()
	return ctx.Err()
}

func TestEventOfCrashedRelayIsDeliveredAfterLease(t *testing.T) {
	t.Parallel()
	findings := findingsserver.Start(t)
	a := newAPI(t, findings.URL)
	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated)

	ctx, stop := context.WithCancel(context.Background())
	if _, err := a.NewRelay(crashingPublisher{stop: stop}).DeliverPending(ctx); err == nil {
		t.Fatal("the crashed relay reported no error")
	}
	if rows := a.outbox(t); rows[0].delivered || rows[0].attempts != 0 {
		t.Fatalf("outbox = %+v, want the event still pending and unmarked", rows)
	}

	a.Clock.Advance(app.ClaimLease - time.Second)
	if a.DeliverPending(t) != 0 {
		t.Error("another relay took the event while it was still claimed")
	}
	a.Clock.Advance(time.Second)
	if a.DeliverPending(t) != 1 {
		t.Fatal("the event was not delivered after the lease")
	}
	if got := findingsOf(t, findings.URL); len(got) != 3 {
		t.Errorf("findings = %+v, want 3", got)
	}
}

// countingPublisher counts deliveries per event and is slow, so two relays overlap.
type countingPublisher struct {
	mu    sync.Mutex
	count map[string]int
}

func (p *countingPublisher) Publish(_ context.Context, ev app.OutboxEvent) error {
	time.Sleep(20 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count[ev.ID]++
	return nil
}

func TestTwoRelaysNeverSendTheSameEvent(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	const scans = 10
	for range scans {
		a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf"})).Expect(t, http.StatusCreated)
	}
	pub := &countingPublisher{count: map[string]int{}}

	var wg sync.WaitGroup
	for range 2 {
		relay := a.NewRelay(pub)
		wg.Go(func() {
			for {
				n, err := relay.DeliverPending(context.Background())
				if err != nil {
					t.Error(err)
					return
				}
				if n == 0 {
					return
				}
			}
		})
	}
	wg.Wait()

	if len(pub.count) != scans {
		t.Errorf("delivered %d events, want %d", len(pub.count), scans)
	}
	for id, n := range pub.count {
		if n != 1 {
			t.Errorf("event %s delivered %d times, want 1", id, n)
		}
	}
}
