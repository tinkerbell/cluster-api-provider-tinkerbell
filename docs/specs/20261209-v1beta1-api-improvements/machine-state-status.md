# Spec: machine-state-status — V1

Status: approved

Module of [README.md](README.md). Inherits Tech Stack, Commands,
Project Structure, Code Style, and Boundaries from the map.

## Objective

`kubectl get tinkerbellmachines` has a `State` column that is always empty. The print column
points at `.status.instanceState`, which does not exist, and the field it was meant for,
`status.instanceStatus`, is an integer that no controller code ever writes.

Operators need to see at a glance where each machine is in provisioning. This module adds a
`status.state` field that the controller keeps in step with the machine's Tinkerbell
Workflow, and points the `State` column at it.

## Requirements

1. Add `TinkerbellMachineState`, a string type with these values:

   | Value | Meaning |
   |---|---|
   | `Pending` | The Workflow does not exist yet, or is preparing or pending. |
   | `Running` | The Workflow is running or in post-processing. |
   | `Failed` | The Workflow failed. |
   | `Timeout` | The Workflow timed out. |
   | `Success` | The Workflow succeeded, or the Hardware is already marked provisioned. |

   The CRD schema restricts the field to these values with a `+kubebuilder:validation:Enum` marker.

2. Add `State TinkerbellMachineState` to `TinkerbellMachineStatus` as
   `json:"state,omitempty"`, marked `+optional`.

3. The machine reconciler sets `status.state` on every reconcile that reaches the Workflow
   or provisioned-Hardware checks, using this mapping from the Tinkerbell Workflow state:

   | Workflow state | `status.state` |
   |---|---|
   | Workflow not found (just created) | `Pending` |
   | `PREPARING`, `PENDING` | `Pending` |
   | `RUNNING`, `POST` | `Running` |
   | `FAILED`, `STATE_FAILED` | `Failed` |
   | `TIMEOUT`, `STATE_TIMEOUT` | `Timeout` |
   | `SUCCESS`, `STATE_SUCCESS` | `Success` |
   | Hardware has the provisioned annotation set to `"true"` | `Success` |
   | Any other value | leave the current value unchanged |

   The `STATE_*` values are already accepted for Helm charts up to 0.6.2 and keep the same mapping.

4. Change the `State` print column on TinkerbellMachine to
   `JSONPath=".status.state"`, `type="string"`.

5. Keep `status.instanceStatus` and its `TinkerbellResourceStatus` type, and mark both
   deprecated in favour of `status.state`. The controller does not start writing
   `instanceStatus`.

## Code Locations

- [tinkerbellmachine_types.go](../../../api/v1beta1/tinkerbellmachine_types.go): status field and print column
- [types.go](../../../api/v1beta1/types.go): new state type and deprecation of `TinkerbellResourceStatus`
- [scope.go](../../../controller/machine/scope.go): set `status.state` in `reconcile` and `ensureTemplateAndWorkflow`
- Generated: `zz_generated.deepcopy.go`, `config/crd/bases/infrastructure.cluster.x-k8s.io_tinkerbellmachines.yaml`

## Testing Strategy

- Table-driven tests in
  [tinkerbellmachine_test.go](../../../controller/machine/tinkerbellmachine_test.go), using the
  fake client already in that file. Each row seeds a Workflow with a given state and checks
  the stored machine's `status.state` after reconcile. Rows cover every row of the mapping
  table, including the `STATE_*` values and the provisioned-annotation path.
- A unit test for the mapping function, if it is extracted as a pure function, instead of
  repeating every row through the reconciler.
- No test for the print column marker itself. It is checked by reading the regenerated CRD
  during review.

## Success Criteria

- [ ] `kubectl get tinkerbellmachines` shows `Pending`, `Running`, `Success`, `Failed`, or
      `Timeout` in the `State` column for machines whose Workflow is in that state.
- [ ] The generated CRD has a `state` string property with the five enum values, and the
      `State` print column uses `.status.state`.
- [ ] `status.instanceStatus` is still in the CRD schema, and its description says it is deprecated.
- [ ] Existing TinkerbellMachine objects need no migration; `status.state` is filled in on their next reconcile.
- [ ] `make generate` leaves no diff, and `make test` and `make lint` pass.

## Out of Scope (Deferred)

- Writing `status.instanceStatus`. It stays deprecated and unwritten.
- A TinkerbellMachine condition that reflects Workflow state. Conditions are a separate design.
- A `State` column on TinkerbellCluster.

## Open Questions

None.
