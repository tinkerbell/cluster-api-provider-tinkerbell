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
	"strings"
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

func TestGeneratedTemplateFieldSchemas(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		crdFile         string
		schemaPath      []string
		wantOverrideRef bool
	}{
		{
			name:            "cluster",
			crdFile:         "infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml",
			schemaPath:      []string{"spec"},
			wantOverrideRef: true,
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
			if tt.wantOverrideRef {
				g.Expect(specSchema.Properties).To(HaveKey("templateOverrideRef"))
			} else {
				g.Expect(specSchema.Properties).NotTo(HaveKey("templateOverrideRef"))
				g.Expect(specSchema.Properties["imageLookupBaseRegistry"].Default).To(BeNil())
				g.Expect(specSchema.Properties["imageLookupOSDistro"].Default).To(BeNil())
			}
			if tt.name == "machine template" {
				g.Expect(specSchema.Properties).To(HaveKey("hardwareName"))
				g.Expect(specSchema.Properties).To(HaveKey("providerID"))
			}
		})
	}
}

func TestGeneratedCRDsValidateTemplateSources(t *testing.T) {
	t.Parallel()

	const (
		clusterCRD  = "infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml"
		machineCRD  = "infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml"
		templateCRD = "infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml"
	)
	ref := map[string]interface{}{"name": "template"}
	nsRef := map[string]interface{}{"name": "template", "namespace": "default"}
	tests := []struct {
		name           string
		crd            string
		wrapInTemplate bool
		spec           map[string]interface{}
		valid          bool
	}{
		{name: "cluster single source", crd: clusterCRD, spec: map[string]interface{}{"templateInline": "inline"}, valid: true},
		{name: "cluster only override ref", crd: clusterCRD, spec: map[string]interface{}{"templateOverrideRef": nsRef}, valid: true},
		{name: "cluster only ref", crd: clusterCRD, spec: map[string]interface{}{"templateRef": ref}, valid: true},
		{name: "cluster no source", crd: clusterCRD, spec: map[string]interface{}{}, valid: true},
		{name: "cluster inline and ref", crd: clusterCRD, spec: map[string]interface{}{"templateInline": "inline", "templateRef": ref}},
		{name: "cluster override and override ref", crd: clusterCRD, spec: map[string]interface{}{"templateOverride": "override", "templateOverrideRef": nsRef}},
		{name: "cluster ref and override ref", crd: clusterCRD, spec: map[string]interface{}{"templateRef": ref, "templateOverrideRef": nsRef}},
		{name: "cluster empty inline", crd: clusterCRD, spec: map[string]interface{}{"templateInline": ""}},
		{name: "cluster empty inline with override", crd: clusterCRD, spec: map[string]interface{}{"templateInline": "", "templateOverride": "override"}},
		{name: "cluster empty override with ref", crd: clusterCRD, spec: map[string]interface{}{"templateOverride": "", "templateRef": ref}, valid: true},
		{name: "machine single source", crd: machineCRD, spec: map[string]interface{}{"templateRef": ref}, valid: true},
		{name: "machine only override", crd: machineCRD, spec: map[string]interface{}{"templateOverride": "override"}, valid: true},
		{name: "machine inline and override", crd: machineCRD, spec: map[string]interface{}{"templateInline": "inline", "templateOverride": "override"}},
		{name: "machine ref and override", crd: machineCRD, spec: map[string]interface{}{"templateRef": ref, "templateOverride": "override"}},
		{name: "machine empty inline", crd: machineCRD, spec: map[string]interface{}{"templateInline": ""}},
		{name: "machine longest inline", crd: machineCRD, spec: map[string]interface{}{"templateInline": strings.Repeat("a", 65536)}, valid: true},
		{name: "cluster too long inline", crd: clusterCRD, spec: map[string]interface{}{"templateInline": strings.Repeat("a", 65537)}},
		{name: "machine empty override with inline", crd: machineCRD, spec: map[string]interface{}{"templateOverride": "", "templateInline": "inline"}, valid: true},
		{name: "machine ref with empty name", crd: machineCRD, spec: map[string]interface{}{"templateRef": map[string]interface{}{"name": ""}}},
		{name: "machine ref with invalid name", crd: machineCRD, spec: map[string]interface{}{"templateRef": map[string]interface{}{"name": "Bad_Name"}}},
		{name: "machine ref with longest name", crd: machineCRD, spec: map[string]interface{}{"templateRef": map[string]interface{}{"name": strings.Repeat("a", 253)}}, valid: true},
		{name: "machine ref with too long name", crd: machineCRD, spec: map[string]interface{}{"templateRef": map[string]interface{}{"name": strings.Repeat("a", 254)}}},
		{name: "machine template single source", crd: templateCRD, wrapInTemplate: true, spec: map[string]interface{}{"templateRef": ref}, valid: true},
		{name: "machine template inline and ref", crd: templateCRD, wrapInTemplate: true, spec: map[string]interface{}{"templateInline": "inline", "templateRef": ref}},
		{name: "machine template empty inline with ref", crd: templateCRD, wrapInTemplate: true, spec: map[string]interface{}{"templateInline": "", "templateRef": ref}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			spec := tt.spec
			if tt.wrapInTemplate {
				spec = map[string]interface{}{"template": map[string]interface{}{"spec": tt.spec}}
			}
			specSchema := generatedJSONSchema(t, tt.crd, "spec")
			internalSchema := &apiextensions.JSONSchemaProps{}
			err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(specSchema, internalSchema, conversion.Scope(nil))
			g.Expect(err).NotTo(HaveOccurred())
			schemaValidator, _, err := apiextensionsvalidation.NewSchemaValidator(internalSchema)
			g.Expect(err).NotTo(HaveOccurred())
			errs := apiextensionsvalidation.ValidateCustomResource(field.NewPath("spec"), spec, schemaValidator)

			structural, celValidator := generatedCELValidator(t, tt.crd, "spec")
			celErrs, _ := celValidator.Validate(context.Background(), field.NewPath("spec"), structural, spec, nil, celTestLimit)
			errs = append(errs, celErrs...)

			if tt.valid {
				g.Expect(errs).To(BeEmpty())
			} else {
				g.Expect(errs).NotTo(BeEmpty())
			}
		})
	}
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
