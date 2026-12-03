package k8s

import (
	"context"
	"testing"

	"github.com/uderik/k8s-rollout-restart/pkg/operations"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestK8sClientAdapterInterfaces(t *testing.T) {
	clientset := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web-1"}},
		&corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "pv-1"}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web"}},
		&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "db"}},
		&appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web-rs"}},
	)
	client := &Client{clientset: clientset}
	k8sClient := client.AsK8sClient()
	ctx := context.Background()

	coreV1 := k8sClient.CoreV1()
	if pods, err := coreV1.Pods("default").List(ctx, metav1.ListOptions{}); err != nil || len(pods.Items) != 1 {
		t.Fatalf("Pods.List: err=%v len=%d", err, len(pods.Items))
	}
	if nodes, err := coreV1.Nodes().List(ctx, metav1.ListOptions{}); err != nil || len(nodes.Items) != 1 {
		t.Fatalf("Nodes.List: err=%v len=%d", err, len(nodes.Items))
	}
	if namespaces, err := coreV1.Namespaces().List(ctx, metav1.ListOptions{}); err != nil || len(namespaces.Items) != 1 {
		t.Fatalf("Namespaces.List: err=%v len=%d", err, len(namespaces.Items))
	}
	pvLister, ok := coreV1.(operations.PersistentVolumeLister)
	if !ok {
		t.Fatalf("CoreV1 adapter does not implement operations.PersistentVolumeLister")
	}
	if pvs, err := pvLister.PersistentVolumes().List(ctx, metav1.ListOptions{}); err != nil || len(pvs.Items) != 1 {
		t.Fatalf("PersistentVolumes.List: err=%v len=%d", err, len(pvs.Items))
	}

	appsV1 := k8sClient.AppsV1()
	if deps, err := appsV1.Deployments("default").List(ctx, metav1.ListOptions{}); err != nil || len(deps.Items) != 1 {
		t.Fatalf("Deployments.List: err=%v len=%d", err, len(deps.Items))
	}
	if stss, err := appsV1.StatefulSets("default").List(ctx, metav1.ListOptions{}); err != nil || len(stss.Items) != 1 {
		t.Fatalf("StatefulSets.List: err=%v len=%d", err, len(stss.Items))
	}
	if rss, err := appsV1.ReplicaSets("default").List(ctx, metav1.ListOptions{}); err != nil || len(rss.Items) != 1 {
		t.Fatalf("ReplicaSets.List: err=%v len=%d", err, len(rss.Items))
	}
}

func TestDeploymentAdapter_GetReadsLive(t *testing.T) {
	const ns, name = "default", "web"
	newDep := func(version string) *appsv1.Deployment {
		return &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: ns,
				Name:      name,
				Labels:    map[string]string{"version": version},
			},
		}
	}
	clientset := fake.NewSimpleClientset(newDep("1"))
	adapter := (&Client{clientset: clientset}).AsK8sClient().AppsV1().Deployments(ns)
	ctx := context.Background()

	got, err := adapter.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if got.Labels["version"] != "1" {
		t.Fatalf("want version 1, got %q", got.Labels["version"])
	}

	if _, err := clientset.AppsV1().Deployments(ns).Update(ctx, newDep("2"), metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err = adapter.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if got.Labels["version"] != "2" {
		t.Fatalf("readiness Get must read live; want version 2, got %q", got.Labels["version"])
	}
}

func TestStatefulSetAdapter_GetReadsLive(t *testing.T) {
	const ns, name = "default", "db"
	newSts := func(version string) *appsv1.StatefulSet {
		return &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: ns,
				Name:      name,
				Labels:    map[string]string{"version": version},
			},
		}
	}
	clientset := fake.NewSimpleClientset(newSts("1"))
	adapter := (&Client{clientset: clientset}).AsK8sClient().AppsV1().StatefulSets(ns)
	ctx := context.Background()

	got, err := adapter.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if got.Labels["version"] != "1" {
		t.Fatalf("want version 1, got %q", got.Labels["version"])
	}

	if _, err := clientset.AppsV1().StatefulSets(ns).Update(ctx, newSts("2"), metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err = adapter.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if got.Labels["version"] != "2" {
		t.Fatalf("readiness Get must read live; want version 2, got %q", got.Labels["version"])
	}
}
