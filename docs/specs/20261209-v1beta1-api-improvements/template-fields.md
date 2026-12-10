# Spec: template-fields — V1

Status: approved

Module of [README.md](README.md). Inherits Tech Stack, Commands,
Project Structure, Code Style, and Boundaries from the map.

## Objective

Users choose the Tinkerbell Template for a machine through fields named "override"
(`templateOverride`, `templateOverrideRef`), even though using a custom template is the
normal case, not an exception. A TinkerbellMachine can only set a template inline, not
point at an existing Template.

This module fixes both in `v1beta1` without breaking existing users:

- add `templateInline` and `templateRef` to both TinkerbellMachine and TinkerbellCluster;
- keep the old fields working as deprecated aliases;
- deprecate the image lookup fields that only the built-in default template uses.

## Current State

- TinkerbellCluster has `templateOverride` and `templateOverrideRef` (`ObjectRef`, name and
  namespace), with a CEL rule making them mutually exclusive.
- TinkerbellMachine has `templateOverride` only.
- [template.go](../../../controller/machine/template.go) resolves the template in this order:
  machine `templateOverride` → Hardware annotation
  `hardware.tinkerbell.org/capt-template-override` → cluster `templateOverride` /
  `templateOverrideRef` → built-in default template.

## Requirements

### API

1. Add a `LocalObjectRef` type with one field: `Name string`, `json:"name"`, required,
   `+kubebuilder:validation:MinLength=1`. It has no namespace field. Mixing in-namespace and
   cross-namespace references is discouraged in Kubernetes: a namespace field would let
   anyone who can create a TinkerbellCluster or TinkerbellMachine read and run a Template from
   any namespace the controller can see.
2. Add to both `TinkerbellMachineSpec` and `TinkerbellClusterSpec`:
   - `TemplateInline string` `json:"templateInline,omitempty"`: a Tinkerbell Template
     definition, inline.
   - `TemplateRef *LocalObjectRef` `json:"templateRef,omitempty"`: the name of a Tinkerbell
     Template whose `spec.data` is used. It always resolves in the namespace of the Hardware
     selected for the machine (`status.targetNamespace`), the same rule the Hardware
     annotation uses.
3. Mark these fields deprecated with a `Deprecated:` paragraph in their doc comment:
   | Field | Kinds | Replacement in the comment |
   |---|---|---|
   | `templateOverride` | Machine, Cluster | `templateInline` |
   | `templateOverrideRef` | Cluster | `templateRef`. Also note that `templateRef` resolves only in the Hardware's namespace. |
   | `imageLookupFormat`, `imageLookupBaseRegistry`, `imageLookupOSDistro`, `imageLookupOSVersion` | Machine, Cluster | Only the built-in default template uses this; use `templateInline` or `templateRef`. |
4. At most one template field may be set per object. Each rule replaces the cluster's
   existing pairwise rule or is added where none exists:
   - `TinkerbellClusterSpec`:
     `[has(self.templateInline), has(self.templateRef), has(self.templateOverride), has(self.templateOverrideRef)].filter(x, x).size() <= 1`
   - `TinkerbellMachineSpec`:
     `[has(self.templateInline), has(self.templateRef), has(self.templateOverride)].filter(x, x).size() <= 1`

   Each message names the conflicting fields, e.g. "at most one of templateInline,
   templateRef, templateOverride may be set".
5. The machine fields' doc comments describe a single machine and state that the machine's
   template takes precedence over the cluster's.

### Controller

6. Template resolution order is **unchanged**; the new fields slot in beside the fields
   they alias:
   1. machine `templateInline`, `templateRef`, or `templateOverride`
   2. Hardware annotation `hardware.tinkerbell.org/capt-template-override`
   3. cluster `templateInline`, `templateRef`, `templateOverride`, or `templateOverrideRef`
   4. built-in default template

   Because CEL allows only one template field per object, the order between fields on the
   same object never matters.
7. A `templateRef` that names a missing Template, or a Template with no `spec.data`, fails the
   reconcile with an error that names the field (`machine templateRef` or
   `cluster templateRef`) and the Template's namespace/name. This matches the current
   `templateOverrideRef` behaviour.
8. Deprecated fields behave exactly as they do today.

### Documentation

9. [QUICK-START.md](../../QUICK-START.md) and [UPGRADING.md](../../UPGRADING.md) use
   `templateInline` / `templateRef` in examples and prose, and mention the deprecated names
   once as aliases.
10. [UPGRADING.md](../../UPGRADING.md) adds a short section listing the deprecated fields and
    their replacements. It also says that `templateRef` does not support a namespace, so a
    Template must exist in every Hardware namespace that machines use.
11. `templates/cluster-template.yaml` is unchanged. It relies on the default template and
    keeps working.

## Code Locations

- [tinkerbellcluster_types.go](../../../api/v1beta1/tinkerbellcluster_types.go),
  [tinkerbellmachine_types.go](../../../api/v1beta1/tinkerbellmachine_types.go),
  [types.go](../../../api/v1beta1/types.go): fields, `LocalObjectRef`, CEL rules, doc comments
- [template.go](../../../controller/machine/template.go): resolution of the new fields
- [QUICK-START.md](../../QUICK-START.md), [UPGRADING.md](../../UPGRADING.md)
- Generated: `zz_generated.deepcopy.go` and all three CRDs in `config/crd/bases/`
  (TinkerbellMachineTemplate embeds the machine spec)

## Testing Strategy

- **Controller:** table-driven tests in
  [tinkerbellmachine_test.go](../../../controller/machine/tinkerbellmachine_test.go) using the
  fake client. Assert the data of the Template the controller creates. Rows:
  - each machine field alone;
  - each cluster field alone;
  - a machine field plus a Hardware annotation (the machine wins);
  - a Hardware annotation plus a cluster field (the annotation wins);
  - `templateRef` missing, and `templateRef` with no `spec.data` (the error names the field).
- **CEL:** a new `api/v1beta1/validation_test.go` loads the generated CRDs from
  `config/crd/bases/` and evaluates their `x-kubernetes-validations` with the CEL validator
  in `k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel`. Rows cover zero, one, and
  two template fields for the cluster, machine, and machine template kinds. The same
  harness is reused by machine-config-type and webhook-removal.
  - This promotes `k8s.io/apiextensions-apiserver` from an indirect to a direct dependency.
    envtest is not used because it requires downloading kube-apiserver and etcd binaries.

## Success Criteria

- [ ] A TinkerbellMachine with `templateRef: {name: foo}` provisions using the `spec.data` of
      Template `foo` in the Hardware's namespace.
- [ ] A TinkerbellCluster with `templateInline` applies that template to machines that set no
      template field and whose Hardware has no annotation.
- [ ] Setting two template fields on the same object is rejected by the API server, with a
      message naming the fields.
- [ ] Existing objects using `templateOverride` or `templateOverrideRef` reconcile exactly as
      before, and none of them fails the new CEL rules (the old pairwise cluster rule already
      prevented both being set).
- [ ] `templateRef` has no `namespace` property in any generated CRD.
- [ ] The generated CRD descriptions for every deprecated field include "Deprecated".
- [ ] `make generate` leaves no diff, and `make test` and `make lint` pass.

## Out of Scope (Deferred)

- Changing template precedence: existing users rely on the current order.
- A namespace on `templateRef` or a cross-namespace grant mechanism.
- Re-rendering a machine's Template when the referenced Template changes. Today's behaviour
  is create-once and stays that way.
- Removing deprecated fields.

## Open Questions

None.
