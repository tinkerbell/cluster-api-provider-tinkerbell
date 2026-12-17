package machine

import (
	"fmt"

	tinkv1 "github.com/tinkerbell/tinkerbell/api/v1alpha1/tinkerbell"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/conditions"

	infrastructurev1 "github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
)

const (
	// TinkerbellMachineHardwareClaimedCondition is True once the TinkerbellMachine owns a Hardware.
	TinkerbellMachineHardwareClaimedCondition = "HardwareClaimed"

	// TinkerbellMachineHardwareClaimedReason surfaces that the TinkerbellMachine owns a Hardware.
	TinkerbellMachineHardwareClaimedReason = "HardwareClaimed"

	// TinkerbellMachineWaitingForHardwareReason surfaces that the TinkerbellMachine has
	// not claimed a Hardware yet.
	TinkerbellMachineWaitingForHardwareReason = "WaitingForHardware"

	// TinkerbellMachineHardwareNotFoundReason surfaces that a provisioned
	// TinkerbellMachine no longer owns any Hardware.
	TinkerbellMachineHardwareNotFoundReason = "HardwareNotFound"

	// TinkerbellMachineReadyReason surfaces that the TinkerbellMachine is provisioned.
	TinkerbellMachineReadyReason = clusterv1.ReadyReason

	// TinkerbellMachineNotProvisionedReason surfaces that provisioning has not finished.
	TinkerbellMachineNotProvisionedReason = "NotProvisioned"

	// TinkerbellMachineWaitingForOwnerMachineReason indicates that Cluster API has not
	// set the owner Machine yet.
	TinkerbellMachineWaitingForOwnerMachineReason = "WaitingForOwnerMachine"

	// TinkerbellMachineWaitingForBootstrapDataReason indicates that the bootstrap
	// provider has not produced bootstrap data yet.
	TinkerbellMachineWaitingForBootstrapDataReason = "WaitingForBootstrapData"

	// TinkerbellMachineWaitingForClusterInfrastructureReason indicates that the
	// TinkerbellCluster is not provisioned yet.
	TinkerbellMachineWaitingForClusterInfrastructureReason = "WaitingForClusterInfrastructure"

	// TinkerbellMachineWorkflowPendingReason indicates that the Workflow has not started.
	TinkerbellMachineWorkflowPendingReason = "WorkflowPending"

	// TinkerbellMachineWorkflowRunningReason indicates that the Workflow is running.
	TinkerbellMachineWorkflowRunningReason = "WorkflowRunning"

	// TinkerbellMachineWorkflowFailedReason indicates that the Workflow failed.
	TinkerbellMachineWorkflowFailedReason = "WorkflowFailed"

	// TinkerbellMachineWorkflowTimeoutReason indicates that the Workflow timed out.
	TinkerbellMachineWorkflowTimeoutReason = "WorkflowTimeout"

	// TinkerbellMachineTemplateResolvedCondition reports the template selection for a machine.
	TinkerbellMachineTemplateResolvedCondition = "TemplateResolved"

	// TinkerbellMachineTemplateFromHardwareReason indicates the Hardware annotation selected the template.
	TinkerbellMachineTemplateFromHardwareReason = "HardwareAnnotation"

	// TinkerbellMachineTemplateFromMachineReason indicates the machine selected the template.
	TinkerbellMachineTemplateFromMachineReason = "MachineTemplate"

	// TinkerbellMachineTemplateFromClusterReason indicates the cluster selected the template.
	TinkerbellMachineTemplateFromClusterReason = "ClusterTemplate"

	// TinkerbellMachineTemplateDefaultReason indicates the built-in default template was selected.
	TinkerbellMachineTemplateDefaultReason = "DefaultTemplate"

	// TinkerbellMachineTemplateResolutionFailedReason indicates template selection failed.
	TinkerbellMachineTemplateResolutionFailedReason = "TemplateResolutionFailed"
)

// isProvisioned reports whether the TinkerbellMachine finished provisioning.
// Machines provisioned before v0.7.0 only carry Status.Ready, and keep it until a
// reconcile reaches the provisioned annotation and backfills Status.Initialization.
func (scope *machineReconcileScope) isProvisioned() bool {
	m := scope.tinkerbellMachine

	return m.Status.Ready || (m.Status.Initialization != nil && ptr.Deref(m.Status.Initialization.Provisioned, false))
}

// ensurePhase sets Phase when it is empty so that the TinkerbellMachine always reports
// its provisioning phase. Machines provisioned before Phase existed report Provisioned.
func (scope *machineReconcileScope) ensurePhase() {
	if scope.tinkerbellMachine.Status.Phase != "" {
		return
	}

	if scope.isProvisioned() {
		scope.tinkerbellMachine.Status.Phase = infrastructurev1.TinkerbellMachinePhaseProvisioned

		return
	}

	scope.tinkerbellMachine.Status.Phase = infrastructurev1.TinkerbellMachinePhasePending
}

// ensurePhaseWhilePaused persists a Phase for a paused TinkerbellMachine that has none.
// It leaves everything else on a paused TinkerbellMachine unchanged.
func (scope *machineReconcileScope) ensurePhaseWhilePaused() error {
	if scope.tinkerbellMachine.Status.Phase != "" || scope.MachineScheduledForDeletion() {
		return nil
	}

	scope.ensurePhase()

	return scope.patch()
}

// waitFor records that reconciliation cannot proceed until a prerequisite is met and
// persists the status. An unprovisioned TinkerbellMachine reports the reason in its
// Ready condition. A TinkerbellMachine being deleted is left unchanged.
func (scope *machineReconcileScope) waitFor(reason, message string) error {
	if scope.MachineScheduledForDeletion() {
		return nil
	}

	scope.ensurePhase()

	if !scope.isProvisioned() {
		conditions.Set(scope.tinkerbellMachine, metav1.Condition{
			Type:    clusterv1.ReadyCondition,
			Status:  metav1.ConditionFalse,
			Reason:  reason,
			Message: message,
		})
	}

	return scope.patch()
}

func (scope *machineReconcileScope) setNoHardwareCondition(err error) {
	if scope.isProvisioned() {
		conditions.Set(scope.tinkerbellMachine, metav1.Condition{
			Type:    TinkerbellMachineHardwareClaimedCondition,
			Status:  metav1.ConditionFalse,
			Reason:  TinkerbellMachineHardwareNotFoundReason,
			Message: fmt.Sprintf("Provisioned machine no longer owns Hardware %q", scope.tinkerbellMachine.Spec.HardwareName),
		})

		return
	}

	scope.setWaitingForHardwareCondition("Waiting for Hardware: " + err.Error())
}

func (scope *machineReconcileScope) setWaitingForHardwareCondition(message string) {
	conditions.Set(scope.tinkerbellMachine, metav1.Condition{
		Type:    TinkerbellMachineHardwareClaimedCondition,
		Status:  metav1.ConditionFalse,
		Reason:  TinkerbellMachineWaitingForHardwareReason,
		Message: message,
	})
}

func (scope *machineReconcileScope) setHardwareClaimedCondition(hw *tinkv1.Hardware) {
	conditions.Set(scope.tinkerbellMachine, metav1.Condition{
		Type:    TinkerbellMachineHardwareClaimedCondition,
		Status:  metav1.ConditionTrue,
		Reason:  TinkerbellMachineHardwareClaimedReason,
		Message: fmt.Sprintf("Hardware %s/%s", hw.Namespace, hw.Name),
	})
}

func (scope *machineReconcileScope) setTemplateResolvedCondition(selection templateSelection) {
	conditions.Set(scope.tinkerbellMachine, metav1.Condition{
		Type:    TinkerbellMachineTemplateResolvedCondition,
		Status:  metav1.ConditionTrue,
		Reason:  selection.reason,
		Message: selection.message,
	})
}

func (scope *machineReconcileScope) setTemplateResolutionFailedCondition(err error) {
	conditions.Set(scope.tinkerbellMachine, metav1.Condition{
		Type:    TinkerbellMachineTemplateResolvedCondition,
		Status:  metav1.ConditionFalse,
		Reason:  TinkerbellMachineTemplateResolutionFailedReason,
		Message: err.Error(),
	})
}

// setReadyCondition summarizes the TinkerbellMachine state in the Ready condition.
// Cluster API copies this condition into the Machine's InfrastructureReady condition.
//
// Once the TinkerbellMachine is provisioned, Ready stays True. A Ready=False on a
// running Machine would mark it unavailable and could stall rollouts.
func (scope *machineReconcileScope) setReadyCondition() {
	m := scope.tinkerbellMachine

	if scope.isProvisioned() {
		conditions.Set(m, metav1.Condition{
			Type:   clusterv1.ReadyCondition,
			Status: metav1.ConditionTrue,
			Reason: TinkerbellMachineReadyReason,
		})

		return
	}

	ready := metav1.Condition{Type: clusterv1.ReadyCondition, Status: metav1.ConditionFalse}

	switch claimed := conditions.Get(m, TinkerbellMachineHardwareClaimedCondition); {
	case claimed == nil:
		// ensureHardware failed before it could tell, for example on a Hardware API error.
		ready.Reason = TinkerbellMachineWaitingForHardwareReason
		ready.Message = "Waiting for Hardware"
	case claimed.Status != metav1.ConditionTrue:
		ready.Reason = claimed.Reason
		ready.Message = claimed.Message
	default:
		ready.Reason = TinkerbellMachineNotProvisionedReason
		ready.Message = "Hardware is not provisioned yet"
		scope.setWorkflowReadyReason(&ready)
	}

	conditions.Set(m, ready)
}

func (scope *machineReconcileScope) setWorkflowReadyReason(ready *metav1.Condition) {
	if scope.workflow == nil {
		return
	}

	switch scope.workflow.Status.State {
	case tinkv1.WorkflowStatePreparing, tinkv1.WorkflowStatePending, tinkv1.WorkflowState("STATE_PENDING"):
		ready.Reason = TinkerbellMachineWorkflowPendingReason
		ready.Message = "Workflow is waiting to start"
	case tinkv1.WorkflowStateRunning, tinkv1.WorkflowStatePost, tinkv1.WorkflowState("STATE_RUNNING"):
		ready.Reason = TinkerbellMachineWorkflowRunningReason
		ready.Message = "Workflow is provisioning the Hardware"
	case tinkv1.WorkflowStateFailed, tinkv1.WorkflowState("STATE_FAILED"):
		ready.Reason = TinkerbellMachineWorkflowFailedReason
		ready.Message = "Workflow failed"
	case tinkv1.WorkflowStateTimeout, tinkv1.WorkflowState("STATE_TIMEOUT"):
		ready.Reason = TinkerbellMachineWorkflowTimeoutReason
		ready.Message = "Workflow timed out"
	default:
		return
	}
}
