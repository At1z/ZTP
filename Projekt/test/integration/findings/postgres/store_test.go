// Tests of the findings store where HTTP cannot place the race: a scan committing between
// the load and the save of a triage.
package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/domain"
	findingsdb "iacscanner/internal/findings/postgres"
	"iacscanner/internal/platform/postgres"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func TestTriageDoesNotMoveLastSeenBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.NewPool(t)
	if err := postgres.Migrate(ctx, pool, findingsdb.Schema, findingsdb.Migrations()); err != nil {
		t.Fatal(err)
	}
	store := findingsdb.NewStore(pool)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	svc := app.NewService(store, func() time.Time { return now })
	scan := func(id string, at time.Time) {
		t.Helper()
		_, err := svc.IngestScan(ctx, domain.ScanResult{
			EventID: "event-" + id, ScanID: id, Repository: "acme/infra", ScannedAt: at,
			Violations: []domain.Detection{{
				RuleID: "SG_OPEN_TO_WORLD", Severity: domain.SeverityHigh, File: "main.tf",
				Resource: "aws_security_group.web", Message: "open",
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, second := now.Add(-2*time.Hour), now.Add(-time.Hour)
	scan("scan-1", first)
	findings, err := store.ListFindings(ctx, app.Filter{Repository: "acme/infra"})
	if err != nil || len(findings) != 1 {
		t.Fatalf("findings = %v, %v; want one", findings, err)
	}
	loaded := findings[0] // the analyst's triage has read the finding...

	scan("scan-2", second) // ...a scan sees it again: last_seen moves, the version does not...

	err = loaded.Triage(domain.Triage{Target: domain.StatusAcknowledged, ExpectedVersion: 1, By: domain.Actor{UserID: 10}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateFinding(ctx, loaded); err != nil { // ...and the triage is saved.
		t.Fatal(err)
	}

	saved, err := store.Finding(ctx, loaded.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st := saved.State(); st.Status != domain.StatusAcknowledged || !st.LastSeen.Equal(second) {
		t.Errorf("saved = %s, last seen %s; want acknowledged, last seen %s", st.Status, st.LastSeen, second)
	}
}
