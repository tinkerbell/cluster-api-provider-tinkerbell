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

package v1beta1_test

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
)

func TestMachineConfigJSONRoundTrip(t *testing.T) {
	t.Parallel()

	config := v1beta1.TinkerbellMachineConfig{
		ImageLookupFormat:       "registry/{{.OSDistro}}:{{.OSVersion}}",
		ImageLookupBaseRegistry: "registry.example",
		ImageLookupOSDistro:     "ubuntu",
		ImageLookupOSVersion:    "24.04",
		TemplateOverride:        "legacy template",
		TemplateInline:          "inline template",
		TemplateRef:             &v1beta1.LocalObjectRef{Name: "template"},
		HardwareAffinity: &v1beta1.HardwareAffinity{
			Required: []v1beta1.HardwareAffinityTerm{{LabelSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{"role": "worker"},
			}}},
		},
		BootOptions: v1beta1.BootOptions{ISOURL: "https://example.test/boot.iso"},
	}

	data, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("marshalling machine config: %v", err)
	}

	var machineSpec v1beta1.TinkerbellMachineSpec
	if err := json.Unmarshal(data, &machineSpec); err != nil {
		t.Fatalf("unmarshalling machine spec: %v", err)
	}

	if diff := cmp.Diff(config, machineSpec.TinkerbellMachineConfig); diff != "" {
		t.Fatalf("config did not survive the JSON round trip (-want +got):\n%s", diff)
	}
}
