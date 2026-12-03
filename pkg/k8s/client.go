package k8s

import (
	"context"
	"fmt"
	"time"

	"github.com/uderik/k8s-rollout-restart/pkg/operations"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	typedappsv1 "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// RequestTimeout is the upper bound for a single Kubernetes API request
// (rest.Config.Timeout). It is deliberately generous: it exists to stop a
// stuck API server/connection from hanging the run, not to limit how long a
// rollout may take (that is --timeout, enforced by the waiters).
const RequestTimeout = 60 * time.Second

// Client wraps Kubernetes client with additional functionality
type Client struct {
	clientset kubernetes.Interface
}

// NewClient creates a new Kubernetes client
func NewClient(context string, qps float32, burst int) (*Client, error) {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	configOverrides := &clientcmd.ConfigOverrides{}

	if context != "" {
		configOverrides.CurrentContext = context
	}

	kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
	config, err := kubeConfig.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load Kubernetes config: %w", err)
	}

	// Set the QPS and Burst limits for the client
	config.QPS = qps
	config.Burst = burst
	// Bound every single API request. Long operations (rollout waits) are
	// polling loops made of many short requests, so a per-request timeout
	// never cuts a legitimate wait short, while a hung List/Patch in the
	// execute path can no longer block the run forever.
	config.Timeout = RequestTimeout

	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create Kubernetes clientset: %w", err)
	}

	return &Client{
		clientset: client,
	}, nil
}

// AsK8sClient returns a K8sClient interface implementation
func (c *Client) AsK8sClient() operations.K8sClient {
	return &k8sClientAdapter{
		client: c,
	}
}

// k8sClientAdapter adapts our Client to the operations.K8sClient interface
type k8sClientAdapter struct {
	client *Client
}

func (a *k8sClientAdapter) CoreV1() operations.CoreV1Interface {
	return &coreV1Adapter{
		coreV1: a.client.clientset.CoreV1(),
	}
}

func (a *k8sClientAdapter) AppsV1() operations.AppsV1Interface {
	return &appsV1Adapter{
		appsV1: a.client.clientset.AppsV1(),
	}
}

func (a *k8sClientAdapter) RESTClient() rest.Interface {
	return a.client.clientset.Discovery().RESTClient()
}

// coreV1Adapter adapts CoreV1Interface
type coreV1Adapter struct {
	coreV1 typedcorev1.CoreV1Interface
}

func (a *coreV1Adapter) Pods(namespace string) operations.PodInterface {
	return &podAdapter{pods: a.coreV1.Pods(namespace)}
}

func (a *coreV1Adapter) Nodes() operations.NodeInterface {
	return &nodeAdapter{nodes: a.coreV1.Nodes()}
}

func (a *coreV1Adapter) Namespaces() operations.NamespaceInterface {
	return &namespaceAdapter{namespaces: a.coreV1.Namespaces()}
}

// podAdapter adapts PodInterface
type podAdapter struct {
	pods typedcorev1.PodInterface
}

func (a *podAdapter) List(ctx context.Context, opts metav1.ListOptions) (*corev1.PodList, error) {
	return a.pods.List(ctx, opts)
}

// nodeAdapter adapts NodeInterface
type nodeAdapter struct {
	nodes typedcorev1.NodeInterface
}

func (a *nodeAdapter) List(ctx context.Context, opts metav1.ListOptions) (*corev1.NodeList, error) {
	return a.nodes.List(ctx, opts)
}

func (a *nodeAdapter) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions) (*corev1.Node, error) {
	return a.nodes.Patch(ctx, name, pt, data, opts)
}

// PersistentVolumes implements operations.PersistentVolumeLister.
func (a *coreV1Adapter) PersistentVolumes() operations.PersistentVolumeInterface {
	return &persistentVolumeAdapter{pvs: a.coreV1.PersistentVolumes()}
}

// persistentVolumeAdapter adapts PersistentVolumeInterface
type persistentVolumeAdapter struct {
	pvs typedcorev1.PersistentVolumeInterface
}

func (a *persistentVolumeAdapter) List(ctx context.Context, opts metav1.ListOptions) (*corev1.PersistentVolumeList, error) {
	return a.pvs.List(ctx, opts)
}

// namespaceAdapter adapts NamespaceInterface
type namespaceAdapter struct {
	namespaces typedcorev1.NamespaceInterface
}

func (a *namespaceAdapter) List(ctx context.Context, opts metav1.ListOptions) (*corev1.NamespaceList, error) {
	return a.namespaces.List(ctx, opts)
}

// appsV1Adapter adapts AppsV1Interface
type appsV1Adapter struct {
	appsV1 typedappsv1.AppsV1Interface
}

func (a *appsV1Adapter) Deployments(namespace string) operations.DeploymentInterface {
	return &deploymentAdapter{
		deployments: a.appsV1.Deployments(namespace),
	}
}

func (a *appsV1Adapter) StatefulSets(namespace string) operations.StatefulSetInterface {
	return &statefulSetAdapter{
		statefulsets: a.appsV1.StatefulSets(namespace),
	}
}

func (a *appsV1Adapter) ReplicaSets(namespace string) operations.ReplicaSetInterface {
	return &replicaSetAdapter{
		replicasets: a.appsV1.ReplicaSets(namespace),
	}
}

// deploymentAdapter adapts DeploymentInterface
type deploymentAdapter struct {
	deployments typedappsv1.DeploymentInterface
}

func (a *deploymentAdapter) List(ctx context.Context, opts metav1.ListOptions) (*appsv1.DeploymentList, error) {
	return a.deployments.List(ctx, opts)
}

func (a *deploymentAdapter) Get(ctx context.Context, name string, opts metav1.GetOptions) (*appsv1.Deployment, error) {
	return a.deployments.Get(ctx, name, opts)
}

func (a *deploymentAdapter) Update(ctx context.Context, deployment *appsv1.Deployment, opts metav1.UpdateOptions) (*appsv1.Deployment, error) {
	return a.deployments.Update(ctx, deployment, opts)
}

func (a *deploymentAdapter) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions) (*appsv1.Deployment, error) {
	return a.deployments.Patch(ctx, name, pt, data, opts)
}

// statefulSetAdapter adapts StatefulSetInterface
type statefulSetAdapter struct {
	statefulsets typedappsv1.StatefulSetInterface
}

func (a *statefulSetAdapter) List(ctx context.Context, opts metav1.ListOptions) (*appsv1.StatefulSetList, error) {
	return a.statefulsets.List(ctx, opts)
}

func (a *statefulSetAdapter) Get(ctx context.Context, name string, opts metav1.GetOptions) (*appsv1.StatefulSet, error) {
	return a.statefulsets.Get(ctx, name, opts)
}

func (a *statefulSetAdapter) Update(ctx context.Context, statefulset *appsv1.StatefulSet, opts metav1.UpdateOptions) (*appsv1.StatefulSet, error) {
	return a.statefulsets.Update(ctx, statefulset, opts)
}

func (a *statefulSetAdapter) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions) (*appsv1.StatefulSet, error) {
	return a.statefulsets.Patch(ctx, name, pt, data, opts)
}

// replicaSetAdapter adapts ReplicaSetInterface
type replicaSetAdapter struct {
	replicasets typedappsv1.ReplicaSetInterface
}

func (a *replicaSetAdapter) Get(ctx context.Context, name string, opts metav1.GetOptions) (*appsv1.ReplicaSet, error) {
	return a.replicasets.Get(ctx, name, opts)
}

func (a *replicaSetAdapter) List(ctx context.Context, opts metav1.ListOptions) (*appsv1.ReplicaSetList, error) {
	return a.replicasets.List(ctx, opts)
}
