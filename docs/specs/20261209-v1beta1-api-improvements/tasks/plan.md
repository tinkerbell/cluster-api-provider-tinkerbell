# Implementation Plan: v1beta1 API Improvements

Status: approved

## Objective

Implement the four approved module specs while keeping the API at
`infrastructure.cluster.x-k8s.io/v1beta1`. Preserve existing template precedence and
deprecated-field behavior, populate the machine `State` column, and remove admission webhook
infrastructure only after its required behavior is represented by CRD validation or controller
logic.

## Specification Sources

- [Capability map](../README.md)
- [machine-state-status](../machine-state-status.md)
- [template-fields](../template-fields.md)
- [machine-config-type](../machine-config-type.md)
- [webhook-removal](../webhook-removal.md)

## Dependency Graph and Build Order

```text
machine-state-status ──────────────────────────────────────┐
                                                          ├─ integration verification
template-fields → machine-config-type → webhook-removal ─┘
```

`machine-state-status` is functionally independent. The other three modules have the
dependencies shown in the capability map. Although the first two modules can proceed
independently in separate worktrees, they touch shared API types, generated CRDs, and
controller tests. In a single worktree, implement them sequentially to avoid conflicting
edits.

## Implementation Phases

### 0. Establish the baseline

- Check the existing generation, test, and lint commands before implementation.
- Record any pre-existing failures so they are not confused with regressions.
- Confirm generated-file changes are made through the repository's generation targets.

**Checkpoint:** baseline results and any known failures are recorded before changing code.

### 1. Add machine state status

- Add the enum-backed `status.state` field and deprecate, but retain,
  `status.instanceStatus` and its type.
- Set `status.state` from Workflow and provisioned-Hardware state using the spec's mapping;
  preserve the current value for unrecognized Workflow states.
- Point the `State` printer column at `.status.state`.
- Regenerate deepcopy and CRD output.
- Add focused reconcile or mapping tests for every specified state, including legacy
  `STATE_*` values and provisioned Hardware.

**Checkpoint:** generated machine CRD exposes the five-value enum and correct printer
column; focused tests pass.

### 2. Add template fields and validation

- Add `LocalObjectRef`, `templateInline`, and `templateRef` to machine and cluster specs.
- Mark the superseded template and image lookup fields deprecated without changing their
  behavior.
- Add the one-template-field CEL validation rules.
- Extend template resolution in the existing precedence order, with references resolved in
  the Hardware namespace; retain the existing default template behavior.
- Add controller tests for each field, precedence, and missing or empty referenced
  Templates.
- Add generated-CRD CEL tests and update QUICK-START and UPGRADING documentation.
- Regenerate deepcopy and CRD output.

**Checkpoint:** controller and CEL tests pass; generated CRDs have the expected fields,
deprecation descriptions, and validation rules.

### 3. Introduce TinkerbellMachineConfig

- Move user-settable machine fields into `TinkerbellMachineConfig`, keeping
  `hardwareName` and `providerID` on `TinkerbellMachineSpec`.
- Use `TinkerbellMachineConfig` for the template resource spec.
- Move the template-field CEL rule so it is enforced in both machine and template schemas;
  verify the generated schemas rather than assuming inline embedding carries the rule.
- Remove the now-unneeded template-create checks for fields absent from the config type;
  retain update immutability validation until webhook removal.
- Update affected struct literals and add the spec-to-machine JSON round-trip test.
- Regenerate deepcopy and CRD output.

**Checkpoint:** machine CRD behavior is unchanged apart from descriptions, template CRDs
exclude the two controller-managed fields, and CEL plus round-trip tests pass.

### 4. Remove admission webhooks

- Replace each webhook behavior identified in the module spec with CRD markers/CEL rules or
  controller defaulting, retaining only behavior that is explicitly within the spec.
- Remove webhook registrations, server setup, unused flags, webhook implementations, and
  webhook-specific manifest patches and configuration.
- Regenerate CRDs and other generated output.
- Verify that single-version CRDs and rendered infrastructure manifests no longer depend on
  a webhook service, and run tests for validation, defaulting, and immutability behavior.

**Checkpoint:** all webhook-owned behavior in scope has an equivalent tested implementation;
no webhook server or webhook configuration is required by generated or rendered manifests.

### 5. Integrate and verify

- Review the complete generated schema changes and the removal of webhook references.
- Run `make generate`, `make verify-gen`, `make test`, `make lint`, and `make release-local`.
- Confirm the default template and template precedence remain unchanged, deprecated fields
  remain supported, and no API version bump was introduced.

**Completion checkpoint:** all four module success criteria are met and all required
generation, test, lint, and release-render checks pass.

## Risks and Mitigations

| Risk | Mitigation |
|---|---|
| CEL rules are attached at an unexpected schema level after type embedding. | Evaluate the generated CRDs with the CEL test harness, covering machine, cluster, and machine-template paths. |
| A generated schema unintentionally changes beyond the specified API shape. | Regenerate after each type change and review the resulting schema at each checkpoint. |
| Moving defaulting or validation out of webhooks changes behavior. | Inventory every webhook behavior from its spec, give it an explicit replacement, and test that replacement before deleting the webhook implementation. |
| Workflow states vary across Tinkerbell versions or charts. | Test every listed state, including `STATE_*` aliases, and leave the existing status unchanged for unknown values. |
| New reference resolution changes precedence or namespace behavior. | Add focused precedence and namespace tests; keep the existing Hardware namespace and resolution order. |
| Generated or release manifests retain webhook dependencies. | Check generated CRDs and render the final manifests with `make release-local`. |

## Parallel Work

- `machine-state-status` and `template-fields` are independent at the requirements level.
- Their edits overlap in shared API and test files, so do not edit them concurrently in one
  worktree. They may be developed independently only with isolated worktrees and a deliberate
  integration review.
- `machine-config-type` must follow `template-fields`; `webhook-removal` must follow
  `machine-config-type`.
- Run independent package-level tests concurrently only after their source changes are
  integrated; generation and final integration checks are sequential.

## Open Questions

None from the approved specs. The discrete task breakdown is deferred until this plan is
reviewed.
