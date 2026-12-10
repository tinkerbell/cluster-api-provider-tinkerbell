# Spec: machine-config-type — V1

Status: approved

Module of [README.md](README.md). Inherits Tech Stack, Commands,
Project Structure, Code Style, and Boundaries from the map. Depends on
[template-fields](template-fields.md).

## Objective

`TinkerbellMachineTemplate.spec.template.spec` uses the full `TinkerbellMachineSpec`, which
includes the controller-managed fields `hardwareName` and `providerID`. A validating webhook
exists only to reject them in templates.

This module adds a `TinkerbellMachineConfig` type that holds only user-settable fields and
uses it as the template spec, so the template schema itself excludes those fields. That
removes one reason for the webhook and lets [webhook-removal](webhook-removal.md)
proceed.

## Requirements

1. Add `TinkerbellMachineConfig` to `api/v1beta1`. It contains every field of today's
   `TinkerbellMachineSpec` except `HardwareName` and `ProviderID`, with the same JSON names,
   markers, and doc comments. That includes the deprecated fields and the `templateInline` /
   `templateRef` fields added by template-fields.
2. `TinkerbellMachineSpec` becomes:

   ```go
   type TinkerbellMachineSpec struct {
       TinkerbellMachineConfig `json:",inline"`

       HardwareName string `json:"hardwareName,omitempty"`
       ProviderID   string `json:"providerID,omitempty"`
   }
   ```

   The generated TinkerbellMachine CRD schema must be identical to the one before this
   module, apart from description text.
3. `TinkerbellMachineTemplateResource.Spec` changes type to `TinkerbellMachineConfig`. The
   generated TinkerbellMachineTemplate CRD loses only the `hardwareName` and `providerID`
   properties under `spec.template.spec`.
4. The one-template-field CEL rule from template-fields moves to `TinkerbellMachineConfig`.
   The generated TinkerbellMachine CRD (at `spec`) and the TinkerbellMachineTemplate CRD (at
   `spec.template.spec`) must both contain it.
   - If controller-gen does not carry a type-level rule from an inline-embedded struct into
     the parent schema, keep the rule on both `TinkerbellMachineSpec` and
     `TinkerbellMachineConfig` instead. Verify this against the generated CRDs, not by
     assumption.
5. Delete the `providerID` and `hardwareName` checks from the TinkerbellMachineTemplate
   `ValidateCreate` webhook, since the fields no longer exist on the type. The immutability
   check in `ValidateUpdate` stays until webhook-removal.
6. Controller code needs no changes beyond compile fixes: field access through promoted
   fields (`m.Spec.TemplateInline`) keeps working.

## Compatibility

- **CAPI cloning:** CAPI copies `spec.template.spec` from the TinkerbellMachineTemplate into
  `TinkerbellMachine.spec` as raw JSON. Because the config is embedded inline, the JSON paths
  are identical and the copy produces a valid machine spec.
- **Stored objects:** a stored template cannot contain `hardwareName` or `providerID`, because
  the webhook rejected them on create and the spec is immutable. No stored object loses data.
- **Clients:** kubectl (strict field validation) now rejects those fields as unknown, where it
  used to get a webhook `Forbidden` error. They were rejected before and still are. Clients
  that use the API server's warn mode get them dropped with a warning instead of a rejection.
  That's looser, but it still never stores them.
- **Go importers:** struct literals such as `TinkerbellMachineSpec{ImageLookupFormat: …}` and
  `TinkerbellMachineTemplateResource{Spec: TinkerbellMachineSpec{…}}` no longer compile. This
  is acceptable under the map's Shared Decisions. In-repo tests are updated.

## Code Locations

- [tinkerbellmachine_types.go](../../../api/v1beta1/tinkerbellmachine_types.go): `TinkerbellMachineConfig`, embedding
- [types.go](../../../api/v1beta1/types.go): `TinkerbellMachineTemplateResource.Spec`
- `api/v1beta1/tinkerbellmachinetemplate_webhook.go` (deleted): remove create-time field checks
- Tests under `controller/machine/` and `api/v1beta1/` that build specs with struct literals
- Generated: `zz_generated.deepcopy.go`, the machine and machine template CRDs

## Testing Strategy

- **CEL harness** (from template-fields): add rows showing the one-template-field rule rejects
  two template fields under `spec.template.spec` of a TinkerbellMachineTemplate and under
  `spec` of a TinkerbellMachine.
- **CAPI clone round-trip:** a unit test that marshals a `TinkerbellMachineTemplateResource.Spec`
  to JSON and unmarshals it into a `TinkerbellMachineSpec`, then checks every config field
  survives. This guards the inline-embedding promise CAPI relies on, and fails if a field is
  added to the spec instead of the config.
- **Schema:** comparing the TinkerbellMachine CRD before and after is a review step
  (`git diff config/crd/bases/`), not a test.

## Success Criteria

- [ ] `git diff` of the generated TinkerbellMachine CRD shows only description changes.
- [ ] The generated TinkerbellMachineTemplate CRD has no `hardwareName` or `providerID` under `spec.template.spec`.
- [ ] Both CRDs enforce the one-template-field rule (CEL harness rows pass).
- [ ] A MachineDeployment created from a TinkerbellMachineTemplate produces TinkerbellMachines
      with the template's config fields (clone round-trip test passes).
- [ ] `make generate` leaves no diff, and `make test` and `make lint` pass.

## Out of Scope (Deferred)

- Removing the TinkerbellMachineTemplate webhook entirely. That's in webhook-removal.
- Restructuring `TinkerbellMachineConfig` into sub-structs (e.g. grouping template or image fields).

## Open Questions

None.
