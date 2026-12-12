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
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/gomega" //nolint:revive
	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	apiextensionsvalidation "k8s.io/apiextensions-apiserver/pkg/apiserver/validation"
	"k8s.io/apimachinery/pkg/conversion"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/yaml"
)

const celTestLimit = 1_000_000

func TestGeneratedCRDsValidateAtMostOneTemplateField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		crdFile    string
		schemaPath []string
		fields     []string
	}{
		{
			name:       "cluster",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml",
			schemaPath: []string{"spec"},
			fields:     []string{"templateInline", "templateRef", "templateOverride", "templateOverrideRef"},
		},
		{
			name:       "machine",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml",
			schemaPath: []string{"spec"},
			fields:     []string{"templateInline", "templateRef", "templateOverride"},
		},
		{
			name:       "machine template",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml",
			schemaPath: []string{"spec", "template", "spec"},
			fields:     []string{"templateInline", "templateRef", "templateOverride"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			structural, validator := generatedCELValidator(t, tt.crdFile, tt.schemaPath...)
			for _, testCase := range templateFieldCases(tt.fields) {
				errs, _ := validator.Validate(
					context.Background(),
					field.NewPath("spec"),
					structural,
					testCase.object,
					nil,
					celTestLimit,
				)
				if testCase.valid {
					g.Expect(errs).To(BeEmpty(), testCase.name)
				} else {
					g.Expect(errs).NotTo(BeEmpty(), testCase.name)
				}
			}
		})
	}
}

func TestGeneratedTemplateRefSchemaIsNameOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		crdFile    string
		schemaPath []string
	}{
		{
			name:       "cluster",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml",
			schemaPath: []string{"spec"},
		},
		{
			name:       "machine",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml",
			schemaPath: []string{"spec"},
		},
		{
			name:       "machine template",
			crdFile:    "infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml",
			schemaPath: []string{"spec", "template", "spec"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			specSchema := generatedJSONSchema(t, tt.crdFile, tt.schemaPath...)
			templateRef, found := specSchema.Properties["templateRef"]
			g.Expect(found).To(BeTrue())
			g.Expect(templateRef.Properties).To(HaveKey("name"))
			g.Expect(templateRef.Properties).NotTo(HaveKey("namespace"))
			g.Expect(templateRef.Required).To(ContainElement("name"))
		})
	}
}

func TestGeneratedMachineCELValidatesImmutableFields(t *testing.T) {
	t.Parallel()

	structural, validator := generatedCELValidator(
		t,
		"infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml",
		"spec",
	)
	tests := []struct {
		name      string
		object    map[string]interface{}
		oldObject map[string]interface{}
		valid     bool
	}{
		{
			name:      "hardwareName can be set",
			object:    map[string]interface{}{"hardwareName": "hardware"},
			oldObject: map[string]interface{}{},
			valid:     true,
		},
		{
			name:      "hardwareName can remain unchanged",
			object:    map[string]interface{}{"hardwareName": "hardware"},
			oldObject: map[string]interface{}{"hardwareName": "hardware"},
			valid:     true,
		},
		{
			name:      "hardwareName cannot change",
			object:    map[string]interface{}{"hardwareName": "new-hardware"},
			oldObject: map[string]interface{}{"hardwareName": "hardware"},
		},
		{
			name:      "hardwareName cannot be removed",
			object:    map[string]interface{}{},
			oldObject: map[string]interface{}{"hardwareName": "hardware"},
		},
		{
			name:      "providerID can be set",
			object:    map[string]interface{}{"providerID": "tinkerbell://hardware"},
			oldObject: map[string]interface{}{},
			valid:     true,
		},
		{
			name:      "providerID can remain unchanged",
			object:    map[string]interface{}{"providerID": "tinkerbell://hardware"},
			oldObject: map[string]interface{}{"providerID": "tinkerbell://hardware"},
			valid:     true,
		},
		{
			name:      "providerID cannot change",
			object:    map[string]interface{}{"providerID": "tinkerbell://other"},
			oldObject: map[string]interface{}{"providerID": "tinkerbell://hardware"},
		},
		{
			name:      "providerID cannot be removed",
			object:    map[string]interface{}{},
			oldObject: map[string]interface{}{"providerID": "tinkerbell://hardware"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			errs, _ := validator.Validate(
				context.Background(),
				field.NewPath("spec"),
				structural,
				tt.object,
				tt.oldObject,
				celTestLimit,
			)
			if tt.valid {
				g.Expect(errs).To(BeEmpty())
			} else {
				g.Expect(errs).NotTo(BeEmpty())
			}
		})
	}
}

func TestGeneratedMachineTemplateCELValidatesSpecImmutability(t *testing.T) {
	t.Parallel()

	structural, validator := generatedCELValidator(
		t,
		"infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml",
		"spec",
	)
	oldObject := map[string]interface{}{
		"template": map[string]interface{}{
			"spec": map[string]interface{}{"templateInline": "original"},
		},
	}
	tests := []struct {
		name   string
		object map[string]interface{}
		valid  bool
	}{
		{
			name: "unchanged spec is valid",
			object: map[string]interface{}{
				"template": map[string]interface{}{
					"spec": map[string]interface{}{"templateInline": "original"},
				},
			},
			valid: true,
		},
		{
			name: "changed spec is rejected",
			object: map[string]interface{}{
				"template": map[string]interface{}{
					"spec": map[string]interface{}{"templateInline": "changed"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			errs, _ := validator.Validate(
				context.Background(),
				field.NewPath("spec"),
				structural,
				tt.object,
				oldObject,
				celTestLimit,
			)
			if tt.valid {
				g.Expect(errs).To(BeEmpty())
			} else {
				g.Expect(errs).NotTo(BeEmpty())
			}
		})
	}
}

func TestGeneratedMachineSchemaValidatesHardwareAffinityWeight(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	jsonSchema := generatedJSONSchema(
		t,
		"infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml",
	)
	internalSchema := &apiextensions.JSONSchemaProps{}
	err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(jsonSchema, internalSchema, conversion.Scope(nil))
	g.Expect(err).NotTo(HaveOccurred())
	validator, _, err := apiextensionsvalidation.NewSchemaValidator(internalSchema)
	g.Expect(err).NotTo(HaveOccurred())

	tests := []struct {
		weight int64
		valid  bool
	}{
		{weight: 0},
		{weight: 1, valid: true},
		{weight: 100, valid: true},
		{weight: 101},
	}
	for _, tt := range tests {
		object := map[string]interface{}{
			"apiVersion": "infrastructure.cluster.x-k8s.io/v1beta1",
			"kind":       "TinkerbellMachine",
			"metadata":   map[string]interface{}{"name": "machine", "namespace": "default"},
			"spec": map[string]interface{}{
				"hardwareAffinity": map[string]interface{}{
					"preferred": []interface{}{
						map[string]interface{}{
							"weight": tt.weight,
							"hardwareAffinityTerm": map[string]interface{}{
								"labelSelector": map[string]interface{}{},
							},
						},
					},
				},
			},
		}
		errs := apiextensionsvalidation.ValidateCustomResource(field.NewPath(""), object, validator)
		if tt.valid {
			g.Expect(errs).To(BeEmpty(), "weight %d", tt.weight)
		} else {
			g.Expect(errs).NotTo(BeEmpty(), "weight %d", tt.weight)
		}
	}
}

type templateFieldCase struct {
	name   string
	object map[string]interface{}
	valid  bool
}

func templateFieldCases(fields []string) []templateFieldCase {
	cases := []templateFieldCase{{name: "no template field", object: map[string]interface{}{}, valid: true}}

	for i, field := range fields {
		cases = append(cases, templateFieldCase{
			name:   "one field: " + field,
			object: map[string]interface{}{field: templateFieldValue(field)},
			valid:  true,
		})
		for _, other := range fields[i+1:] {
			cases = append(cases, templateFieldCase{
				name: "two fields: " + field + " and " + other,
				object: map[string]interface{}{
					field: templateFieldValue(field),
					other: templateFieldValue(other),
				},
			})
		}
	}

	return cases
}

func templateFieldValue(field string) interface{} {
	if field == "templateRef" || field == "templateOverrideRef" {
		return map[string]interface{}{"name": "example"}
	}

	return "template data"
}

func generatedCELValidator(t *testing.T, crdFile string, schemaPath ...string) (*apiextensionsschema.Structural, *cel.Validator) {
	t.Helper()

	jsonSchema := generatedJSONSchema(t, crdFile, schemaPath...)
	internalSchema := &apiextensions.JSONSchemaProps{}
	if err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(jsonSchema, internalSchema, conversion.Scope(nil)); err != nil {
		t.Fatalf("converting generated CRD schema to internal schema: %v", err)
	}

	structural, err := apiextensionsschema.NewStructural(internalSchema)
	if err != nil {
		t.Fatalf("converting generated CRD schema to structural schema: %v", err)
	}

	validator := cel.NewValidator(structural, false, celTestLimit)
	if validator == nil {
		t.Fatal("generated CRD schema has no CEL validator")
	}

	return structural, validator
}

func generatedJSONSchema(t *testing.T, crdFile string, schemaPath ...string) *apiextensionsv1.JSONSchemaProps {
	t.Helper()

	crdPath := filepath.Join("..", "..", "config", "crd", "bases", crdFile)
	data, err := os.ReadFile(crdPath) //nolint:gosec // The CRD paths are fixed test fixtures.
	if err != nil {
		t.Fatalf("reading generated CRD %q: %v", crdPath, err)
	}

	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := yaml.Unmarshal(data, crd); err != nil {
		t.Fatalf("unmarshalling generated CRD %q: %v", crdPath, err)
	}
	if len(crd.Spec.Versions) == 0 || crd.Spec.Versions[0].Schema == nil {
		t.Fatalf("generated CRD %q has no version schema", crdPath)
	}

	jsonSchema := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	for _, property := range schemaPath {
		next, ok := jsonSchema.Properties[property]
		if !ok {
			t.Fatalf("generated CRD %q has no schema property %q", crdPath, property)
		}
		jsonSchema = &next
	}

	return jsonSchema
}
