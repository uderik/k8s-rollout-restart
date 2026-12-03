package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeNamespaceList(t *testing.T) {
	t.Run("valid and deduplicated preserving first-seen order", func(t *testing.T) {
		tests := []struct {
			name     string
			input    []string
			explicit bool
			want     []string
		}{
			{
				name:     "not explicitly set and empty",
				input:    nil,
				explicit: false,
				want:     []string{},
			},
			{
				name:     "default ignore-namespaces preserved",
				input:    []string{"karpenter"},
				explicit: false,
				want:     []string{"karpenter"},
			},
			{
				name:     "single namespace",
				input:    []string{"app"},
				explicit: true,
				want:     []string{"app"},
			},
			{
				name:     "duplicates collapsed preserving order",
				input:    []string{"app1", "app2", "app1"},
				explicit: true,
				want:     []string{"app1", "app2"},
			},
			{
				name:     "multiple duplicates preserving first-seen order",
				input:    []string{"beta", "alpha", "beta", "gamma", "alpha"},
				explicit: true,
				want:     []string{"beta", "alpha", "gamma"},
			},
			{
				name:     "whitespace trimmed before deduplication",
				input:    []string{" app1 ", "app2", "app1", "\tapp2\t"},
				explicit: true,
				want:     []string{"app1", "app2"},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				orig := append([]string(nil), tt.input...)
				got, err := normalizeNamespaceList("namespace", tt.input, tt.explicit)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
				assert.Equal(t, orig, tt.input, "input slice must not be mutated")
			})
		}
	})

	t.Run("rejects empty and whitespace-only values", func(t *testing.T) {
		tests := []struct {
			name     string
			flagName string
			input    []string
			explicit bool
			wantErr  string
		}{
			{
				name:     "explicit empty namespace slice",
				flagName: "namespace",
				input:    []string{},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "explicit nil namespace slice",
				flagName: "namespace",
				input:    nil,
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "single empty namespace item",
				flagName: "namespace",
				input:    []string{""},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "whitespace-only namespace item",
				flagName: "namespace",
				input:    []string{"   "},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "trailing empty item",
				flagName: "namespace",
				input:    []string{"app", ""},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "leading whitespace item",
				flagName: "namespace",
				input:    []string{" ", "app"},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "middle empty item",
				flagName: "namespace",
				input:    []string{"app", "", "web"},
				explicit: true,
				wantErr:  "--namespace",
			},
			{
				name:     "empty item rejected even when explicit is false",
				flagName: "namespace",
				input:    []string{"app", ""},
				explicit: false,
				wantErr:  "--namespace",
			},
			{
				name:     "explicit empty ignore-namespaces",
				flagName: "ignore-namespaces",
				input:    []string{},
				explicit: true,
				wantErr:  "--ignore-namespaces",
			},
			{
				name:     "ignore-namespaces with empty entry",
				flagName: "ignore-namespaces",
				input:    []string{"karpenter", ""},
				explicit: true,
				wantErr:  "--ignore-namespaces",
			},
			{
				name:     "ignore-namespaces with blank entry",
				flagName: "ignore-namespaces",
				input:    []string{" ", "karpenter"},
				explicit: true,
				wantErr:  "--ignore-namespaces",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := normalizeNamespaceList(tt.flagName, tt.input, tt.explicit)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			})
		}
	})
}

func TestFilterIgnoredNamespaces(t *testing.T) {
	all := []string{"kube-system", "app", "karpenter", "kube-public", "monitoring", "app", "payments"}
	ignored := []string{" karpenter ", "monitoring"}
	origAll := append([]string(nil), all...)
	origIgnored := append([]string(nil), ignored...)

	got := filterIgnoredNamespaces(all, ignored)
	assert.Equal(t, []string{"app", "payments"}, got)
	assert.Equal(t, origAll, all, "allNames must not be mutated")
	assert.Equal(t, origIgnored, ignored, "ignored must not be mutated")

	// All namespaces ignored -> empty slice.
	assert.Empty(t, filterIgnoredNamespaces([]string{"kube-system", "kube-public", "karpenter"}, []string{"karpenter"}))

	// Nil ignored still excludes kube-system and kube-public.
	assert.Equal(t, []string{"default"}, filterIgnoredNamespaces([]string{"kube-system", "default", "kube-public"}, nil))
}

func TestNamespaceFlags_Parsing(t *testing.T) {
	parseNS := func(args ...string) ([]string, error) {
		var ns []string
		cmd := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return nil }}
		cmd.Flags().StringSliceVarP(&ns, "namespace", "n", []string{}, "")
		require.NoError(t, cmd.ParseFlags(args))
		return normalizeNamespaceList("namespace", ns, cmd.Flags().Changed("namespace"))
	}

	got, err := parseNS("-n", "app1,app2,app1")
	require.NoError(t, err)
	assert.Equal(t, []string{"app1", "app2"}, got)

	got, err = parseNS("-n", " app1 , app2 , app1 ")
	require.NoError(t, err)
	assert.Equal(t, []string{"app1", "app2"}, got)

	got, err = parseNS("-n", "app1", "-n", "app2", "-n", "app1")
	require.NoError(t, err)
	assert.Equal(t, []string{"app1", "app2"}, got)

	for _, bad := range [][]string{
		{"-n", ""},
		{"--namespace="},
		{"-n", " "},
		{"-n", "app,"},
		{"-n", ",app"},
		{"-n", " ,app"},
		{"-n", "app,,web"},
	} {
		_, err := parseNS(bad...)
		assert.Error(t, err, "args %v must be rejected", bad)
	}

	parseIgnore := func(args ...string) ([]string, error) {
		var ig []string
		cmd := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return nil }}
		cmd.Flags().StringSliceVar(&ig, "ignore-namespaces", []string{"karpenter"}, "")
		require.NoError(t, cmd.ParseFlags(args))
		return normalizeNamespaceList("ignore-namespaces", ig, cmd.Flags().Changed("ignore-namespaces"))
	}

	// Omitted flag preserves default [karpenter].
	got, err = parseIgnore()
	require.NoError(t, err)
	assert.Equal(t, []string{"karpenter"}, got)

	got, err = parseIgnore("--ignore-namespaces", " karpenter , monitoring , karpenter ")
	require.NoError(t, err)
	assert.Equal(t, []string{"karpenter", "monitoring"}, got)

	for _, bad := range [][]string{
		{"--ignore-namespaces="},
		{"--ignore-namespaces", ""},
		{"--ignore-namespaces", " "},
		{"--ignore-namespaces", "karpenter,"},
		{"--ignore-namespaces", " ,karpenter"},
	} {
		_, err := parseIgnore(bad...)
		assert.Error(t, err, "args %v must be rejected", bad)
	}
}

func TestRootCommand_NamespaceValidationBeforeClusterAccess(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "neither -n nor -A",
			args:    []string{"--dry-run"},
			wantErr: "no namespaces specified",
		},
		{
			name:    "empty -n",
			args:    []string{"--dry-run", "-n", ""},
			wantErr: "--namespace",
		},
		{
			name:    "blank -n",
			args:    []string{"--dry-run", "-n", "   "},
			wantErr: "--namespace",
		},
		{
			name:    "trailing comma in -n",
			args:    []string{"--dry-run", "-n", "app,"},
			wantErr: "--namespace",
		},
		{
			name:    "leading blank item in -n",
			args:    []string{"--dry-run", "-n", " ,app"},
			wantErr: "--namespace",
		},
		{
			name:    "explicit empty --ignore-namespaces",
			args:    []string{"--dry-run", "-A", "--ignore-namespaces="},
			wantErr: "--ignore-namespaces",
		},
		{
			name:    "empty item in --ignore-namespaces",
			args:    []string{"--dry-run", "-A", "--ignore-namespaces", "karpenter,"},
			wantErr: "--ignore-namespaces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := newFakeAPI(t, baseFakeRoutes())
			_, err := runCLI(t, api.URL, tt.args...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Equal(t, 0, api.count("GET", "/"), "validation must fail before any cluster API call")
		})
	}
}

func TestRootCommand_NamespaceDeduplication(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "comma duplicate", args: []string{"-n", "app,app"}},
		{name: "trimmed duplicate", args: []string{"-n", " app , app "}},
		{name: "repeated flag", args: []string{"-n", "app", "-n", "app"}},
	} {
		for _, mode := range []string{"--dry-run", "--execute"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				api := newFakeAPI(t, baseFakeRoutes())
				args := append([]string{mode, "-o", "json", "--resources", "deployments", "--timeout", "30"}, tc.args...)
				out, err := runCLI(t, api.URL, args...)
				require.NoError(t, err, "output:\n%s", out)

				wantPlan := []string{
					"  - deployments: 1 to restart",
					"    * app/web",
				}
				if gotPlan := planLines(t, out); !reflect.DeepEqual(gotPlan, wantPlan) {
					t.Errorf("plan = %q, want %q", gotPlan, wantPlan)
				}

				wantPatches := 0
				if mode == "--execute" {
					wantPatches = 1
				}
				assert.Equal(t, wantPatches, api.count("PATCH", "/apis/apps/v1/namespaces/app/deployments/web"),
					"duplicate namespace must not patch deployment twice")
			})
		}
	}
}

func TestRootCommand_NamespaceDeduplicationPreservesOrder(t *testing.T) {
	const (
		otherPod = `{"kind":"Pod","apiVersion":"v1","metadata":{"name":"api-1","namespace":"other","uid":"uid-pod-2"},` +
			`"spec":{"nodeName":"n1","containers":[{"name":"c","image":"nginx"}]},"status":{"phase":"Running"}}`
		otherDep = `{"kind":"Deployment","apiVersion":"apps/v1","metadata":{"name":"api","namespace":"other","uid":"uid-api",` +
			`"generation":2,"creationTimestamp":"2020-01-01T00:00:00Z"},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"api"}},` +
			`"template":{"metadata":{"labels":{"app":"api"}},"spec":{"containers":[{"name":"c","image":"nginx"}]}}},` +
			`"status":{"observedGeneration":2,"replicas":1,"updatedReplicas":1,"readyReplicas":1,"availableReplicas":1}}`
	)
	routes := withRoutes(map[string]fakeRoute{
		"GET /api/v1/namespaces/other/pods":                    {body: fmt.Sprintf(`{"kind":"PodList","apiVersion":"v1","metadata":{},"items":[%s]}`, otherPod)},
		"GET /apis/apps/v1/namespaces/other/deployments":       {body: fmt.Sprintf(`{"kind":"DeploymentList","apiVersion":"apps/v1","metadata":{},"items":[%s]}`, otherDep)},
		"GET /apis/apps/v1/namespaces/other/deployments/api":   {body: otherDep},
		"PATCH /apis/apps/v1/namespaces/other/deployments/api": {body: otherDep},
		"GET /apis/apps/v1/namespaces/other/statefulsets":      {body: `{"kind":"StatefulSetList","apiVersion":"apps/v1","metadata":{},"items":[]}`},
		"GET /apis/apps/v1/namespaces/other/replicasets":       {body: `{"kind":"ReplicaSetList","apiVersion":"apps/v1","metadata":{},"items":[]}`},
	})

	api := newFakeAPI(t, routes)
	out, err := runCLI(t, api.URL, "--dry-run", "-n", "other,app,other", "-o", "json", "--resources", "deployments", "--timeout", "30")
	require.NoError(t, err, "output:\n%s", out)

	wantPlan := []string{
		"  - deployments: 2 to restart",
		"    * other/api",
		"    * app/web",
	}
	assert.Equal(t, wantPlan, planLines(t, out))
}

func nsListBody(names ...string) string {
	items := make([]string, 0, len(names))
	for _, n := range names {
		items = append(items, fmt.Sprintf(`{"kind":"Namespace","apiVersion":"v1","metadata":{"name":%q}}`, n))
	}
	return fmt.Sprintf(`{"kind":"NamespaceList","apiVersion":"v1","metadata":{},"items":[%s]}`, strings.Join(items, ","))
}

func TestRootCommand_AllNamespacesDoesNotMutateGlobal(t *testing.T) {
	routes := withRoutes(map[string]fakeRoute{
		"GET /api/v1/namespaces": {body: nsListBody("kube-system", "kube-public", "karpenter", "ignored", "app")},
	})
	api := newFakeAPI(t, routes)

	kubeconfig := filepath.Join(t.TempDir(), "config")
	cfg := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: fake
  cluster:
    server: %s
contexts:
- name: fake-ctx
  context:
    cluster: fake
    user: fake
users:
- name: fake
  user: {}
current-context: fake-ctx
`, api.URL)
	require.NoError(t, os.WriteFile(kubeconfig, []byte(cfg), 0o600))
	t.Setenv("KUBECONFIG", kubeconfig)

	resetRootFlags(t)
	t.Cleanup(func() {
		resetRootFlags(t)
		rootCmd.SetArgs(nil)
	})

	// Run twice without resetting flags between runs to verify the package-level
	// namespaces slice is never mutated or accumulated across runs.
	for run := 1; run <= 2; run++ {
		rootCmd.SetArgs([]string{
			"--context", "fake-ctx",
			"--execute", "-A",
			"--ignore-namespaces", " karpenter , ignored , karpenter ",
			"-o", "json",
			"--resources", "deployments",
			"--timeout", "30",
		})
		var err error
		out := captureStdout(t, func() { err = rootCmd.Execute() })
		require.NoError(t, err, "run %d failed:\n%s", run, out)

		assert.Empty(t, namespaces, "run %d must not mutate package-level namespaces slice", run)
		assert.Equal(t, []string{
			"  - deployments: 1 to restart",
			"    * app/web",
		}, planLines(t, out), "run %d plan must list app/web exactly once", run)
		assert.Equal(t, run, api.count("PATCH", "/apis/apps/v1/namespaces/app/deployments/web"),
			"run %d must patch app/web exactly once", run)
	}
}

func TestRootCommand_AllNamespacesDefaultIgnoreAndEmptyResult(t *testing.T) {
	t.Run("default ignore-namespaces skips karpenter and system namespaces", func(t *testing.T) {
		routes := withRoutes(map[string]fakeRoute{
			"GET /api/v1/namespaces": {body: nsListBody("kube-system", "kube-public", "karpenter", "app")},
		})
		api := newFakeAPI(t, routes)
		out, err := runCLI(t, api.URL, "--dry-run", "-A", "-o", "json", "--resources", "deployments", "--timeout", "30")
		require.NoError(t, err, "output:\n%s", out)
		assert.Equal(t, []string{
			"  - deployments: 1 to restart",
			"    * app/web",
		}, planLines(t, out))
		assert.Equal(t, 0, api.count("GET", "/apis/apps/v1/namespaces/karpenter/"))
		assert.Equal(t, 0, api.count("GET", "/apis/apps/v1/namespaces/kube-system/"))
		assert.Equal(t, 0, api.count("GET", "/apis/apps/v1/namespaces/kube-public/"))
	})

	t.Run("all cluster namespaces ignored returns error", func(t *testing.T) {
		routes := withRoutes(map[string]fakeRoute{
			"GET /api/v1/namespaces": {body: nsListBody("kube-system", "kube-public", "karpenter")},
		})
		api := newFakeAPI(t, routes)
		_, err := runCLI(t, api.URL, "--dry-run", "-A", "-o", "json", "--resources", "deployments", "--timeout", "30")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no namespaces specified")
	})
}
