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

// TinkerbellMachinePhase describes the provisioning phase of a TinkerbellMachine.
type TinkerbellMachinePhase string

const (
	// TinkerbellMachinePhasePending indicates that the Workflow is not created, preparing, or pending.
	TinkerbellMachinePhasePending TinkerbellMachinePhase = "Pending"
	// TinkerbellMachinePhaseProvisioning indicates that the Workflow is running or post-processing.
	TinkerbellMachinePhaseProvisioning TinkerbellMachinePhase = "Provisioning"
	// TinkerbellMachinePhaseFailed indicates that the Workflow failed or timed out.
	TinkerbellMachinePhaseFailed TinkerbellMachinePhase = "Failed"
	// TinkerbellMachinePhaseProvisioned indicates that the Workflow succeeded or Hardware is provisioned.
	TinkerbellMachinePhaseProvisioned TinkerbellMachinePhase = "Provisioned"
)

// LocalObjectRef refers to an object in the same namespace as the selected Hardware.
type LocalObjectRef struct {
	// Name is the name of the object.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	Name string `json:"name"`
}

// TinkerbellMachineTemplateResource describes the data needed to create a TinkerbellMachine from a template.
type TinkerbellMachineTemplateResource struct {
	// Spec is the specification of the desired behavior of the machine.
	Spec TinkerbellMachineTemplateConfig `json:"spec"`
}

// TinkerbellMachineTemplateConfig defines the machine configuration used by a TinkerbellMachineTemplate.
// HardwareName and ProviderID remain in the schema so the admission webhook can reject them instead
// of the API server silently pruning them.
type TinkerbellMachineTemplateConfig struct {
	TinkerbellMachineConfig `json:",inline"`

	// HardwareName must not be set in a template.
	// +optional
	HardwareName string `json:"hardwareName,omitempty"`

	// ProviderID must not be set in a template.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	ProviderID string `json:"providerID,omitempty"`
}
