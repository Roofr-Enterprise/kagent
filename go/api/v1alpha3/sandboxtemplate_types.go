// Copyright 2026 The kagent Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha3

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

const SandboxTemplateKind = "SandboxTemplate"

// SandboxTemplateWorkload identifies available software without selecting an agent
// or guest entrypoint. The consumer owns startup.
type SandboxTemplateWorkload struct {
	// Image is an OCI image reference pinned by sha256 digest.
	// +kubebuilder:validation:Pattern=`^[^[:space:]@]+@sha256:[a-f0-9]{64}$`
	// +required
	Image string `json:"image"`
}

// SandboxTemplateSpec defines standalone sandbox environment configuration.
type SandboxTemplateSpec struct {
	// Workspace selects the repository captured during preparation. The
	// workload image must include Git when a Git source is configured.
	// +optional
	Workspace *WorkspaceSpec `json:"workspace,omitempty"`

	// Workload selects the immutable runtime image.
	// +required
	Workload SandboxTemplateWorkload `json:"workload"`

	// Env supplies runtime environment defaults.
	// Credential references do not grant permission to read the referenced Secret.
	// +optional
	// +kubebuilder:validation:MaxItems=100
	// +listType=map
	// +listMapKey=name
	Env []RuntimeEnvVar `json:"env,omitempty"`

	// Substrate configures compute placement and snapshot storage. References are
	// resolved in this template's namespace.
	// +required
	Substrate RuntimeSubstratePolicy `json:"substrate"`

	// Volumes provisions Substrate external (CSI) volumes for each Sandbox.
	// Each Sandbox gets its own volume, created on first resume and deleted
	// with the Sandbox. Requires Substrate's ExternalVolumes preview gate and
	// a registered ExternalVolumeClass.
	// +optional
	// +kubebuilder:validation:MaxItems=8
	// +listType=map
	// +listMapKey=name
	Volumes []SandboxExternalVolume `json:"volumes,omitempty"`

	// Resources overrides the controller's config.sandboxes CPU and memory
	// limits for Sandboxes created from this template. Omitted limits use the
	// controller defaults.
	// +optional
	Resources *HarnessResources `json:"resources,omitempty"`

	// EgressPolicyRefs grants additional access in this template's namespace.
	// Changes update the access of existing sandboxes without restarting them.
	// Names are unique across kinds.
	// +optional
	// +kubebuilder:validation:MaxItems=16
	// +listType=map
	// +listMapKey=name
	EgressPolicyRefs []EgressPolicyReference `json:"egressPolicyRefs,omitempty"`
}

// SandboxExternalVolume is a per-Sandbox volume provisioned through a
// Substrate ExternalVolumeClass.
type SandboxExternalVolume struct {
	// Name is the volume name inside the actor template.
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,30}[a-z0-9])?$`
	// +required
	Name string `json:"name"`
	// MountPath is the absolute path inside the sandbox. It must not be
	// /data or under /data or /run/kagent, which kagent owns.
	// +kubebuilder:validation:Pattern=`^/.+`
	// +kubebuilder:validation:XValidation:rule="!(self == '/data' || self.startsWith('/data/') || self.startsWith('/run/kagent'))",message="mountPath must not be /data, under /data, or under /run/kagent"
	// +required
	MountPath string `json:"mountPath"`
	// Capacity is the requested volume size.
	// +required
	Capacity resource.Quantity `json:"capacity"`
	// ExternalVolumeClass names a Substrate ExternalVolumeClass.
	// +kubebuilder:validation:MinLength=1
	// +required
	ExternalVolumeClass string `json:"externalVolumeClass"`
}

// SandboxTemplateConditionEgressPoliciesApplied reports grant admission independently of Ready.
const SandboxTemplateConditionEgressPoliciesApplied = "EgressPoliciesApplied"

// SandboxTemplateStatus reports preparation of the current template inputs.
type SandboxTemplateStatus struct {
	// ObservedGeneration is the generation considered by preparation.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report runtime readiness and independent egress grant admission.
	// EgressPoliciesApplied is False for EgressPolicyNotFound, InvalidEgressPolicy,
	// InvalidKind, or EgressGrantConflict; Applied means all grants are admitted.
	// Grant issues do not affect Ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +genclient
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=sandboxtemplates,singular=sandboxtemplate,scope=Namespaced,categories=kagent
// +kubebuilder:printcolumn:name="Image",type="string",JSONPath=".spec.workload.image"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// SandboxTemplate defines standalone sandbox configuration. Creating one does not
// allocate a user sandbox. The controller prepares its reusable runtime.
type SandboxTemplate struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec SandboxTemplateSpec `json:"spec"`

	// +optional
	Status SandboxTemplateStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SandboxTemplateList contains SandboxTemplate resources.
type SandboxTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SandboxTemplate `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &SandboxTemplate{}, &SandboxTemplateList{})
		return nil
	})
}
