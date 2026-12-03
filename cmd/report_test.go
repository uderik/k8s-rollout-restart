package cmd

import (
	"bufio"
	stdcontext "context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/uderik/k8s-rollout-restart/pkg/logger"
	"github.com/uderik/k8s-rollout-restart/pkg/reporter"
)

func assertAllLinesValidJSON(t *testing.T, out string) {
	t.Helper()
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines++
		if !json.Valid([]byte(line)) {
			t.Errorf("non-JSON stdout line in -o json mode: %q", line)
		}
	}
	if lines == 0 {
		t.Fatalf("expected at least one JSON line on stdout")
	}
}

// RBAC Forbidden on nodes and unused workload types (e.g. statefulsets when
// restarting only deployments) must be warnings in the initial/final report
// and must not abort either dry-run or execute.
func TestInitialReport_ForbiddenNodesAndStatefulSetsDoNotAbortRun(t *testing.T) {
	for _, mode := range []string{"--dry-run", "--execute"} {
		for _, format := range []string{"text", "json"} {
			t.Run(mode+"_"+format, func(t *testing.T) {
				api := newFakeAPI(t, withRoutes(map[string]fakeRoute{
					"GET /api/v1/nodes":                             statusRoute(403, "Forbidden"),
					"GET /apis/apps/v1/namespaces/app/statefulsets": statusRoute(403, "Forbidden"),
				}))
				out, err := runCLI(t, api.URL, mode, "-n", "app", "-o", format,
					"--resources", "deployments", "--timeout", "30")
				if err != nil {
					t.Fatalf("expected run to succeed despite forbidden nodes/statefulsets, got: %v\noutput:\n%s", err, out)
				}
				if !strings.Contains(out, "failed to list nodes") {
					t.Errorf("expected warning for forbidden nodes lookup:\n%s", out)
				}
				if !strings.Contains(out, "failed to list statefulsets in namespace app") {
					t.Errorf("expected warning for forbidden statefulsets lookup:\n%s", out)
				}
				if format == "json" {
					assertAllLinesValidJSON(t, out)
					if !strings.Contains(out, `"deployments":1`) {
						t.Errorf("expected partial report with deployments:1 in JSON output:\n%s", out)
					}
					if strings.Contains(out, `"daemonSets"`) {
						t.Errorf("JSON output must not contain unused daemonSets field:\n%s", out)
					}
				} else {
					if !strings.Contains(out, "Deployments: 1") {
						t.Errorf("expected partial report with Deployments: 1 in text output:\n%s", out)
					}
				}
				if mode == "--execute" {
					if n := api.count("PATCH", "/apis/apps/v1/namespaces/app/deployments/web"); n != 1 {
						t.Errorf("expected Deployment app/web to be patched once, got %d", n)
					}
				}
			})
		}
	}
}

// A forbidden namespace during initialReport must warn and continue into
// planPhases, where the planning error stops the run cleanly before any
// mutation and reports the accessible namespace's targets as not started.
func TestInitialReport_ForbiddenNamespaceStillReachesPlanFailure(t *testing.T) {
	api := newFakeAPI(t, withRoutes(map[string]fakeRoute{
		"GET /api/v1/namespaces/bad/pods":               statusRoute(403, "Forbidden"),
		"GET /apis/apps/v1/namespaces/bad/deployments":  statusRoute(403, "Forbidden"),
		"GET /apis/apps/v1/namespaces/bad/statefulsets": statusRoute(403, "Forbidden"),
	}))
	out, err := runCLI(t, api.URL, "--execute", "-n", "bad,app", "-o", "json",
		"--resources", "deployments", "--skip-wait", "--timeout", "5")
	if err == nil {
		t.Fatalf("expected planning failure for forbidden namespace\noutput:\n%s", out)
	}
	assertAllLinesValidJSON(t, out)
	if strings.Contains(err.Error(), "failed to generate initial report") {
		t.Errorf("run aborted in initialReport instead of reaching planning: %v", err)
	}
	if !strings.Contains(err.Error(), "failed to plan deployments") ||
		!strings.Contains(err.Error(), "deployment app/web: not started due to earlier failure") {
		t.Errorf("expected planning failure and not-started app/web, got: %v", err)
	}
	if n := api.count("PATCH", "/"); n != 0 {
		t.Errorf("expected 0 PATCHes when planning fails, got %d", n)
	}
}

func TestGenerateInitialReport_CanceledContextWarnsAndReturnsNil(t *testing.T) {
	ctx, cancel := stdcontext.WithCancel(stdcontext.Background())
	cancel()

	log := logger.NewLogger(true)
	log.SetFormat(logger.JSONFormat)
	rep := reporter.NewReporter(nil, reporter.WithLogger(log))

	var report *reporter.ClusterState
	out := captureStdout(t, func() {
		report = generateInitialReport(ctx, log, rep, []string{"app"}, 5*time.Second)
	})
	if report != nil {
		t.Fatalf("expected nil report on canceled context, got %+v", report)
	}
	assertAllLinesValidJSON(t, out)
	if !strings.Contains(out, "Failed to generate initial report") {
		t.Errorf("expected warning message in output:\n%s", out)
	}
}

func TestPrintClusterReport_NilReportSafeInTextAndJSON(t *testing.T) {
	if got := countUnschedulableNodes(nil); got != 0 {
		t.Fatalf("countUnschedulableNodes(nil) = %d, want 0", got)
	}

	t.Run("text", func(t *testing.T) {
		log := logger.NewLogger(true)
		var err error
		out := captureStdout(t, func() {
			err = printClusterReport(log, "Initial cluster state", nil, restartFlags{deployments: true})
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "Initial cluster state unavailable") {
			t.Errorf("expected unavailable warning in text output, got:\n%s", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		log := logger.NewLogger(true)
		log.SetFormat(logger.JSONFormat)
		var err error
		out := captureStdout(t, func() {
			err = printClusterReport(log, "Initial cluster state", nil, restartFlags{deployments: true, outputJSON: true})
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertAllLinesValidJSON(t, out)
		if strings.TrimSpace(out) == "null" {
			t.Errorf("must not emit JSON null for nil report")
		}
		var entry logger.LogEntry
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &entry); err != nil {
			t.Fatalf("expected JSON LogEntry, got %q: %v", out, err)
		}
		if entry.Level != logger.WarningLevel || entry.Message != "Initial cluster state unavailable" {
			t.Errorf("unexpected log entry: %+v", entry)
		}
	})
}
