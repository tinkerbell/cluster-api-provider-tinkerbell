package machine

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	tinkv1 "github.com/tinkerbell/tinkerbell/api/v1alpha1/tinkerbell"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/cluster-api/util/patch"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	infrastructurev1 "github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
)

const (
	// ProviderIDScheme is the URI scheme used in TinkerbellMachine.Spec.ProviderID.
	ProviderIDScheme = "tinkerbell"

	// HardwareOwnerNameLabel is a label set by either CAPT controllers or Tinkerbell controller to indicate
	// that given hardware takes part of at least one workflow.
	HardwareOwnerNameLabel = "v1alpha1.tinkerbell.org/ownerName"

	// HardwareOwnerNamespaceLabel is a label set by either CAPT controllers or Tinkerbell controller to indicate
	// that given hardware takes part of at least one workflow.
	HardwareOwnerNamespaceLabel = "v1alpha1.tinkerbell.org/ownerNamespace"

	// HardwareProvisionedAnnotation signifies that the Hardware with this annotation has be provisioned by CAPT.
	HardwareProvisionedAnnotation = "v1alpha1.tinkerbell.org/provisioned"

	// HardwareTemplateOverrideAnnotation can be used to override the default Template used for provisioning.
	HardwareTemplateOverrideAnnotation = "hardware.tinkerbell.org/capt-template-override"
)

var (
	// ErrNoHardwareAvailable is the error returned when there is no hardware available for provisioning.
	ErrNoHardwareAvailable = fmt.Errorf("no hardware available")
	// ErrHardwareIsNil is the error returned when the given hardware resource is nil.
	ErrHardwareIsNil = fmt.Errorf("given Hardware object is nil")
	// ErrHardwareMissingInterfaces is the error returned when the referenced hardware does not have any
	// network interfaces defined.
	ErrHardwareMissingInterfaces = fmt.Errorf("hardware has no interfaces defined")
	// ErrHardwareFirstInterfaceNotDHCP is the error returned when the referenced hardware does not have it's
	// first network interface configured for DHCP.
	ErrHardwareFirstInterfaceNotDHCP = fmt.Errorf("hardware's first interface has no DHCP address defined")
	// ErrHardwareFirstInterfaceDHCPMissingIP is the error returned when the referenced hardware does not have a
	// DHCP IP address assigned for it's first interface.
	ErrHardwareFirstInterfaceDHCPMissingIP = fmt.Errorf("hardware's first interface has no DHCP IP address defined")
	// ErrHardwareMissingDiskConfiguration is returned when the referenced hardware is missing
	// disk configuration.
	ErrHardwareMissingDiskConfiguration = fmt.Errorf("disk configuration is required")
	// errHardwareClaimRequeue marks expected claim contention that should be retried
	// without surfacing a reconciliation error.
	errHardwareClaimRequeue = errors.New("hardware claim requires requeue")
)

// hardwareIP returns the IP address of the first network interface of the given hardware.
func hardwareIP(hardware *tinkv1.Hardware) (string, error) {
	if hardware == nil {
		return "", ErrHardwareIsNil
	}

	if len(hardware.Spec.Interfaces) == 0 {
		return "", ErrHardwareMissingInterfaces
	}

	if hardware.Spec.Interfaces[0].DHCP == nil {
		return "", ErrHardwareFirstInterfaceNotDHCP
	}

	if hardware.Spec.Interfaces[0].DHCP.IP == nil {
		return "", ErrHardwareFirstInterfaceDHCPMissingIP
	}

	if hardware.Spec.Interfaces[0].DHCP.IP.Address == "" {
		return "", ErrHardwareFirstInterfaceDHCPMissingIP
	}

	return hardware.Spec.Interfaces[0].DHCP.IP.Address, nil
}

// patchHardwareStates patches a hardware's metadata and instance states.
func (scope *machineReconcileScope) patchHardwareAnnotations(hw *tinkv1.Hardware, annotations map[string]string) error {
	patchHelper, err := patch.NewHelper(hw, scope.tinkerbellClient)
	if err != nil {
		return fmt.Errorf("initializing patch helper for selected hardware: %w", err)
	}

	if hw.Annotations == nil {
		hw.Annotations = map[string]string{}
	}

	for k, v := range annotations {
		hw.Annotations[k] = v
	}

	if err := patchHelper.Patch(scope.ctx, hw); err != nil {
		return fmt.Errorf("patching Hardware object: %w", err)
	}

	return nil
}

// hardwareOwnedByMachine reports whether hw carries this Machine's ownership labels.
func (scope *machineReconcileScope) hardwareOwnedByMachine(hw *tinkv1.Hardware) bool {
	return hw.Labels[HardwareOwnerNameLabel] == scope.tinkerbellMachine.Name &&
		hw.Labels[HardwareOwnerNamespaceLabel] == scope.tinkerbellMachine.Namespace
}

// hardwareAlreadyClaimed reports whether hw already carries this Machine's ownership
// labels and the expected finalizer state, i.e. a claim would have nothing to write.
func (scope *machineReconcileScope) hardwareAlreadyClaimed(hw *tinkv1.Hardware) bool {
	return scope.hardwareOwnedByMachine(hw) &&
		controllerutil.ContainsFinalizer(hw, infrastructurev1.MachineFinalizer) &&
		!controllerutil.ContainsFinalizer(hw, infrastructurev1.MachineLegacyFinalizer)
}

func (scope *machineReconcileScope) takeHardwareOwnership(hw *tinkv1.Hardware) error {
	// hardwareForMachine() returns already-assigned Hardware for this Machine first,
	// otherwise lists unowned Hardware and returns the first element after a
	// deterministic sort — so two Machines reconciling concurrently can still select
	// the SAME unowned Hardware. Guard against claiming one already owned by a
	// different Machine: back off and requeue so the next pass re-lists (this Hardware
	// is now filtered out by the DoesNotExist owner selector) and picks a still-free one.
	if owner, ok := hw.Labels[HardwareOwnerNameLabel]; ok &&
		(owner != scope.tinkerbellMachine.Name ||
			hw.Labels[HardwareOwnerNamespaceLabel] != scope.tinkerbellMachine.Namespace) {
		return fmt.Errorf("%w: hardware %q already owned by %s/%s",
			errHardwareClaimRequeue,
			hw.Name, hw.Labels[HardwareOwnerNamespaceLabel], owner)
	}

	// Already claimed by this Machine with the expected finalizer state: nothing to
	// write. Skipping the no-op patch avoids bumping resourceVersion on every
	// reconcile and the avoidable conflicts that causes for other writers.
	if scope.hardwareAlreadyClaimed(hw) {
		return nil
	}
	base := hw.DeepCopy()

	if hw.Labels == nil {
		hw.Labels = map[string]string{}
	}

	hw.Labels[HardwareOwnerNameLabel] = scope.tinkerbellMachine.Name
	hw.Labels[HardwareOwnerNamespaceLabel] = scope.tinkerbellMachine.Namespace

	// Add finalizer to hardware as well to make sure we release it before Machine object is removed.
	// Remove the legacy name first so upgraded Hardware objects don't carry both.
	controllerutil.RemoveFinalizer(hw, infrastructurev1.MachineLegacyFinalizer)
	controllerutil.AddFinalizer(hw, infrastructurev1.MachineFinalizer)

	// Claim with an optimistic-lock merge patch. This keeps the write limited to
	// ownership labels and finalizers while carrying the ResourceVersion read by
	// hardwareForMachine. A losing concurrent claim gets a Conflict instead of
	// silently overwriting the winner's ownership.
	claimPatch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	if err := scope.tinkerbellClient.Patch(scope.ctx, hw, claimPatch); err != nil {
		if apierrors.IsConflict(err) {
			return fmt.Errorf("%w: conflict claiming hardware %q: %w", errHardwareClaimRequeue, hw.Name, err)
		}

		return fmt.Errorf("claiming Hardware ownership: %w", err)
	}

	return nil
}

func (scope *machineReconcileScope) ensureHardwareUserData(hw *tinkv1.Hardware, providerID string) error {
	userData := strings.ReplaceAll(scope.bootstrapCloudConfig, providerIDPlaceholder, providerID)

	if hw.Spec.UserData == nil || *hw.Spec.UserData != userData {
		patchHelper, err := patch.NewHelper(hw, scope.tinkerbellClient)
		if err != nil {
			return fmt.Errorf("initializing patch helper for selected hardware: %w", err)
		}

		hw.Spec.UserData = &userData
		if err := patchHelper.Patch(scope.ctx, hw); err != nil {
			return fmt.Errorf("patching Hardware object: %w", err)
		}
	}

	return nil
}

func (scope *machineReconcileScope) ensureHardware() (*tinkv1.Hardware, error) {
	hw, err := scope.hardwareForMachine()
	if err != nil {
		if errors.Is(err, ErrNoHardwareAvailable) {
			scope.setNoHardwareCondition(err)
		}

		return nil, fmt.Errorf("getting hardware: %w", err)
	}

	if err := scope.takeHardwareOwnership(hw); err != nil {
		if errors.Is(err, errHardwareClaimRequeue) {
			scope.setWaitingForHardwareCondition(
				fmt.Sprintf("Waiting for Hardware: claim on %s/%s conflicted, retrying", hw.Namespace, hw.Name))
		}

		return nil, fmt.Errorf("taking Hardware ownership: %w", err)
	}

	scope.setHardwareClaimedCondition(hw)

	if scope.tinkerbellMachine.Spec.HardwareName == "" {
		scope.log.Info("Selected Hardware for machine", "Hardware name", hw.Name)
	}

	scope.tinkerbellMachine.Spec.HardwareName = hw.Name
	scope.tinkerbellMachine.Spec.ProviderID = fmt.Sprintf("%s://%s/%s", ProviderIDScheme, hw.Namespace, hw.Name)

	// Persist the hardware's namespace as the target namespace for all
	// Tinkerbell resources. The Hardware namespace is authoritative because
	// Workflow.Spec.HardwareRef is a name-only reference resolved within the
	// Workflow's own namespace. Persisting it ensures deletion works even if
	// the Hardware object is already gone.
	if scope.tinkerbellMachine.Status.TargetNamespace == "" {
		scope.tinkerbellMachine.Status.TargetNamespace = hw.Namespace
	}

	// In JIT watch mode, ensure there is a namespace-scoped informer cache
	// watching Workflows and Jobs in the Hardware's namespace so that the
	// controller receives events for resources created there.
	if scope.watchManager != nil {
		if err := scope.watchManager.EnsureWatch(scope.ctx, hw.Namespace); err != nil {
			return nil, fmt.Errorf("ensuring namespace watch for %q: %w", hw.Namespace, err)
		}
	}

	if err := scope.ensureHardwareUserData(hw, scope.tinkerbellMachine.Spec.ProviderID); err != nil {
		return nil, fmt.Errorf("ensuring Hardware user data: %w", err)
	}

	return hw, scope.setStatus(hw)
}

func (scope *machineReconcileScope) hardwareForMachine() (*tinkv1.Hardware, error) {
	// first query for hardware that's already assigned
	if hardware, err := scope.assignedHardware(); err != nil {
		return nil, err
	} else if hardware != nil {
		return hardware, nil
	}

	// then fallback to searching for new hardware
	hardwareSelector := scope.tinkerbellMachine.Spec.HardwareAffinity.DeepCopy()
	if hardwareSelector == nil {
		hardwareSelector = &infrastructurev1.HardwareAffinity{}
	}
	// if no terms are specified, we create an empty one to ensure we always query for non-selected hardware
	if len(hardwareSelector.Required) == 0 {
		hardwareSelector.Required = append(hardwareSelector.Required, infrastructurev1.HardwareAffinityTerm{})
	}

	var matchingHardware []tinkv1.Hardware
	seen := make(map[client.ObjectKey]struct{})

	// OR all of the required terms by selecting each individually.
	for i := range hardwareSelector.Required {
		var matched tinkv1.HardwareList

		// add a selector for unselected hardware
		hardwareSelector.Required[i].LabelSelector.MatchExpressions = append(
			hardwareSelector.Required[i].LabelSelector.MatchExpressions,
			metav1.LabelSelectorRequirement{
				Key:      HardwareOwnerNameLabel,
				Operator: metav1.LabelSelectorOpDoesNotExist,
			})

		selector, err := metav1.LabelSelectorAsSelector(&hardwareSelector.Required[i].LabelSelector)
		if err != nil {
			return nil, fmt.Errorf("converting label selector: %w", err)
		}

		if err := scope.tinkerbellClient.List(scope.ctx, &matched, &client.ListOptions{LabelSelector: selector}); err != nil {
			return nil, fmt.Errorf("listing hardware without owner: %w", err)
		}

		matchingHardware = appendUniqueHardware(matchingHardware, matched.Items, seen)
	}

	// finally sort by our preferred affinity terms
	cmp, err := byHardwareAffinity(matchingHardware, hardwareSelector.Preferred)
	if err != nil {
		return nil, fmt.Errorf("sorting hardware by preference: %w", err)
	}

	sort.Slice(matchingHardware, cmp)

	if len(matchingHardware) > 0 {
		return &matchingHardware[0], nil
	}
	// nothing was found
	return nil, ErrNoHardwareAvailable
}

func appendUniqueHardware(hardware, matched []tinkv1.Hardware, seen map[client.ObjectKey]struct{}) []tinkv1.Hardware {
	for i := range matched {
		hw := &matched[i]
		key := client.ObjectKeyFromObject(hw)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			hardware = append(hardware, *hw)
		}
	}
	return hardware
}

// assignedHardware returns hardware that is already assigned. In the event of no hardware being assigned, it returns
// nil, nil.
func (scope *machineReconcileScope) assignedHardware() (*tinkv1.Hardware, error) {
	listOpts := []client.ListOption{
		client.MatchingLabels{
			HardwareOwnerNameLabel:      scope.tinkerbellMachine.Name,
			HardwareOwnerNamespaceLabel: scope.tinkerbellMachine.Namespace,
		},
	}

	var selectedHardware tinkv1.HardwareList
	if err := scope.tinkerbellClient.List(scope.ctx, &selectedHardware, listOpts...); err != nil {
		return nil, fmt.Errorf("listing hardware with owner: %w", err)
	}

	if len(selectedHardware.Items) > 0 {
		return &selectedHardware.Items[0], nil
	}

	return nil, nil
}

func byHardwareAffinity(hardware []tinkv1.Hardware, preferred []infrastructurev1.WeightedHardwareAffinityTerm) (func(i int, j int) bool, error) {
	scores := map[client.ObjectKey]int32{}
	// compute scores for each item by adding the weights of all matching preferred terms
	for _, term := range preferred {
		selector, err := metav1.LabelSelectorAsSelector(&term.HardwareAffinityTerm.LabelSelector)
		if err != nil {
			return nil, fmt.Errorf("constructing label selector: %w", err)
		}

		for i := range hardware {
			hw := &hardware[i]
			if selector.Matches(labels.Set(hw.Labels)) {
				scores[client.ObjectKeyFromObject(hw)] += term.Weight
			}
		}
	}

	return func(i, j int) bool {
		lhsScore := scores[client.ObjectKeyFromObject(&hardware[i])]
		rhsScore := scores[client.ObjectKeyFromObject(&hardware[j])]
		// sort by score in descending order
		if lhsScore > rhsScore {
			return true
		} else if lhsScore < rhsScore {
			return false
		}

		// just give a consistent ordering so we predictably pick one if scores are equal
		if hardware[i].Namespace != hardware[j].Namespace {
			return hardware[i].Namespace < hardware[j].Namespace
		}

		return hardware[i].Name < hardware[j].Name
	}, nil
}

func (scope *machineReconcileScope) releaseHardware(hw *tinkv1.Hardware) error {
	base := hw.DeepCopy()

	delete(hw.Labels, HardwareOwnerNameLabel)
	delete(hw.Labels, HardwareOwnerNamespaceLabel)
	delete(hw.Annotations, HardwareProvisionedAnnotation)

	controllerutil.RemoveFinalizer(hw, infrastructurev1.MachineFinalizer)
	controllerutil.RemoveFinalizer(hw, infrastructurev1.MachineLegacyFinalizer)

	// Release with an optimistic-lock merge patch, carrying the ResourceVersion of the read that
	// found the Hardware owned by this Machine. If another Machine claimed it since, the release
	// gets a Conflict instead of removing that Machine's ownership.
	releasePatch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	if err := scope.tinkerbellClient.Patch(scope.ctx, hw, releasePatch); err != nil {
		return fmt.Errorf("patching Hardware object: %w", err)
	}

	return nil
}

// getHardwareForMachine reads the TinkerbellMachine's Hardware without the cache, so its ownership
// labels are current. It reports Hardware not found when none was selected: the API server rejects
// a read with an empty name.
func (scope *machineReconcileScope) getHardwareForMachine(hardware *tinkv1.Hardware) error {
	if scope.tinkerbellMachine.Spec.HardwareName == "" {
		return apierrors.NewNotFound(tinkv1.GroupVersion.WithResource("hardware").GroupResource(), "")
	}

	namespacedName := types.NamespacedName{
		Name:      scope.tinkerbellMachine.Spec.HardwareName,
		Namespace: scope.tinkerbellNamespace(),
	}

	if err := scope.tinkerbellReader.Get(scope.ctx, namespacedName, hardware); err != nil {
		return fmt.Errorf("getting hardware: %w", err)
	}

	return nil
}
