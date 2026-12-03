package operations

import (
	"github.com/uderik/k8s-rollout-restart/pkg/logger"
	corev1 "k8s.io/api/core/v1"
)

// podFilter holds pod-level selection filters (labels, annotations, and
// container images) shared by DeploymentOperations and StatefulSetOperations.
// Constructed via newPodFilter, it parses and caches the filter values once;
// struct-literal instances built without a constructor (e.g. in unit tests)
// fall back to parsing the raw slices on demand without mutating the receiver.
type podFilter struct {
	podLabels            []string
	podAnnotations       []string
	containerImages      []string          // restart only resources whose pods run a matching container image
	parsedPodLabels      map[string]string // cached parsed pod labels
	parsedPodAnnotations map[string]string // cached parsed pod annotations
	parsedImages         []string          // cached non-empty container image substrings
	parsed               bool
}

// newPodFilter parses and caches pod label, annotation, and container image
// filters, warning via log on any malformed label or annotation entries.
func newPodFilter(podLabels, podAnnotations, containerImages []string, log *logger.Logger) podFilter {
	parsedLabels, err := ParseLabelsOrAnnotationsStrict(podLabels)
	if err != nil && log != nil {
		log.Warning("Ignoring malformed pod label filters: %v", err)
	}
	parsedAnnotations, err := ParseLabelsOrAnnotationsStrict(podAnnotations)
	if err != nil && log != nil {
		log.Warning("Ignoring malformed pod annotation filters: %v", err)
	}
	return podFilter{
		podLabels:            podLabels,
		podAnnotations:       podAnnotations,
		containerImages:      containerImages,
		parsedPodLabels:      parsedLabels,
		parsedPodAnnotations: parsedAnnotations,
		parsedImages:         nonEmptyStrings(containerImages),
		parsed:               true,
	}
}

// requiredPodLabels returns the parsed pod label requirements. Instances built
// without newPodFilter (tests) are parsed on the fly.
func (f *podFilter) requiredPodLabels() map[string]string {
	if !f.parsed {
		return ParseLabelsOrAnnotations(f.podLabels)
	}
	return f.parsedPodLabels
}

// requiredPodAnnotations returns the parsed pod annotation requirements.
func (f *podFilter) requiredPodAnnotations() map[string]string {
	if !f.parsed {
		return ParseLabelsOrAnnotations(f.podAnnotations)
	}
	return f.parsedPodAnnotations
}

// requiredContainerImages returns the non-empty container image substrings.
func (f *podFilter) requiredContainerImages() []string {
	if !f.parsed {
		return nonEmptyStrings(f.containerImages)
	}
	return f.parsedImages
}

// hasPodFilters reports whether any pod-level filter (labels, annotations, or
// container image) is active, based on the parsed (valid) filter values.
func (f *podFilter) hasPodFilters() bool {
	return len(f.requiredPodLabels()) > 0 ||
		len(f.requiredPodAnnotations()) > 0 ||
		len(f.requiredContainerImages()) > 0
}

// podMatchesFilters reports whether a pod satisfies all active pod-level
// filters (required labels AND required annotations AND container image).
func (f *podFilter) podMatchesFilters(pod *corev1.Pod) bool {
	return f.podHasRequiredLabels(pod.Labels) &&
		f.podHasRequiredAnnotations(pod.Annotations) &&
		podMatchesParsedImages(pod, f.requiredContainerImages())
}

// podHasRequiredLabels checks if a pod has all the required labels.
func (f *podFilter) podHasRequiredLabels(podLabels map[string]string) bool {
	return MatchesRequirements(podLabels, f.requiredPodLabels())
}

// podHasRequiredAnnotations checks if a pod has all the required annotations.
func (f *podFilter) podHasRequiredAnnotations(podAnnotations map[string]string) bool {
	return MatchesRequirements(podAnnotations, f.requiredPodAnnotations())
}
