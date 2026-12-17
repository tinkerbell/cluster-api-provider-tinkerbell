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
	"context"
	"testing"

	. "github.com/onsi/gomega" //nolint:revive // one day we will remove gomega

	"github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
)

func Test_tinkerbell_machine_template_rejects_machine_only_fields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec v1beta1.TinkerbellMachineTemplateConfig
	}{
		{
			name: "hardwareName",
			spec: v1beta1.TinkerbellMachineTemplateConfig{HardwareName: "server-1"},
		},
		{
			name: "providerID",
			spec: v1beta1.TinkerbellMachineTemplateConfig{ProviderID: "tinkerbell://server-1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			template := &v1beta1.TinkerbellMachineTemplate{
				Spec: v1beta1.TinkerbellMachineTemplateSpec{
					Template: v1beta1.TinkerbellMachineTemplateResource{Spec: tt.spec},
				},
			}

			_, err := template.ValidateCreate(context.Background(), template)
			g.Expect(err).To(HaveOccurred())
		})
	}
}

func Test_tinkerbell_machine_template_allows_empty_machine_only_fields(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)
	template := &v1beta1.TinkerbellMachineTemplate{}

	_, err := template.ValidateCreate(context.Background(), template)
	g.Expect(err).NotTo(HaveOccurred())
}
