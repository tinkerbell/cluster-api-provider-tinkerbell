# Spec: webhook-removal — V1

Status: approved

Module of [README.md](README.md). Inherits Tech Stack, Commands,
Project Structure, Code Style, and Boundaries from the map. Depends on
[machine-config-type](machine-config-type.md).

## Objective

CAPT runs an admission webhook server only to do a few checks and set two defaults. That
server needs a Service, a cert-manager Certificate and Issuer, CA injection into the webhook
configurations, and CRD conversion-webhook patches for CRDs that have only one version. All
of that is install-time complexity and a failure point: if the webhook is down, every write
to a CAPT object fails.

On Kubernetes v1.35+ every check can be done by the API server with CRD validation, and the
defaults can be applied by CRD defaulting or the controller. This module moves them there and
deletes the webhook server and its manifests.

## Inventory of Current Webhook Behaviour

| Kind | Hook | Behaviour | Replacement |
|---|---|---|---|
| TinkerbellCluster | default | `imageLookupFormat` = `{{.BaseRegistry}}/{{.OSDistro}}-{{.OSVersion}}:{{.KubernetesVersion}}.gz` when empty | `+kubebuilder:default` marker (Req 1) |
| TinkerbellCluster | default | `imageLookupOSVersion` = `20.04` when empty and `imageLookupOSDistro` is `ubuntu` (case-insensitive) | Controller (Req 2) |
| TinkerbellCluster | validate | no-op | — |
| TinkerbellMachine | validate | `hardwareAffinity.preferred[*].weight` in 1–100 | Already enforced by `Minimum`/`Maximum` markers |
| TinkerbellMachine | validate update | `hardwareName` cannot change or be removed once set | CEL transition rule (Req 3) |
| TinkerbellMachine | validate update | `providerID` cannot change or be removed once set | CEL transition rule (Req 3) |
| TinkerbellMachineTemplate | validate create | no `providerID` / `hardwareName` | Removed from schema by machine-config-type |
| TinkerbellMachineTemplate | validate update | `spec` is immutable | CEL transition rule (Req 4) |

## Requirements

### Replace behaviour

1. Add `+kubebuilder:default="{{.BaseRegistry}}/{{.OSDistro}}-{{.OSVersion}}:{{.KubernetesVersion}}.gz"`
   to `TinkerbellClusterSpec.ImageLookupFormat`, alongside the existing defaults on
   `imageLookupBaseRegistry` and `imageLookupOSDistro`. The machine field gets no default, so
   it keeps falling back to the cluster's value.
2. When the controller resolves image lookup values, it applies the OS version default to
   the **cluster's** values before the machine-to-cluster fallback: if the cluster's
   `imageLookupOSVersion` is empty, use `20.04` when the cluster's `imageLookupOSDistro` is
   `ubuntu`. That reproduces the webhook's result exactly, including a machine that overrides
   the distro but not the version. The helper `defaultVersionForOSDistro` moves from
   `api/v1beta1` into `controller/machine`.
3. Add CEL transition rules to `TinkerbellMachineSpec` (not `TinkerbellMachineConfig`):
   - `!has(oldSelf.hardwareName) || (has(self.hardwareName) && self.hardwareName == oldSelf.hardwareName)`,
     message "hardwareName is immutable once set"
   - `!has(oldSelf.providerID) || (has(self.providerID) && self.providerID == oldSelf.providerID)`,
     message "providerID is immutable once set"
4. Add `self == oldSelf` to `TinkerbellMachineTemplateSpec`, message
   "TinkerbellMachineTemplate spec is immutable". Metadata changes (labels, annotations,
   owner references) stay allowed.

### Remove the webhook

5. Go code:
   - Delete `api/v1beta1/tinkerbellcluster_webhook.go`, `tinkerbellmachine_webhook.go`,
     `tinkerbellmachine_webhook_test.go`, `tinkerbellmachinetemplate_webhook.go`, and
     `webhooks.go`, along with all `+kubebuilder:webhook` markers.
   - In `main.go`, remove `setupWebhooks`, the `webhook` readyz and healthz checks, and the
     `WebhookPort` / `WebhookCertDir` config fields and their `--webhook-port` /
     `--webhook-cert-dir` flags. (Those flags are parsed today but never passed to the
     manager, so removing them changes no runtime behaviour.)
   - The manager must not start a webhook server.
6. Manifests:
   - Delete `config/webhook/` and `config/certmanager/`.
   - Delete `config/default/manager_webhook_patch.yaml`, `webhookcainjection_patch1.yaml`, and
     `webhookcainjection_patch2.yaml`.
   - In `config/default/kustomization.yaml`, remove the `../webhook` and `../certmanager`
     resources, those patches, and every `replacements` entry that targets webhook
     configurations, the `serving-cert` Certificate, or the `webhook-service` Service.
   - Delete `config/crd/patches/webhook_in_*.yaml` and `cainjection_in_*.yaml`, and their
     entries in `config/crd/kustomization.yaml`.
   - Remove the conversion-webhook name and namespace references from
     `config/crd/kustomizeconfig.yaml`.
   - Remove any webhook port or cert volume from the manager Deployment.
7. Makefile: remove `WEBHOOK_ROOT`, `output:webhook:dir=…`, and the `webhook` generator from
   `generate-manifests`.
8. Docs: leave [COMPATIBILITY.md](../../COMPATIBILITY.md)'s webhook-interface rows alone, since
   they describe a past CAPI migration. Add a note to [UPGRADING.md](../../UPGRADING.md) that the
   provider no longer installs webhooks or cert-manager resources. cert-manager is still
   required by Cluster API core, so [QUICK-START.md](../../QUICK-START.md) stays unchanged.

## Risks and Mitigations

| Risk | Mitigation |
|---|---|
| After `clusterctl upgrade`, the CRDs keep `spec.conversion.strategy: Webhook` pointing at a deleted Service, which would break every read and write. | The new CRDs omit `conversion`, so it defaults to `None`. Check on a kind cluster that the strategy is `None` after the upgrade (Success Criteria). |
| Stale `MutatingWebhookConfiguration` / `ValidatingWebhookConfiguration` objects from the old release stay behind and fail closed. | `clusterctl upgrade` deletes the previous provider components before installing the new ones. Check on kind that none remain. Document a manual `kubectl delete` in UPGRADING.md in case they do. |
| A CEL transition rule rejects a legitimate controller update. | The controller sets `hardwareName` and `providerID` once and never clears them. CEL harness rows cover set-once, unchanged, changed, and removed. |
| Objects created through the new CRD default show a defaulted `imageLookupFormat` when they previously would not. | That's the same as the webhook did on create. CRD defaulting also fills it in when reading existing objects that lack it, which doesn't change the image URL that gets rendered. |

## Code Locations

- `api/v1beta1/`: CEL markers and default marker on the types; webhook files deleted
- [template.go](../../../controller/machine/template.go): OS version defaulting in `imageURL`
- [main.go](../../../main.go)
- `config/default/`, `config/crd/`, `config/webhook/` (deleted), `config/certmanager/` (deleted)
- [Makefile](../../../Makefile)
- [UPGRADING.md](../../UPGRADING.md)

## Testing Strategy

- **CEL harness** (from template-fields), new rows:
  - machine `hardwareName`: unset→set allowed; unchanged allowed; changed rejected;
    removed rejected. The same four rows for `providerID`.
  - template spec: unchanged allowed; any spec field changed rejected.
  - preferred weight 0 and 101 rejected, 1 and 100 allowed. This replaces the deleted
    webhook test's coverage.
- **Controller** tests in
  [tinkerbellmachine_test.go](../../../controller/machine/tinkerbellmachine_test.go) checking the
  image URL in the generated default template:
  - cluster with distro `ubuntu` and no version → `…ubuntu-2004:…`;
  - cluster with a non-ubuntu distro and no version → empty version;
  - machine overriding the distro but not the version → version from the cluster's
    defaulted value, matching webhook behaviour.
- **Manifests:** `make release-local`, then confirm the rendered components contain no
  `Certificate`, `Issuer`, webhook configuration, or `webhook-service`.
- **Manual upgrade check** on kind: install the previous release with clusterctl, upgrade to a
  build of this branch, then run the Success Criteria upgrade checks.

## Success Criteria

- [ ] `grep -ri webhook api/ main.go config/ Makefile` finds nothing except unrelated text.
- [ ] Rendered infrastructure components contain no cert-manager or admission webhook objects.
- [ ] The manager starts without a webhook server and without a cert volume.
- [ ] Every row of the inventory table is enforced or applied (CEL harness and controller tests pass).
- [ ] After `clusterctl upgrade` from the previous release on kind, all three CAPT CRDs report
      `spec.conversion.strategy: None`, no CAPT webhook configurations exist, and existing
      clusters keep reconciling.
- [ ] `make generate` leaves no diff, and `make test` and `make lint` pass.

## Out of Scope (Deferred)

- Admission-time warnings for deprecated fields. CRD validation rules can only accept or
  reject a request, so warnings would need a separate admission mechanism.
- Removing cert-manager from the quick start; Cluster API core still needs it.

## Open Questions

None.
