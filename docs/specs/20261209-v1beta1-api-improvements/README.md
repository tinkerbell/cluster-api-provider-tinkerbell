# v1beta1 API Improvements

Status: approved

Improve the CAPT API within the existing `infrastructure.cluster.x-k8s.io/v1beta1` version:
clearer template field names, a template spec that excludes controller-managed fields, a
working machine `State` column, and no admission webhooks.

| Module id | Responsibility | Depends on |
|---|---|---|
| machine-state-status | Add `status.state` to TinkerbellMachine, populated by the controller; fix the `State` print column; deprecate `status.instanceStatus`. | — |
| template-fields | Add `templateInline` and name-only `templateRef` to TinkerbellMachine and TinkerbellCluster; keep the old template and image lookup fields as deprecated aliases; enforce at most one template field per object with CEL. | — |
| machine-config-type | Introduce `TinkerbellMachineConfig` and use it as the TinkerbellMachineTemplate spec so templates cannot carry `hardwareName` or `providerID`. | template-fields |
| webhook-removal | Replace every admission webhook check with CRD validation or controller defaulting, then remove the webhook server and its manifests. | machine-config-type |

Build order: machine-state-status, template-fields (parallel) → machine-config-type → webhook-removal

Module specifications:

- [Machine state status](machine-state-status.md)
- [Template fields](template-fields.md)
- [Machine config type](machine-config-type.md)
- [Webhook removal](webhook-removal.md)

Implementation tracking:

- [Plan](tasks/plan.md)
- [Tasks](tasks/todo.md)

## Shared Decisions

These apply to every module spec unless that spec says otherwise.

- **No API version bump.** Every change stays in `v1beta1`. Changes are additive, or
  they reject only input that the current webhooks already reject.
- **Deprecated, not removed.** Fields superseded by this work keep working. Deprecation is
  communicated through Go doc comments and the CRD field descriptions generated from them.
- **Minimum Kubernetes is v1.35** ([COMPATIBILITY.md](../../COMPATIBILITY.md)), so CRD CEL
  validation rules, including transition rules that use `oldSelf`, are available.
- **Breaking Go importers of `api/v1beta1` is acceptable.** No stored object becomes
  invalid and no YAML a user can currently apply successfully is rejected, except where a
  module spec calls it out.

## Tech Stack

- Go 1.26 (`go.mod`)
- controller-runtime, Cluster API v1beta2 contract, Tinkerbell `api/v1alpha1/tinkerbell`
- `k8s.io/apiextensions-apiserver` as a direct dependency, used in tests to evaluate the CEL
  rules in the generated CRDs (it is already an indirect dependency)
- controller-gen (`bin/controller-gen-*`) for deepcopy, CRD, and RBAC generation
- kustomize (`bin/kustomize-*`) for `config/`

## Commands

```sh
make generate      # deepcopy, CRDs, RBAC (and webhook manifests until webhook-removal)
make test          # go test -v ./... -coverprofile cover.out
make lint          # golangci-lint with .golangci.yml
make verify-gen    # fails if generated files are out of date
make release-local # renders the infrastructure components YAML
```

## Project Structure

```text
api/v1beta1/          → CRD Go types, kubebuilder markers, generated deepcopy
controller/machine/   → TinkerbellMachine reconciler (template, workflow, hardware)
controller/cluster/   → TinkerbellCluster reconciler
config/crd/bases/     → generated CRDs (never edit by hand)
config/               → kustomize overlays applied by clusterctl
docs/                 → user documentation, including UPGRADING.md
docs/specs/           → initiative index
docs/specs/<initiative>/ → initiative map and module specs
docs/specs/<initiative>/tasks/ → initiative plan and task list
```

## Code Style

Follow the existing style. Doc comments start with the declaration's name and describe
behaviour, not implementation. Deprecated fields use the standard Go marker so linters and
generated CRD descriptions show it:

```go
// TemplateOverride is an inline Tinkerbell Template for this machine.
//
// Deprecated: Use TemplateInline instead.
// +optional
TemplateOverride string `json:"templateOverride,omitempty"`
```

Tests use the standard `testing` package with gomega, are table-driven where it helps,
call `t.Parallel()`, and live in `_test` packages next to the code they cover.

## Boundaries

- **Always:** run `make generate` after changing types and commit the generated output;
  run `make test` and `make lint` before committing; sign off commits (`git commit -s`).
- **Ask first:** adding or promoting Go dependencies beyond those listed in Tech Stack;
  changing the minimum Kubernetes version; changing CI configuration; changing behaviour not
  described in a module spec.
- **Never:** hand-edit generated files; bump the API version.

## Out of Scope (Deferred)

- Warnings at admission time when a deprecated field is set — CRD validation rules can only accept or reject a request, so warnings would need a separate admission mechanism.
- Removing deprecated fields (`templateOverride`, `templateOverrideRef`, `imageLookup*`, `instanceStatus`) — needs a new API version.
- Changing template precedence — existing users rely on the current order.
