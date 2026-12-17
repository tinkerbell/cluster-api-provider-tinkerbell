/*
Copyright 2022 The Tinkerbell Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1beta1

import (
	tinkv1 "github.com/tinkerbell/tinkerbell/api/v1alpha1/tinkerbell"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// MachineFinalizer allows ReconcileTinkerbellMachine to clean up Tinkerbell resources before
	// removing it from the apiserver.
	MachineFinalizer = "infrastructure.cluster.x-k8s.io/tinkerbellmachine"

	// MachineLegacyFinalizer is the old finalizer name without a path separator.
	// Kept for backward-compatible removal during upgrades.
	MachineLegacyFinalizer = "tinkerbellmachine.infrastructure.cluster.x-k8s.io"
)

// TinkerbellMachineConfig defines the user-configurable fields of a TinkerbellMachine.
// +kubebuilder:validation:XValidation:rule="(has(self.templateInline) ? 1 : 0) + (has(self.templateRef) ? 1 : 0) + (self.?templateOverride.orValue(\"\") != \"\" ? 1 : 0) <= 1",message="at most one of templateInline, templateRef, or templateOverride may be set"
type TinkerbellMachineConfig struct {
	// ImageLookupFormat is the URL naming format for machine images used by the built-in
	// default template. When unset, the cluster's format is used. Supports substitutions
	// for {{.BaseRegistry}}, {{.OSDistro}}, {{.OSVersion}} and {{.KubernetesVersion}} with
	// the base URL, OS distribution, OS version, and kubernetes version, respectively.
	// BaseRegistry will be the value in ImageLookupBaseRegistry or ghcr.io/tinkerbell/cluster-api-provider-tinkerbell
	// (the default), OSDistro will be the value in ImageLookupOSDistro or ubuntu (the default),
	// OSVersion will be the value in ImageLookupOSVersion or default based on the OSDistro
	// (if known), and the kubernetes version as defined by the packages produced by
	// kubernetes/release: v1.13.0, v1.12.5-mybuild.1, or v1.17.3. For example, the default
	// image format of {{.BaseRegistry}}/{{.OSDistro}}-{{.OSVersion}}:{{.KubernetesVersion}}.gz will
	// attempt to pull the image from that location. See also: https://golang.org/pkg/text/template/
	// +optional
	//
	// Deprecated: Only the built-in default template uses this field. Use TemplateInline or TemplateRef.
	ImageLookupFormat string `json:"imageLookupFormat,omitempty"`

	// ImageLookupBaseRegistry is the base Registry URL that is used for pulling images,
	// if not set, the default will be to use ghcr.io/tinkerbell/cluster-api-provider-tinkerbell.
	// +optional
	//
	// Deprecated: Only the built-in default template uses this field. Use TemplateInline or TemplateRef.
	ImageLookupBaseRegistry string `json:"imageLookupBaseRegistry,omitempty"`

	// ImageLookupOSDistro is the name of the OS distro to use when fetching machine images,
	// if not set it will default to ubuntu.
	// +optional
	//
	// Deprecated: Only the built-in default template uses this field. Use TemplateInline or TemplateRef.
	ImageLookupOSDistro string `json:"imageLookupOSDistro,omitempty"`

	// ImageLookupOSVersion is the version of the OS distribution to use when fetching machine
	// images. If not set it will default based on ImageLookupOSDistro.
	// +optional
	//
	// Deprecated: Only the built-in default template uses this field. Use TemplateInline or TemplateRef.
	ImageLookupOSVersion string `json:"imageLookupOSVersion,omitempty"`

	// TemplateOverride selects a Tinkerbell template for this machine when its Hardware has
	// no template annotation. Mutually exclusive with TemplateInline and TemplateRef.
	// You can learn more about Tinkerbell templates here: https://tinkerbell.org/docs/concepts/templates/
	// +optional
	//
	// Deprecated: Use TemplateInline instead.
	TemplateOverride string `json:"templateOverride,omitempty"`

	// TemplateInline is an inline Tinkerbell Template definition for this machine. It is used
	// when the selected Hardware has no template annotation, before the cluster's template.
	// Mutually exclusive with TemplateRef and TemplateOverride.
	//
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=65536
	TemplateInline string `json:"templateInline,omitempty"`

	// TemplateRef is the name of a Tinkerbell Template object to use for this
	// machine. It is used when the selected Hardware has no template annotation, before the
	// cluster's template, and resolves in the namespace of the selected Hardware.
	// Mutually exclusive with TemplateInline and TemplateOverride.
	//
	// +optional
	TemplateRef *LocalObjectRef `json:"templateRef,omitempty"`

	// HardwareAffinity allows filtering for hardware.
	// +optional
	HardwareAffinity *HardwareAffinity `json:"hardwareAffinity,omitempty"`

	// BootOptions are options that control the booting of Hardware.
	// +optional
	BootOptions BootOptions `json:"bootOptions,omitempty"`
}

// TinkerbellMachineSpec defines the desired state of TinkerbellMachine.
type TinkerbellMachineSpec struct {
	TinkerbellMachineConfig `json:",inline"`

	// Those fields are set programmatically, but they cannot be re-constructed from "state of the world", so
	// we put them in spec instead of status.
	HardwareName string `json:"hardwareName,omitempty"`

	// providerID must match the provider ID as seen on the node object corresponding to this machine.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	ProviderID string `json:"providerID,omitempty"`
}

// BootOptions are options that control the booting of Hardware.
type BootOptions struct {
	// ISOURL is the URL of the ISO that will be one-time booted.
	// A HardwareRef that contains a spec.BmcRef must be provided.
	//
	// The format of the ISOURL must be http://$IP:$Port/iso/hook.iso
	// The name of the ISO file must have the .iso extension, but the name can be anything.
	// The $IP and $Port should generally point to the IP and Port of the Smee server
	// as this is where the ISO patching endpoint lives.
	// The controller will append the MAC address of the hardware in the ISO URL
	// right before the iso file name in the URL.
	// MAC address is then used to retrieve hardware specific information such as
	// IPAM info, custom kernel cmd line args and populate the worker ID for the tink worker/agent.
	// For ex. the above format would be replaced to http://$IP:$Port/iso/<macAddress>/hook.iso
	//
	// BootMode must be set to "isoboot".
	// +optional
	// +kubebuilder:validation:Format=uri
	ISOURL string `json:"isoURL,omitempty"`

	// BootMode is the type of booting that will be done. One of "netboot", "isoboot", or "customboot".
	// +optional
	// +kubebuilder:validation:Enum=netboot;isoboot;iso;customboot
	BootMode tinkv1.BootMode `json:"bootMode,omitempty"`

	// CustombootConfig is the configuration for the "customboot" boot mode.
	// This allows users to define custom BMC Actions.
	CustombootConfig tinkv1.CustombootConfig `json:"custombootConfig,omitempty,omitzero"`
}

// HardwareAffinity defines the required and preferred hardware affinities.
type HardwareAffinity struct {
	// Required are the required hardware affinity terms.  The terms are OR'd together, hardware must match one term to
	// be considered.
	// +optional
	Required []HardwareAffinityTerm `json:"required,omitempty"`
	// Preferred are the preferred hardware affinity terms. Hardware matching these terms are preferred according to the
	// weights provided, but are not required.
	// +optional
	Preferred []WeightedHardwareAffinityTerm `json:"preferred,omitempty"`
}

// HardwareAffinityTerm is used to select for a particular existing hardware resource.
type HardwareAffinityTerm struct {
	// LabelSelector is used to select for particular hardware by label.
	LabelSelector metav1.LabelSelector `json:"labelSelector"`
}

// WeightedHardwareAffinityTerm is a HardwareAffinityTerm with an associated weight.  The weights of all the matched
// WeightedHardwareAffinityTerm fields are added per-hardware to find the most preferred hardware.
type WeightedHardwareAffinityTerm struct {
	// Weight associated with matching the corresponding hardwareAffinityTerm, in the range 1-100.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	Weight int32 `json:"weight"`
	// HardwareAffinityTerm is the term associated with the corresponding weight.
	HardwareAffinityTerm HardwareAffinityTerm `json:"hardwareAffinityTerm"`
}

// TinkerbellMachineStatus defines the observed state of TinkerbellMachine.
type TinkerbellMachineStatus struct {
	// Ready is true when the provider resource is ready.
	// +optional
	Ready bool `json:"ready"`

	// Initialization provides observations of the TinkerbellMachine initialization process.
	// NOTE: Fields in this struct are part of the Cluster API contract and are used to orchestrate initial Machine provisioning.
	// +optional
	Initialization *TinkerbellMachineInitializationStatus `json:"initialization,omitempty"`

	// Addresses contains the Tinkerbell device associated addresses.
	Addresses []corev1.NodeAddress `json:"addresses,omitempty"`

	// Phase is the current provisioning phase of the TinkerbellMachine.
	// +optional
	// +kubebuilder:validation:Enum=Pending;Provisioning;Failed;Provisioned
	Phase TinkerbellMachinePhase `json:"phase,omitempty"`

	// TargetNamespace is the resolved namespace where Tinkerbell resources
	// (Template, Workflow, Job) for this machine are created.
	// It is computed once during hardware selection and persisted so that subsequent
	// reconcile loops (including deletion when the Hardware object may be gone) always
	// target the correct namespace without re-deriving it.
	// +optional
	TargetNamespace string `json:"targetNamespace,omitempty"`

	// Conditions defines current service state of the TinkerbellMachine.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Any transient errors that occur during the reconciliation of Machines
	// can be added as events to the Machine object and/or logged in the
	// controller's output.
	// +optional
	ErrorReason *string `json:"errorReason,omitempty"`

	// ErrorMessage will be set in the event that there is a terminal problem
	// reconciling the Machine and will contain a more verbose string suitable
	// for logging and human consumption.
	//
	// This field should not be set for transitive errors that a controller
	// faces that are expected to be fixed automatically over
	// time (like service outages), but instead indicate that something is
	// fundamentally wrong with the Machine's spec or the configuration of
	// the controller, and that manual intervention is required. Examples
	// of terminal errors would be invalid combinations of settings in the
	// spec, values that are unsupported by the controller, or the
	// responsible controller itself being critically misconfigured.
	//
	// Any transient errors that occur during the reconciliation of Machines
	// can be added as events to the Machine object and/or logged in the
	// controller's output.
	// +optional
	ErrorMessage *string `json:"errorMessage,omitempty"`
}

// TinkerbellMachineInitializationStatus provides observations of the TinkerbellMachine initialization process.
// +kubebuilder:validation:MinProperties=1
type TinkerbellMachineInitializationStatus struct {
	// provisioned is true when the infrastructure provider reports that the Machine's infrastructure is fully provisioned.
	// NOTE: this field is part of the Cluster API contract, and it is used to orchestrate initial Machine provisioning.
	// +optional
	Provisioned *bool `json:"provisioned,omitempty"`
}

// GetConditions returns the conditions for the TinkerbellMachine.
func (m *TinkerbellMachine) GetConditions() []metav1.Condition {
	return m.Status.Conditions
}

// SetConditions sets the conditions on the TinkerbellMachine.
func (m *TinkerbellMachine) SetConditions(conditions []metav1.Condition) {
	m.Status.Conditions = conditions
}

// +kubebuilder:subresource:status
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=tinkerbellmachines,scope=Namespaced,categories=cluster-api
// +kubebuilder:storageversion
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".metadata.labels.cluster\\.x-k8s\\.io/cluster-name",description="Cluster to which this TinkerbellMachine belongs"
// +kubebuilder:printcolumn:name="Hardware",type="string",JSONPath=".spec.hardwareName",description="Claimed Tinkerbell Hardware"
// +kubebuilder:printcolumn:name="Machine",type="string",JSONPath=".metadata.ownerReferences[?(@.kind==\"Machine\")].name",description="Machine object which owns this TinkerbellMachine"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase",description="Infrastructure provisioning phase"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp",description="Time duration since creation of TinkerbellMachine"
// +kubebuilder:printcolumn:name="Provider ID",type="string",JSONPath=".spec.providerID",description="Tinkerbell provider ID",priority=1
// +kubebuilder:printcolumn:name="Paused",type="string",JSONPath=".status.conditions[?(@.type==\"Paused\")].status",description="Reconciliation paused",priority=1

// TinkerbellMachine is the Schema for the tinkerbellmachines API.
type TinkerbellMachine struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TinkerbellMachineSpec   `json:"spec,omitempty"`
	Status TinkerbellMachineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TinkerbellMachineList contains a list of TinkerbellMachine.
type TinkerbellMachineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TinkerbellMachine `json:"items"`
}
