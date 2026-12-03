package operations

import (
	"testing"

	"github.com/uderik/k8s-rollout-restart/pkg/logger"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPodFilter_CachedViaConstructor(t *testing.T) {
	labels := []string{"app=web", "malformed"}
	annotations := []string{"istio.io/rev=canary", "=emptykey"}
	images := []string{"", "nginx:1.27", ""}

	f := newPodFilter(labels, annotations, images, logger.NewLogger(false))
	if !f.parsed {
		t.Fatal("newPodFilter must mark filter as parsed")
	}
	if !f.hasPodFilters() {
		t.Fatal("expected hasPodFilters() to be true")
	}

	// Mutate the raw slices after construction: cached parsed values must be used
	// rather than re-parsing the raw slices on every pod check.
	labels[0] = "app=mutated"
	annotations[0] = "istio.io/rev=mutated"
	images[1] = "mutated:9.9"

	matchingPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Labels:      map[string]string{"app": "web"},
			Annotations: map[string]string{"istio.io/rev": "canary"},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Image: "registry.example/nginx:1.27"}},
		},
	}
	if !f.podMatchesFilters(matchingPod) {
		t.Errorf("expected cached filter to match original values")
	}

	nonMatchingPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Labels:      map[string]string{"app": "mutated"},
			Annotations: map[string]string{"istio.io/rev": "mutated"},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Image: "mutated:9.9"}},
		},
	}
	if f.podMatchesFilters(nonMatchingPod) {
		t.Errorf("filter must not re-parse mutated raw slices when already cached")
	}
}

func TestPodFilter_LazyFallback(t *testing.T) {
	// Struct literal built without newPodFilter (as used in unit tests).
	f := podFilter{
		podLabels:       []string{"tier=db", "bad"},
		podAnnotations:  []string{"role=primary"},
		containerImages: []string{"", "postgres:16"},
	}
	if f.parsed {
		t.Fatal("struct literal must not be marked parsed")
	}
	if !f.hasPodFilters() {
		t.Fatal("expected hasPodFilters() to be true")
	}

	match := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Labels:      map[string]string{"tier": "db"},
			Annotations: map[string]string{"role": "primary"},
		},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Image: "docker.io/library/postgres:16-alpine"}},
		},
	}
	if !f.podMatchesFilters(match) {
		t.Errorf("lazy fallback should match valid pod")
	}

	wrongImage := match.DeepCopy()
	wrongImage.Spec.InitContainers[0].Image = "redis:7"
	if f.podMatchesFilters(wrongImage) {
		t.Errorf("lazy fallback should reject pod with non-matching image")
	}
}

func TestPodFilter_ConstructorParity(t *testing.T) {
	labels := []string{"env=prod"}
	annotations := []string{"sidecar.istio.io/inject=true"}
	images := []string{"proxyv2:1.27"}

	d := NewDeploymentOperations(nil, 1, 5, false, nil, labels, annotations, images, false)
	s := NewStatefulSetOperations(nil, 1, 5, false, nil, labels, annotations, images, false)

	if !d.parsed || !s.parsed {
		t.Fatalf("both constructors must cache parsed filters (deployment=%v, statefulset=%v)", d.parsed, s.parsed)
	}

	pods := []*corev1.Pod{
		{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      map[string]string{"env": "prod"},
				Annotations: map[string]string{"sidecar.istio.io/inject": "true"},
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Image: "istio/proxyv2:1.27.1"}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      map[string]string{"env": "staging"},
				Annotations: map[string]string{"sidecar.istio.io/inject": "true"},
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Image: "istio/proxyv2:1.27.1"}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      map[string]string{"env": "prod"},
				Annotations: map[string]string{"sidecar.istio.io/inject": "true"},
			},
			Spec: corev1.PodSpec{
				EphemeralContainers: []corev1.EphemeralContainer{
					{EphemeralContainerCommon: corev1.EphemeralContainerCommon{Image: "istio/proxyv2:1.27.1"}},
				},
			},
		},
	}

	want := []bool{true, false, true}
	for i, pod := range pods {
		gotD := d.podMatchesFilters(pod)
		gotS := s.podMatchesFilters(pod)
		if gotD != want[i] || gotS != want[i] {
			t.Errorf("pod[%d]: deployment=%v, statefulset=%v, want %v", i, gotD, gotS, want[i])
		}
	}
}
