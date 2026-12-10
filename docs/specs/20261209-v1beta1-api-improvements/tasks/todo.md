# Task Breakdown: v1beta1 API Improvements

Status: approved; implementation complete, final verification pending.

`make generate`, `go test ./...`, `make lint`, and the default kustomize render have
passed. `make verify-gen` and `make release-local` were not run because they invoke
Git commands; kind upgrade validation remains pending.

Tasks are ordered by dependency. Keep each task focused; generated output is produced by
repository generation targets and is never edited by hand.

## Baseline

- [ ] Task: Recording the baseline
  - Acceptance: Existing generation, test, and lint results are known before implementation.
  - Verify: Run `make verify-gen`, `make test`, and `make lint`; record any pre-existing failures.
  - Files: None.

## machine-state-status

- [x] Task: Adding machine state API fields
  - Depends on: Recording the baseline.
  - Acceptance: `TinkerbellMachineState`, the optional `status.state` field, deprecation documentation for `instanceStatus` and `TinkerbellResourceStatus`, and the `.status.state` printer column match the spec.
  - Verify: Compile `api/v1beta1` and inspect generated output in the next task.
  - Files: `api/v1beta1/types.go`, `api/v1beta1/tinkerbellmachine_types.go`.

- [ ] Task: Generating machine state schemas
  - Depends on: Adding machine state API fields.
  - Acceptance: Generated deepcopy and machine CRD contain the enum, deprecated description, and corrected printer column.
  - Verify: Run `make generate` and `make verify-gen`.
  - Files: `api/v1beta1/zz_generated.deepcopy.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml`.

- [x] Task: Populating machine state from reconciliation
  - Depends on: Generating machine state schemas.
  - Acceptance: Reconciliation records every specified Workflow and provisioned-Hardware mapping and preserves the existing state for unknown Workflow values.
  - Verify: Run `go test ./controller/machine` with focused cases for all mapping rows.
  - Files: `controller/machine/scope.go`, `controller/machine/tinkerbellmachine_test.go`.

## template-fields

- [x] Task: Adding cluster template fields and CEL rule
  - Depends on: Adding machine state API fields.
  - Acceptance: `LocalObjectRef`, cluster `templateInline`/`templateRef`, deprecation docs, and the cluster at-most-one rule match the spec.
  - Verify: Compile `api/v1beta1`; verify the generated cluster CRD in the next task.
  - Files: `api/v1beta1/types.go`, `api/v1beta1/tinkerbellcluster_types.go`.

- [x] Task: Adding machine template fields and CEL rule
  - Depends on: Adding cluster template fields and CEL rule.
  - Acceptance: Machine `templateInline`/`templateRef`, deprecation docs, and the machine at-most-one rule match the spec.
  - Verify: Compile `api/v1beta1`; verify the generated machine and template CRDs in the next task.
  - Files: `api/v1beta1/tinkerbellmachine_types.go`.

- [ ] Task: Generating template field schemas
  - Depends on: Adding machine template fields and CEL rule.
  - Acceptance: Generated deepcopy and all affected CRDs contain the fields, deprecation descriptions, and correct CEL rules; `templateRef` has no namespace property.
  - Verify: Run `make generate` and `make verify-gen`.
  - Files: `api/v1beta1/zz_generated.deepcopy.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml`.

- [x] Task: Testing generated template CEL rules
  - Depends on: Generating template field schemas.
  - Acceptance: Tests load generated CRDs and cover zero, one, and multiple template fields for cluster, machine, and machine-template schemas.
  - Verify: Run `go test ./api/v1beta1`.
  - Files: `api/v1beta1/validation_test.go`, `go.mod`, `go.sum`.

- [x] Task: Resolving templates through the new fields
  - Depends on: Generating template field schemas.
  - Acceptance: New fields resolve at the specified precedence and namespace; missing references and empty Template data return errors identifying the field and object; deprecated fields and default-template behavior remain unchanged.
  - Verify: Run `go test ./controller/machine` with the specified resolution, precedence, and error cases.
  - Files: `controller/machine/template.go`, `controller/machine/tinkerbellmachine_test.go`.

- [x] Task: Updating template field documentation
  - Depends on: Resolving templates through the new fields.
  - Acceptance: Quick-start examples use the new names; upgrading documentation names the aliases and explains Hardware-namespace resolution.
  - Verify: Review the examples and deprecation guidance against the template-fields spec.
  - Files: `docs/QUICK-START.md`, `docs/UPGRADING.md`.

## machine-config-type

- [ ] Task: Introducing TinkerbellMachineConfig
  - Depends on: Testing generated template CEL rules.
  - Acceptance: User-settable fields move into `TinkerbellMachineConfig`; the machine spec embeds it and retains `hardwareName`/`providerID`; template resource spec uses the config type.
  - Verify: Run `make generate` and `make verify-gen`; check machine and template CRD shape against the spec.
  - Files: `api/v1beta1/tinkerbellmachine_types.go`, `api/v1beta1/types.go`, `api/v1beta1/zz_generated.deepcopy.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml`.

- [x] Task: Removing obsolete template create checks
  - Depends on: Introducing TinkerbellMachineConfig.
  - Acceptance: Create-time checks for `hardwareName` and `providerID` are removed because those fields no longer exist in template config; update immutability remains until webhook removal.
  - Verify: Run `go test ./api/v1beta1`.
  - Files: `api/v1beta1/tinkerbellmachinetemplate_webhook.go`.

- [x] Task: Testing machine config clone compatibility
  - Depends on: Introducing TinkerbellMachineConfig.
  - Acceptance: JSON marshaling a template config and unmarshaling it as a machine spec preserves every config field.
  - Verify: Run `go test ./api/v1beta1`.
  - Files: `api/v1beta1/tinkerbellmachine_config_test.go`.

## webhook-removal

- [x] Task: Replacing cluster image lookup defaults
  - Depends on: Testing machine config clone compatibility.
  - Acceptance: CRD defaulting replaces the format default, and controller fallback applies the Ubuntu version default to cluster values before machine-to-cluster fallback, including a machine distro override.
  - Verify: Run `make generate` and `go test ./controller/machine` for Ubuntu, non-Ubuntu, and machine-override cases.
  - Files: `api/v1beta1/tinkerbellcluster_types.go`, `api/v1beta1/types.go`, `controller/machine/template.go`, `controller/machine/tinkerbellmachine_test.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellclusters.yaml`.

- [x] Task: Replacing webhook immutability checks with CEL
  - Depends on: Replacing cluster image lookup defaults.
  - Acceptance: Machine `hardwareName`/`providerID` set-once rules and template spec immutability are encoded as transition rules without restricting template metadata changes.
  - Verify: Run `make generate` and `go test ./api/v1beta1`; CEL tests cover unset-to-set, unchanged, changed, and removed machine values, and unchanged/changed template specs.
  - Files: `api/v1beta1/tinkerbellmachine_types.go`, `api/v1beta1/tinkerbellmachinetemplate_types.go`, `api/v1beta1/validation_test.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachinetemplates.yaml`.

- [x] Task: Removing webhook manager setup
  - Depends on: Replacing webhook immutability checks with CEL.
  - Acceptance: The manager has no webhook server setup, webhook health/readiness checks, webhook flags, or webhook-specific config fields.
  - Verify: Run `go test ./...` and confirm the manager builds without webhook setup.
  - Files: `main.go`, `webhooks.go`.

- [x] Task: Deleting webhook API implementations
  - Depends on: Removing webhook manager setup.
  - Acceptance: Webhook implementation and webhook-specific test files are deleted; no webhook markers remain in API type declarations.
  - Verify: Run `go test ./api/v1beta1` and search `api/v1beta1/` for webhook markers and deleted webhook references.
  - Files: `api/v1beta1/tinkerbellcluster_webhook.go`, `api/v1beta1/tinkerbellmachine_webhook.go`, `api/v1beta1/tinkerbellmachine_webhook_test.go`, `api/v1beta1/tinkerbellmachinetemplate_webhook.go`.

- [x] Task: Removing default overlay webhook resources
  - Depends on: Deleting webhook API implementations.
  - Acceptance: The default overlay no longer references webhook/cert-manager resources, CA injection patches, webhook service patches, or webhook replacement targets.
  - Verify: Render the default overlay and confirm the webhook and cert-manager objects are absent.
  - Files: `config/default/kustomization.yaml`, `config/default/manager_webhook_patch.yaml`, `config/default/webhookcainjection_patch1.yaml`, `config/default/webhookcainjection_patch2.yaml`.

- [x] Task: Deleting webhook manifests
  - Depends on: Removing default overlay webhook resources.
  - Acceptance: Provider webhook manifests and their kustomize files are deleted.
  - Verify: Render the remaining default overlay and confirm it builds successfully.
  - Files: `config/webhook/kustomization.yaml`, `config/webhook/kustomizeconfig.yaml`, `config/webhook/manifests.yaml`, `config/webhook/service.yaml`.

- [x] Task: Deleting provider cert-manager manifests
  - Depends on: Removing default overlay webhook resources.
  - Acceptance: Provider-specific Certificate, Issuer, and cert-manager kustomize files are deleted; Cluster API core cert-manager requirements remain documented.
  - Verify: Render the remaining default overlay and confirm no provider cert-manager resources appear.
  - Files: `config/certmanager/certificate.yaml`, `config/certmanager/kustomization.yaml`, `config/certmanager/kustomizeconfig.yaml`.

- [x] Task: Removing CRD webhook patches
  - Depends on: Deleting webhook manifests.
  - Acceptance: CRD kustomization no longer applies conversion-webhook patches.
  - Verify: Render CRDs and confirm conversion strategy defaults to `None` in the generated CRDs.
  - Files: `config/crd/kustomization.yaml`, `config/crd/patches/webhook_in_tinkerbellclusters.yaml`, `config/crd/patches/webhook_in_tinkerbellmachines.yaml`, `config/crd/patches/webhook_in_tinkerbellmachinetemplates.yaml`.

- [x] Task: Removing CRD CA injection patches
  - Depends on: Deleting webhook manifests.
  - Acceptance: CRD kustomization no longer applies CA injection patches.
  - Verify: Render CRDs and confirm there are no CA injection annotations or patch references.
  - Files: `config/crd/kustomization.yaml`, `config/crd/patches/cainjection_in_tinkerbellclusters.yaml`, `config/crd/patches/cainjection_in_tinkerbellmachines.yaml`, `config/crd/patches/cainjection_in_tinkerbellmachinetemplates.yaml`.

- [x] Task: Removing CRD webhook substitutions
  - Depends on: Removing CRD webhook patches.
  - Acceptance: CRD kustomize configuration has no webhook conversion service name or namespace substitutions.
  - Verify: Render CRDs and inspect for remaining webhook service references.
  - Files: `config/crd/kustomizeconfig.yaml`.

- [ ] Task: Removing webhook generation and documenting upgrades
  - Depends on: Removing CRD webhook substitutions.
  - Acceptance: Makefile no longer defines webhook generation inputs/outputs; UPGRADING.md explains that the provider no longer installs webhook or cert-manager resources and includes the documented stale-webhook cleanup guidance.
  - Verify: Run `make generate` and `make release-local`; review the upgrade note against the webhook-removal spec.
  - Files: `Makefile`, `docs/UPGRADING.md`.

## Integration

- [ ] Task: Verifying the integrated API changes
  - Depends on: All preceding implementation tasks.
  - Acceptance: Every module success criterion is met; generated files are current; deprecated fields, default template, and template precedence remain supported; no webhook dependency or API version bump remains.
  - Verify: Run `make generate`, `make verify-gen`, `make test`, `make lint`, and `make release-local`.
  - Files: Generated outputs from the preceding tasks.

- [ ] Task: Validating upgrade behavior on kind
  - Depends on: Verifying the integrated API changes.
  - Acceptance: Upgrade from the previous provider release leaves all three CRDs with conversion strategy `None`, no CAPT webhook configurations, and existing clusters reconciling; document manual deletion steps for stale webhook configurations if present.
  - Verify: Follow the manual upgrade procedure in the webhook-removal spec on a kind cluster with the required provider tooling available.
  - Files: None.
