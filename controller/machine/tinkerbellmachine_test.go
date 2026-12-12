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

package machine_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	. "github.com/onsi/gomega" //nolint:revive // one day we will remove gomega
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tinkv1 "github.com/tinkerbell/tinkerbell/api/v1alpha1/tinkerbell"

	infrastructurev1 "github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
	"github.com/tinkerbell/cluster-api-provider-tinkerbell/controller/machine"
)

const (
	machineName           = "myMachineName"
	tinkerbellMachineName = "myTinkerbellMachineName"
	clusterName           = "myClusterName"
	clusterNamespace      = "myClusterNamespace"
	hardwareIP            = "1.1.1.1"
	hardwareName          = "myHardwareName"
)

func notImplemented(t *testing.T) {
	t.Helper()
	t.Parallel()

	// t.Fatalf("not implemented")
	t.Skip("not implemented")
}

type testOptions struct {
	// Labels allow providing labels for the machine
	Labels           map[string]string
	HardwareAffinity *infrastructurev1.HardwareAffinity
}

//nolint:unparam
func validTinkerbellMachine(name, namespace, machineName, hardwareUUID string, options ...testOptions) *infrastructurev1.TinkerbellMachine {
	m := &infrastructurev1.TinkerbellMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			UID:       types.UID(hardwareUUID),
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "cluster.x-k8s.io/v1beta1",
					Kind:       "Machine",
					Name:       machineName,
					UID:        types.UID(hardwareUUID),
				},
			},
		},
	}

	for _, o := range options {
		for k, v := range o.Labels {
			if m.Labels == nil {
				m.Labels = map[string]string{}
			}

			m.Labels[k] = v
		}

		if o.HardwareAffinity != nil {
			m.Spec.HardwareAffinity = o.HardwareAffinity
		}
	}

	return m
}

//nolint:unparam
func validCluster(name, namespace string) *clusterv1.Cluster {
	return &clusterv1.Cluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: clusterv1.ClusterSpec{
			InfrastructureRef: clusterv1.ContractVersionedObjectReference{
				Name: name,
			},
		},
	}
}

//nolint:unparam,staticcheck // The fake client needs explicit values for fields defaulted by CRDs.
func validTinkerbellCluster(name, namespace string) *infrastructurev1.TinkerbellCluster {
	tinkCluster := &infrastructurev1.TinkerbellCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  namespace,
			Finalizers: []string{infrastructurev1.ClusterFinalizer},
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "cluster.x-k8s.io/v1beta1",
					Kind:       "Cluster",
					Name:       name,
				},
			},
		},
		Spec: infrastructurev1.TinkerbellClusterSpec{
			ControlPlaneEndpoint: &clusterv1.APIEndpoint{
				Host: hardwareIP,
				Port: 6443,
			},
		},
		Status: infrastructurev1.TinkerbellClusterStatus{
			Ready: true,
			Initialization: &infrastructurev1.TinkerbellClusterInitializationStatus{
				Provisioned: ptr.To[bool](true),
			},
		},
	}

	tinkCluster.Spec.ImageLookupFormat = "{{.BaseRegistry}}/{{.OSDistro}}-{{.OSVersion}}:{{.KubernetesVersion}}.gz"
	tinkCluster.Spec.ImageLookupBaseRegistry = "ghcr.io/tinkerbell/cluster-api-provider-tinkerbell"
	tinkCluster.Spec.ImageLookupOSDistro = "ubuntu"

	return tinkCluster
}

//nolint:unparam
func validMachine(name, namespace, clusterName string) *clusterv1.Machine {
	return &clusterv1.Machine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels: map[string]string{
				clusterv1.ClusterNameLabel: clusterName,
			},
		},
		Spec: clusterv1.MachineSpec{
			Version: "1.19.4",
			Bootstrap: clusterv1.Bootstrap{
				DataSecretName: ptr.To[string](name),
			},
		},
	}
}

//nolint:unparam
func validSecret(name, namespace string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Data: map[string][]byte{
			"value": []byte("not nil bootstrap data"),
		},
	}
}

func validHardware(name, uuid, ip string, options ...testOptions) *tinkv1.Hardware {
	hw := &tinkv1.Hardware{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: clusterNamespace,
			UID:       types.UID(uuid),
		},
		Spec: tinkv1.HardwareSpec{
			Disks: []tinkv1.Disk{
				{
					Device: "/dev/sda",
				},
			},
			Interfaces: []tinkv1.Interface{
				{
					DHCP: &tinkv1.DHCP{
						IP: &tinkv1.IP{
							Address: ip,
						},
					},
					Netboot: &tinkv1.Netboot{
						AllowPXE: ptr.To(true),
					},
				},
			},
			Metadata: &tinkv1.HardwareMetadata{
				Instance: &tinkv1.MetadataInstance{
					ID: ip,
				},
			},
		},
	}

	for _, o := range options {
		for k, v := range o.Labels {
			if hw.Labels == nil {
				hw.Labels = map[string]string{}
			}

			hw.Labels[k] = v
		}
	}

	return hw
}

func validTemplate(name, namespace string) *tinkv1.Template {
	tmpl := `version: "0.1"
name: ubuntu_provisioning
global_timeout: 6000
tasks:
  - name: "os-installation"
	worker: "{{.device_1}}"
	volumes:
	  - /dev:/dev
	  - /dev/console:/dev/console
	  - /lib/firmware:/lib/firmware:ro
	actions:
	  - name: "disk-wipe"
		image: disk-wipe
		timeout: 90`

	return &tinkv1.Template{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: tinkv1.TemplateSpec{
			Data: &tmpl,
		},
	}
}

func validWorkflow(name, namespace string) *tinkv1.Workflow {
	return &tinkv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: tinkv1.WorkflowSpec{
			TemplateRef: name,
		},
		Status: tinkv1.WorkflowStatus{
			State: tinkv1.WorkflowStateSuccess,
			Tasks: []tinkv1.Task{
				{
					Name: name,
					Actions: []tinkv1.Action{
						{
							Name:  name,
							State: tinkv1.WorkflowStateSuccess,
						},
					},
				},
			},
		},
	}
}

func kubernetesClientWithObjects(t *testing.T, objects []runtime.Object) client.Client {
	t.Helper()
	g := NewWithT(t)

	scheme := testScheme(g)

	objs := []client.Object{
		&infrastructurev1.TinkerbellMachine{},
		&infrastructurev1.TinkerbellCluster{},
	}

	return fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(objects...).WithStatusSubresource(objs...).Build()
}

type hardwareListErrorClient struct {
	client.Client
	err error
}

func (c hardwareListErrorClient) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return c.err
}

type hardwarePatchConflictClient struct {
	client.Client
}

func (c *hardwarePatchConflictClient) Patch(
	ctx context.Context,
	obj client.Object,
	patch client.Patch,
	opts ...client.PatchOption,
) error {
	if _, ok := obj.(*tinkv1.Hardware); ok {
		return apierrors.NewConflict(
			schema.GroupResource{Group: tinkv1.GroupVersion.Group, Resource: "hardware"},
			obj.GetName(),
			fmt.Errorf("forced Hardware claim conflict"),
		)
	}

	if err := c.Client.Patch(ctx, obj, patch, opts...); err != nil {
		return fmt.Errorf("patching non-Hardware object: %w", err)
	}

	return nil
}

func testScheme(g Gomega) *runtime.Scheme {
	scheme := runtime.NewScheme()

	g.Expect(tinkv1.AddToScheme(scheme)).To(Succeed(), "Adding Tinkerbell objects to scheme should succeed")
	g.Expect(infrastructurev1.AddToScheme(scheme)).To(Succeed(), "Adding Tinkerbell CAPI objects to scheme should succeed")
	g.Expect(clusterv1.AddToScheme(scheme)).To(Succeed(), "Adding CAPI objects to scheme should succeed")
	g.Expect(corev1.AddToScheme(scheme)).To(Succeed(), "Adding Core V1 objects to scheme should succeed")

	return scheme
}

func Test_Machine_reconciliation_with_available_hardware(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	ctx := context.Background()

	globalResourceName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	t.Run("creates_template", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		template := &tinkv1.Template{}

		g.Expect(client.Get(ctx, globalResourceName, template)).To(Succeed(), "Expected template to be created")

		// Owner reference is required to make use of Kubernetes GC for removing dependent objects, so if
		// machine gets force-removed, template will be cleaned up.
		t.Run("with_owner_reference_set", func(t *testing.T) { //nolint:paralleltest
			g := NewWithT(t)

			g.Expect(template.ObjectMeta.OwnerReferences).NotTo(BeEmpty(), "Expected at least one owner reference to be set")

			g.Expect(template.ObjectMeta.OwnerReferences[0].UID).To(BeEquivalentTo(types.UID(hardwareUUID)),
				"Expected owner reference UID to match hardwareUUID")
		})
	})

	t.Run("creates_workflow", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		workflow := &tinkv1.Workflow{}

		g.Expect(client.Get(ctx, globalResourceName, workflow)).To(Succeed(), "Expected workflow to be created")

		// Owner reference is required to make use of Kubernetes GC for removing dependent objects, so if
		// machine gets force-removed, workflow will be cleaned up.
		t.Run("with_owner_reference_set", func(t *testing.T) { //nolint:paralleltest
			g := NewWithT(t)

			g.Expect(workflow.ObjectMeta.OwnerReferences).NotTo(BeEmpty(), "Expected at least one owner reference to be set")

			g.Expect(workflow.ObjectMeta.OwnerReferences[0].Name).To(BeEquivalentTo(tinkerbellMachineName),
				"Expected owner reference name to match tinkerbellMachine name")
		})
	})

	namespacedName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	updatedMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, namespacedName, updatedMachine)).To(Succeed())
	g.Expect(updatedMachine.Status.State).To(Equal(infrastructurev1.TinkerbellMachineStatePending))

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_provider_id_with_selected_hardware_id", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.Spec.ProviderID).To(Equal(fmt.Sprintf("tinkerbell://%s/%s", clusterNamespace, hardwareName)),
			"Expected ProviderID field to include hardwareUUID")
	})

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_tinkerbell_finalizer", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.ObjectMeta.Finalizers).NotTo(BeEmpty(), "Expected at least one finalizer to be set")
	})

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_tinkerbell_machine_IP_address", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.Status.Addresses).NotTo(BeEmpty(), "Expected at least one IP address to be populated")

		g.Expect(updatedMachine.Status.Addresses[0].Address).To(BeEquivalentTo(hardwareIP),
			"Expected first IP address to be %q", hardwareIP)
	})

	// So it becomes unavailable for other clusters.
	t.Run("sets_ownership_label_on_selected_hardware", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareNamespacedName := types.NamespacedName{
			Name:      hardwareName,
			Namespace: clusterNamespace,
		}

		updatedHardware := &tinkv1.Hardware{}
		g.Expect(client.Get(ctx, hardwareNamespacedName, updatedHardware)).To(Succeed())

		g.Expect(updatedHardware.ObjectMeta.Labels).To(
			HaveKeyWithValue(machine.HardwareOwnerNameLabel, tinkerbellMachineName),
			"Expected owner name label to be set on Hardware")

		g.Expect(updatedHardware.ObjectMeta.Labels).To(
			HaveKeyWithValue(machine.HardwareOwnerNamespaceLabel, clusterNamespace),
			"Expected owner namespace label to be set on Hardware")
	})

	// Ensure idempotency of reconcile operation. E.g. we shouldn't try to create the template with the same name
	// on every iteration.
	t.Run("succeeds_when_executed_twice", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")
	})

	// Status should be updated on every run.
	//
	// Don't execute this test in parallel, as we reset status here.
	t.Run("refreshes_status_when_machine_is_already_provisioned", func(t *testing.T) { //nolint:paralleltest
		updatedMachine.Status.Addresses = nil
		g := NewWithT(t)

		g.Expect(client.Update(context.Background(), updatedMachine)).To(Succeed())
		_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred())

		updatedMachine = &infrastructurev1.TinkerbellMachine{}
		g.Expect(client.Get(ctx, namespacedName, updatedMachine)).To(Succeed())
		g.Expect(updatedMachine.Status.Addresses).NotTo(BeEmpty(), "Machine status should be updated on every reconciliation")
	})

	t.Run("allowPXE_is_not_updated", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareNamespacedName := types.NamespacedName{
			Name:      hardwareName,
			Namespace: clusterNamespace,
		}

		updatedHardware := &tinkv1.Hardware{}
		g.Expect(client.Get(ctx, hardwareNamespacedName, updatedHardware)).To(Succeed())

		if diff := cmp.Diff(updatedHardware.Spec.Interfaces[0].Netboot.AllowPXE, ptr.To(true)); diff != "" {
			t.Error(diff)
		}
	})
}

// Once the Hardware is claimed by the Machine, subsequent reconciles must not write it
// again: an unnecessary write adds avoidable conflict opportunities for other writers.
func Test_Machine_reconciliation_does_not_rewrite_already_claimed_hardware(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	ctx := context.Background()

	hardwareNamespacedName := types.NamespacedName{
		Name:      hardwareName,
		Namespace: clusterNamespace,
	}

	claimedHardware := &tinkv1.Hardware{}
	g.Expect(client.Get(ctx, hardwareNamespacedName, claimedHardware)).To(Succeed())

	_, err = reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	reclaimedHardware := &tinkv1.Hardware{}
	g.Expect(client.Get(ctx, hardwareNamespacedName, reclaimedHardware)).To(Succeed())

	g.Expect(reclaimedHardware.ResourceVersion).To(Equal(claimedHardware.ResourceVersion),
		"Expected already-claimed Hardware not to be rewritten on subsequent reconciles")
}

func Test_Machine_reconciliation_quietly_requeues_hardware_claim_conflict(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	managementClient := kubernetesClientWithObjects(t, objects)
	tinkerbellClient := &hardwarePatchConflictClient{Client: managementClient}

	result, err := reconcileMachineWithClients(
		managementClient,
		tinkerbellClient,
		tinkerbellMachineName,
		clusterNamespace,
	)
	g.Expect(err).NotTo(HaveOccurred(), "Expected Hardware claim conflict to requeue without an error")
	g.Expect(result.RequeueAfter).To(BeNumerically(">", 0), "Expected an explicit delayed requeue")

	persisted := &tinkv1.Hardware{}
	g.Expect(managementClient.Get(
		context.Background(),
		types.NamespacedName{Name: hardwareName, Namespace: clusterNamespace},
		persisted,
	)).To(Succeed())
	g.Expect(persisted.Labels).NotTo(HaveKey(machine.HardwareOwnerNameLabel),
		"Expected failed claim not to persist an owner")
}

func Test_Machine_reconciliation_returns_hardware_API_errors(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, uuid.NewString()),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}
	cl := kubernetesClientWithObjects(t, objects)
	apiErr := apierrors.NewServiceUnavailable("hardware API unavailable")
	result, err := reconcileMachineWithClients(
		cl, hardwareListErrorClient{Client: cl, err: apiErr}, tinkerbellMachineName, clusterNamespace,
	)
	g.Expect(err).To(MatchError(apiErr))
	g.Expect(result).To(BeZero())
}

func Test_Machine_reconciliation_workflow_complete(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
		validTemplate(tinkerbellMachineName, clusterNamespace),
		validWorkflow(tinkerbellMachineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	ctx := context.Background()

	namespacedName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	updatedMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, namespacedName, updatedMachine)).To(Succeed())
	g.Expect(updatedMachine.Status.State).To(Equal(infrastructurev1.TinkerbellMachineStateSuccess))

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_provider_id_with_selected_hardware_id", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.Spec.ProviderID).To(Equal(fmt.Sprintf("tinkerbell://%s/%s", clusterNamespace, hardwareName)),
			"Expected ProviderID field to include hardwareUUID")
	})

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_tinkerbell_machine_status_to_ready", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.Status.Ready).To(BeTrue(), "Machine is not ready")
		g.Expect(updatedMachine.Status.Initialization).NotTo(BeNil(), "Expected initialization status to be set")
		g.Expect(updatedMachine.Status.Initialization.Provisioned).NotTo(BeNil(), "Expected initialization.provisioned to be set")
		g.Expect(*updatedMachine.Status.Initialization.Provisioned).To(BeTrue(), "Expected initialization.provisioned to be true")
	})

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_tinkerbell_finalizer", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.ObjectMeta.Finalizers).NotTo(BeEmpty(), "Expected at least one finalizer to be set")
	})

	// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#normal-resource.
	t.Run("sets_tinkerbell_machine_IP_address", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedMachine.Status.Addresses).NotTo(BeEmpty(), "Expected at least one IP address to be populated")

		g.Expect(updatedMachine.Status.Addresses[0].Address).To(BeEquivalentTo(hardwareIP),
			"Expected first IP address to be %q", hardwareIP)
	})

	// So it becomes unavailable for other clusters.
	t.Run("sets_ownership_label_on_selected_hardware", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareNamespacedName := types.NamespacedName{
			Name:      hardwareName,
			Namespace: clusterNamespace,
		}

		updatedHardware := &tinkv1.Hardware{}
		g.Expect(client.Get(ctx, hardwareNamespacedName, updatedHardware)).To(Succeed())

		g.Expect(updatedHardware.ObjectMeta.Labels).To(
			HaveKeyWithValue(machine.HardwareOwnerNameLabel, tinkerbellMachineName),
			"Expected owner name label to be set on Hardware")

		g.Expect(updatedHardware.ObjectMeta.Labels).To(
			HaveKeyWithValue(machine.HardwareOwnerNamespaceLabel, clusterNamespace),
			"Expected owner namespace label to be set on Hardware")
	})

	// Ensure idempotency of reconcile operation. E.g. we shouldn't try to create the template with the same name
	// on every iteration.
	t.Run("succeeds_when_executed_twice", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")
	})

	// Status should be updated on every run.
	//
	// Don't execute this test in parallel, as we reset status here.
	t.Run("refreshes_status_when_machine_is_already_provisioned", func(t *testing.T) { //nolint:paralleltest
		updatedMachine.Status.Addresses = nil
		updatedMachine.Status.State = infrastructurev1.TinkerbellMachineStateFailed
		g := NewWithT(t)

		g.Expect(client.Update(context.Background(), updatedMachine)).To(Succeed())
		_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred())

		updatedMachine = &infrastructurev1.TinkerbellMachine{}
		g.Expect(client.Get(ctx, namespacedName, updatedMachine)).To(Succeed())
		g.Expect(updatedMachine.Status.Addresses).NotTo(BeEmpty(), "Machine status should be updated on every reconciliation")
		g.Expect(updatedMachine.Status.State).To(Equal(infrastructurev1.TinkerbellMachineStateSuccess))
	})
}

func Test_Machine_reconciliation_sets_state_from_workflow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		workflowState tinkv1.WorkflowState
		wantState     infrastructurev1.TinkerbellMachineState
		wantError     bool
		initialState  infrastructurev1.TinkerbellMachineState
	}{
		{
			name:          "preparing is pending",
			workflowState: tinkv1.WorkflowStatePreparing,
			wantState:     infrastructurev1.TinkerbellMachineStatePending,
		},
		{
			name:          "pending is pending",
			workflowState: tinkv1.WorkflowStatePending,
			wantState:     infrastructurev1.TinkerbellMachineStatePending,
		},
		{
			name:          "running is running",
			workflowState: tinkv1.WorkflowStateRunning,
			wantState:     infrastructurev1.TinkerbellMachineStateRunning,
		},
		{
			name:          "post is running",
			workflowState: tinkv1.WorkflowStatePost,
			wantState:     infrastructurev1.TinkerbellMachineStateRunning,
		},
		{
			name:          "failed is failed",
			workflowState: tinkv1.WorkflowStateFailed,
			wantState:     infrastructurev1.TinkerbellMachineStateFailed,
			wantError:     true,
		},
		{
			name:          "legacy failed is failed",
			workflowState: tinkv1.WorkflowState("STATE_FAILED"),
			wantState:     infrastructurev1.TinkerbellMachineStateFailed,
			wantError:     true,
		},
		{
			name:          "timeout is timeout",
			workflowState: tinkv1.WorkflowStateTimeout,
			wantState:     infrastructurev1.TinkerbellMachineStateTimeout,
			wantError:     true,
		},
		{
			name:          "legacy timeout is timeout",
			workflowState: tinkv1.WorkflowState("STATE_TIMEOUT"),
			wantState:     infrastructurev1.TinkerbellMachineStateTimeout,
			wantError:     true,
		},
		{
			name:          "success is success",
			workflowState: tinkv1.WorkflowStateSuccess,
			wantState:     infrastructurev1.TinkerbellMachineStateSuccess,
		},
		{
			name:          "legacy success is success",
			workflowState: tinkv1.WorkflowState("STATE_SUCCESS"),
			wantState:     infrastructurev1.TinkerbellMachineStateSuccess,
		},
		{
			name:          "unknown state is unchanged",
			workflowState: tinkv1.WorkflowState("UNKNOWN"),
			wantState:     infrastructurev1.TinkerbellMachineStateRunning,
			initialState:  infrastructurev1.TinkerbellMachineStateRunning,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			hardwareUUID := uuid.New().String()
			tinkerbellMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
			tinkerbellMachine.Status.State = tt.initialState
			workflow := validWorkflow(tinkerbellMachineName, clusterNamespace)
			workflow.Status.State = tt.workflowState
			client := kubernetesClientWithObjects(t, []runtime.Object{
				tinkerbellMachine,
				validCluster(clusterName, clusterNamespace),
				validTinkerbellCluster(clusterName, clusterNamespace),
				validHardware(hardwareName, hardwareUUID, hardwareIP),
				validMachine(machineName, clusterNamespace, clusterName),
				validSecret(machineName, clusterNamespace),
				validTemplate(tinkerbellMachineName, clusterNamespace),
				workflow,
			})

			_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
			if tt.wantError {
				g.Expect(err).To(HaveOccurred())
			} else {
				g.Expect(err).NotTo(HaveOccurred())
			}

			updatedMachine := &infrastructurev1.TinkerbellMachine{}
			g.Expect(client.Get(context.Background(), types.NamespacedName{
				Name:      tinkerbellMachineName,
				Namespace: clusterNamespace,
			}, updatedMachine)).To(Succeed())
			g.Expect(updatedMachine.Status.State).To(Equal(tt.wantState))
		})
	}
}

func Test_Machine_reconciliation(t *testing.T) {
	t.Parallel()

	t.Run("is_not_requeued_when", func(t *testing.T) {
		t.Parallel()

		// Requeue will be handled when resource is created.
		t.Run("is_requeued_when_machine_object_is_missing",
			machineReconciliationIsRequeuedWhenTinkerbellMachineObjectIsMissing)

		// From https://cluster-api.sigs.k8s.io/developer/providers/cluster-infrastructure.html#behavior
		// Requeue will be handled when ownerRef is set
		t.Run("machine_has_no_owner_set", machineReconciliationIsRequeuedWhenTinkerbellMachineHasNoOwnerSet)

		// From https://cluster-api.sigs.k8s.io/developer/providers/cluster-infrastructure.html#behavior
		// Requeue will be handled when bootstrap secret is set through the Watch on Machines
		t.Run("bootstrap_secret_is_not_ready", machineReconciliationIsRequeuedWhenBootstrapSecretIsNotReady)

		// From https://cluster-api.sigs.k8s.io/developer/providers/cluster-infrastructure.html#behavior
		// Requeue will be handled when bootstrap secret is set through the Watch on Clusters
		t.Run("cluster_infrastructure_is_not_ready", machineReconciliationIsRequeuedWhenClusterInfrastructureIsNotReady)

		// Upgrade edge case: pre-v0.7 clusters have Ready=true but no Initialization field.
		// The OR gate should treat this as ready for backward compatibility.
		t.Run("cluster_ready_but_initialization_nil", machineReconciliationProceedsWhenClusterReadyButInitializationNil)
	})

	t.Run("fails_when", func(t *testing.T) {
		t.Parallel()

		t.Run("reconciler_is_nil", machineReconciliationPanicsWhenReconcilerIsNil)
		t.Run("reconciler_has_no_client_set", machineReconciliationPanicsWhenReconcilerHasNoClientSet)

		// CAPI spec says this is optional, but @detiber says it's effectively required, so treat it as so.
		t.Run("machine_has_no_version_set", machineReconciliationFailsWhenMachineHasNoVersionSet)

		t.Run("associated_cluster_object_does_not_exist",
			machineReconciliationFailsWhenAssociatedClusterObjectDoesNotExist)

		t.Run("associated_tinkerbell_cluster_object_does_not_exist",
			machineReconciliationFailsWhenAssociatedTinkerbellClusterObjectDoesNotExist)

		// If for example CAPI changes key used to store bootstrap date, we shouldn't try to create machines
		// with empty bootstrap config, we should fail early instead.
		t.Run("bootstrap_config_is_empty", machineReconciliationFailsWhenBootstrapConfigIsEmpty)
		t.Run("bootstrap_config_has_no_value_key", machineReconciliationFailsWhenBootstrapConfigHasNoValueKey)

		t.Run("selected_hardware_has_no_ip_address_set", machineReconciliationFailsWhenSelectedHardwareHasNoIPAddressSet)
	})

	t.Run("waits_when_no_hardware_is_available", machineReconciliationWaitsWhenThereIsNoHardwareAvailable)

	// Single hardware should only ever be used for a single machine.
	t.Run("selects_unique_and_available_hardware_for_each_machine",
		machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachine)

	t.Run("selects_unique_and_available_hardware_for_each_machine_filtering_by_required_hardware_affinity", //nolint:paralleltest
		machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByRequiredHardwareAffinity)

	t.Run("selects_unique_and_available_hardware_for_each_machine_filtering_by_preferred_hardware_affinity", //nolint:paralleltest
		machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByPreferredHardwareAffinity)

	t.Run("selects_unique_and_available_hardware_for_each_machine_filtering_by_required_and_preferred_hardware_affinity", //nolint:paralleltest
		machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByRequiredAndPreferredHardwareAffinity)

	// Patching Hardware and TinkerbellMachine are not atomic operations, so we should handle situation, when
	// misspelling process is aborted in the middle.
	//
	// Without that, new Hardware will be selected each time.
	t.Run("uses_already_selected_hardware_if_patching_tinkerbell_machine_failed",
		machineReconciliationUsesAlreadySelectedHardwareIfPatchingTinkerbellMachineFailed)

	t.Run("when_machine_is_scheduled_for_removal_it", func(t *testing.T) {
		t.Parallel()

		// From https://cluster-api.sigs.k8s.io/developer/providers/machine-infrastructure.html#behavior
		t.Run("removes_tinkerbell_finalizer", notImplemented)

		// Removing machine should release used hardware.
		t.Run("marks_hardware_as_available_for_other_machines", notImplemented)
	})
}

func Test_Machine_reconciliation_when_machine_is_scheduled_for_removal_it(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, ""),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, uuid.New().String(), hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	ctx := context.Background()

	tinkerbellMachineNamespacedName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	updatedMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, updatedMachine)).To(Succeed())

	g.Expect(client.Delete(ctx, updatedMachine)).To(Succeed())
	_, err = reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	hardwareNamespacedName := types.NamespacedName{
		Name:      hardwareName,
		Namespace: clusterNamespace,
	}

	updatedHardware := &tinkv1.Hardware{}
	g.Expect(client.Get(ctx, hardwareNamespacedName, updatedHardware)).To(Succeed())

	t.Run("removes_tinkerbell_machine_finalizer_from_hardware", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedHardware.ObjectMeta.GetFinalizers()).To(BeEmpty())
	})

	t.Run("makes_hardware_available_for_other_machines", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		g.Expect(updatedHardware.ObjectMeta.Labels).NotTo(HaveKey(machine.HardwareOwnerNameLabel),
			"Found hardware owner name label")
		g.Expect(updatedHardware.ObjectMeta.Labels).NotTo(HaveKey(machine.HardwareOwnerNamespaceLabel),
			"Found hardware owner namespace label")
	})
}

func machineReconciliationPanicsWhenReconcilerIsNil(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	var machineController *machine.TinkerbellMachineReconciler

	request := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: clusterNamespace,
			Name:      tinkerbellMachineName,
		},
	}

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic but received none")
		}
	}()

	_, err := machineController.Reconcile(context.TODO(), request)
	g.Expect(err).To(MatchError(machine.ErrConfigurationNil))
}

func machineReconciliationPanicsWhenReconcilerHasNoClientSet(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	machineController := &machine.TinkerbellMachineReconciler{}

	request := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: clusterNamespace,
			Name:      tinkerbellMachineName,
		},
	}

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic but received none")
		}
	}()

	_, err := machineController.Reconcile(context.TODO(), request)
	g.Expect(err).To(MatchError(machine.ErrMissingClient))
}

//nolint:unparam
func reconcileMachineWithClient(client client.Client, name, namespace string) (ctrl.Result, error) {
	return reconcileMachineWithClients(client, client, name, namespace)
}

func reconcileMachineWithClients(
	managementClient client.Client,
	tinkerbellClient client.Client,
	name,
	namespace string,
) (ctrl.Result, error) {
	scheme := runtime.NewScheme()
	_ = tinkv1.AddToScheme(scheme)
	_ = infrastructurev1.AddToScheme(scheme)
	_ = clusterv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	machineController := &machine.TinkerbellMachineReconciler{
		Client:           managementClient,
		TinkerbellClient: tinkerbellClient,
		Scheme:           scheme,
	}

	request := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      name,
			Namespace: namespace,
		},
	}

	r, err := machineController.Reconcile(context.TODO(), request)
	if err != nil {
		return r, fmt.Errorf("error with Reconcile: %w", err)
	}

	return r, nil
}

func machineReconciliationIsRequeuedWhenTinkerbellMachineObjectIsMissing(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	result, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, nil), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Reconciling when machine object does not exist should not return error")
	g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue to be requested")
}

func machineReconciliationIsRequeuedWhenTinkerbellMachineHasNoOwnerSet(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)
	hardwareUUID := uuid.New().String()
	tinkerbellMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
	tinkerbellMachine.OwnerReferences = nil

	objects := []runtime.Object{
		tinkerbellMachine,
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	result, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Reconciling when machine object does not exist should not return error")
	g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue to be requested")
}

func machineReconciliationIsRequeuedWhenBootstrapSecretIsNotReady(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	machineWithoutSecretReference := validMachine(machineName, clusterNamespace, clusterName)
	machineWithoutSecretReference.Spec.Bootstrap.DataSecretName = nil

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		machineWithoutSecretReference,
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	result, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue to be requested")
}

func machineReconciliationIsRequeuedWhenClusterInfrastructureIsNotReady(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	notReadyTinkerbellCluster := validTinkerbellCluster(clusterName, clusterNamespace)
	notReadyTinkerbellCluster.Status.Ready = false
	notReadyTinkerbellCluster.Status.Initialization = nil

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		notReadyTinkerbellCluster,
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	result, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue to be requested")
}

// machineReconciliationProceedsWhenClusterReadyButInitializationNil verifies that
// the machine reconciler treats a TinkerbellCluster with Ready=true but
// Initialization=nil as ready. This simulates a pre-v0.7 cluster upgraded
// in-place that only has status.ready set (the v1beta1 contract field).
func machineReconciliationProceedsWhenClusterReadyButInitializationNil(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	upgradedCluster := validTinkerbellCluster(clusterName, clusterNamespace)
	upgradedCluster.Status.Ready = true
	upgradedCluster.Status.Initialization = nil // simulates pre-v0.7 cluster

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		upgradedCluster,
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	k8sClient := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(k8sClient, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	// Verify reconciliation proceeded past the cluster readiness gate by
	// checking that the TinkerbellMachine received its finalizer, which is
	// only added inside scope.Reconcile() (after the gate).
	updatedMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(k8sClient.Get(context.TODO(), types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}, updatedMachine)).To(Succeed())
	g.Expect(updatedMachine.Finalizers).To(ContainElement(infrastructurev1.MachineFinalizer),
		"Expected finalizer to be set, indicating reconciliation proceeded past the cluster readiness gate")
}

func machineReconciliationFailsWhenMachineHasNoVersionSet(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	machineWithoutVersion := validMachine(machineName, clusterNamespace, clusterName)
	machineWithoutVersion.Spec.Version = ""

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		machineWithoutVersion,
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(MatchError(machine.ErrMachineVersionEmpty))
}

func machineReconciliationFailsWhenBootstrapConfigIsEmpty(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	emptySecret := validSecret(machineName, clusterNamespace)
	emptySecret.Data["value"] = nil

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		emptySecret,
	}

	_, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(MatchError(machine.ErrBootstrapUserDataEmpty))
}

func machineReconciliationFailsWhenBootstrapConfigHasNoValueKey(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	emptySecret := validSecret(machineName, clusterNamespace)
	emptySecret.Data = nil

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		emptySecret,
	}

	_, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(MatchError(machine.ErrMissingBootstrapDataSecretValueKey))
}

func machineReconciliationFailsWhenAssociatedClusterObjectDoesNotExist(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		// validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	_, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(SatisfyAll(
		MatchError(ContainSubstring("not found")),
		MatchError(ContainSubstring("getting cluster from metadata")),
	))
}

func machineReconciliationFailsWhenAssociatedTinkerbellClusterObjectDoesNotExist(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		// validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	_, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(MatchError(ContainSubstring("getting TinkerbellCluster object")))
}

func machineReconciliationWaitsWhenThereIsNoHardwareAvailable(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		// validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	result, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(result.RequeueAfter).To(BeNumerically(">=", 30*time.Second))
	g.Expect(result.RequeueAfter).To(BeNumerically("<", time.Minute))
}

func machineReconciliationFailsWhenSelectedHardwareHasNoIPAddressSet(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()
	malformedHardware := validHardware(hardwareName, hardwareUUID, "")
	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		malformedHardware,
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	_, err := reconcileMachineWithClient(kubernetesClientWithObjects(t, objects), tinkerbellMachineName, clusterNamespace)
	g.Expect(err).To(MatchError(machine.ErrHardwareFirstInterfaceDHCPMissingIP))
}

func machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachine(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	secondMachineName := "secondMachineName"
	secondHardwareName := "secondHardwareName"

	firstHardwareUUID := uuid.New().String()
	secondHardwareUUID := uuid.New().String()

	secondTinkerbellMachineName := "secondTinkerbellMachineName"

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, firstHardwareUUID),
		validTinkerbellMachine(secondTinkerbellMachineName, clusterNamespace, secondMachineName, secondHardwareUUID),

		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),

		validHardware(hardwareName, firstHardwareUUID, hardwareIP),
		validHardware(secondHardwareName, secondHardwareUUID, "2.2.2.2"),

		validMachine(machineName, clusterNamespace, clusterName),
		validMachine(secondMachineName, clusterNamespace, clusterName),

		validSecret(machineName, clusterNamespace),
		validSecret(secondMachineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	tinkerbellMachineNamespacedName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	ctx := context.Background()

	firstMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, firstMachine)).To(Succeed(), "Getting first updated machine")

	_, err = reconcileMachineWithClient(client, secondTinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	tinkerbellMachineNamespacedName.Name = secondTinkerbellMachineName

	secondMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, secondMachine)).To(Succeed())

	g.Expect(firstMachine.Spec.HardwareName).NotTo(BeEquivalentTo(secondMachine.Spec.HardwareName),
		"Two machines use the same hardware")
}

func machineReconciliationUsesAlreadySelectedHardwareIfPatchingTinkerbellMachineFailed(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	expectedHardwareName := "alreadyOwnedHardware"
	alreadyOwnedHardware := validHardware(expectedHardwareName, uuid.New().String(), "2.2.2.2")
	alreadyOwnedHardware.Labels = map[string]string{
		machine.HardwareOwnerNameLabel:      tinkerbellMachineName,
		machine.HardwareOwnerNamespaceLabel: clusterNamespace,
	}

	hardwareUUID := uuid.New().String()

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		alreadyOwnedHardware,
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	ctx := context.Background()

	tinkerbellMachineNamespacedName := types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	updatedMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, updatedMachine)).To(Succeed())

	g.Expect(updatedMachine.Spec.HardwareName).To(BeEquivalentTo(expectedHardwareName),
		"Wrong hardware selected. Expected %q", expectedHardwareName)
}

func machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByRequiredHardwareAffinity(t *testing.T) {
	machineReconciliationHardwareAffinityHelper(t, testOptions{
		HardwareAffinity: &infrastructurev1.HardwareAffinity{
			Required: []infrastructurev1.HardwareAffinityTerm{
				{
					LabelSelector: metav1.LabelSelector{
						MatchExpressions: []metav1.LabelSelectorRequirement{
							{
								Key:      "rack",
								Operator: metav1.LabelSelectorOpIn,
								Values:   []string{"foo"},
							},
						},
					},
				},
			},
		},
	}, testOptions{
		HardwareAffinity: &infrastructurev1.HardwareAffinity{
			Required: []infrastructurev1.HardwareAffinityTerm{
				{
					LabelSelector: metav1.LabelSelector{
						MatchExpressions: []metav1.LabelSelectorRequirement{
							{
								Key:      "rack",
								Operator: metav1.LabelSelectorOpNotIn,
								Values:   []string{"foo", "baz"},
							},
						},
					},
				},
			},
		},
	},
		testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				Required: []infrastructurev1.HardwareAffinityTerm{
					// required terms are OR'd, so this one shouldn't affect the results
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "non-existent"},
						},
					},
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "baz"},
						},
					},
				},
			},
		})
}

func machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByPreferredHardwareAffinity(t *testing.T) {
	machineReconciliationHardwareAffinityHelper(t, testOptions{
		HardwareAffinity: &infrastructurev1.HardwareAffinity{
			Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
				{
					Weight: 12,
					HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "foo"},
						},
					},
				},
				{
					Weight: 10,
					HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "bar"},
						},
					},
				},
				{
					Weight: 11,
					HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "baz"},
						},
					},
				},
			},
		},
	},
		testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
					{
						Weight: 50,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "bar"},
							},
						},
					},
					{
						Weight: 49,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "baz"},
							},
						},
					},
					{
						Weight: 49,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpIn,
										Values:   []string{"foo"},
									},
								},
							},
						},
					},
				},
			},
		}, testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
					{
						Weight: 91,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpNotIn,
										Values:   []string{"bar", "foo"},
									},
								},
							},
						},
					},
					{
						Weight: 90,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpIn,
										Values:   []string{"foo"},
									},
								},
							},
						},
					},
				},
			},
		})
}

func machineReconciliationSelectsUniqueAndAvailablehardwareForEachMachineFilteringByRequiredAndPreferredHardwareAffinity(t *testing.T) {
	machineReconciliationHardwareAffinityHelper(t,
		testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				// least preferred per preferences, but required so we must pick it
				Required: []infrastructurev1.HardwareAffinityTerm{
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "foo"},
						},
					},
				},
				Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
					{
						Weight: 50,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "bar"},
							},
						},
					},
					{
						Weight: 50,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "baz"},
							},
						},
					},
					{
						Weight: 0,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpIn,
										Values:   []string{"foo"},
									},
								},
							},
						},
					},
				},
			},
		}, testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				// these are OR'd so it should select everything, but we select for 'bar' via preferences
				Required: []infrastructurev1.HardwareAffinityTerm{
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "non-existent"},
						},
					},
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "something-else"},
						},
					},
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "foo"},
						},
					},
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "bar"},
						},
					},
					{
						LabelSelector: metav1.LabelSelector{
							MatchLabels: map[string]string{"rack": "baz"},
						},
					},
				},
				Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
					{
						Weight: 91,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpNotIn,
										Values:   []string{"foo", "baz"},
									},
								},
							},
						},
					},
					{
						Weight: 90,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchExpressions: []metav1.LabelSelectorRequirement{
									{
										Key:      "rack",
										Operator: metav1.LabelSelectorOpIn,
										Values:   []string{"foo"},
									},
								},
							},
						},
					},
				},
			},
		},
		testOptions{
			HardwareAffinity: &infrastructurev1.HardwareAffinity{
				Required: []infrastructurev1.HardwareAffinityTerm{
					{
						LabelSelector: metav1.LabelSelector{
							MatchExpressions: []metav1.LabelSelectorRequirement{
								{
									Key:      "non-existent-key",
									Operator: metav1.LabelSelectorOpDoesNotExist,
								},
							},
						},
					},
				},
				Preferred: []infrastructurev1.WeightedHardwareAffinityTerm{
					{
						Weight: 50,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "baz"},
							},
						},
					},
					{
						Weight: 10,
						HardwareAffinityTerm: infrastructurev1.HardwareAffinityTerm{
							LabelSelector: metav1.LabelSelector{
								MatchLabels: map[string]string{"rack": "foo"},
							},
						},
					},
				},
			},
		})
}

func machineReconciliationHardwareAffinityHelper(t *testing.T, fooOptions testOptions, barOptions testOptions, bazOptions testOptions) {
	t.Helper()
	t.Parallel()
	g := NewWithT(t)

	fooMachineName := "fooMachineName"
	barMachineName := "barMachineName"
	bazMachineName := "bazMachineName"

	firstHardwareUUID := uuid.New().String()
	secondHardwareUUID := uuid.New().String()
	thirdHardwareUUID := uuid.New().String()

	fooTinkerbellMachineName := "machineInRackFoo"
	barTinkerbellMachineName := "machineInRackBar"
	bazTinkerbellMachineName := "machineInRackBaz"
	fooHardwareName := "hwInRackFoo"
	barHardwareName := "hwInRackBar"
	bazHardwareName := "hwInRackBaz"
	objects := []runtime.Object{
		validTinkerbellMachine(bazTinkerbellMachineName, clusterNamespace, bazMachineName, thirdHardwareUUID, bazOptions),
		validTinkerbellMachine(fooTinkerbellMachineName, clusterNamespace, fooMachineName, firstHardwareUUID, fooOptions),
		validTinkerbellMachine(barTinkerbellMachineName, clusterNamespace, barMachineName, secondHardwareUUID, barOptions),

		validCluster(clusterName, clusterNamespace),
		validTinkerbellCluster(clusterName, clusterNamespace),

		validHardware(bazHardwareName, thirdHardwareUUID, "3.3.3.3", testOptions{Labels: map[string]string{"rack": "baz"}}),
		validHardware(barHardwareName, secondHardwareUUID, "2.2.2.2", testOptions{Labels: map[string]string{"rack": "bar"}}),
		validHardware(fooHardwareName, firstHardwareUUID, "1.1.1.1", testOptions{Labels: map[string]string{"rack": "foo"}}),

		validMachine(barMachineName, clusterNamespace, clusterName),
		validMachine(fooMachineName, clusterNamespace, clusterName),
		validMachine(bazMachineName, clusterNamespace, clusterName),

		validSecret(fooMachineName, clusterNamespace),
		validSecret(barMachineName, clusterNamespace),
		validSecret(bazMachineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, fooTinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	tinkerbellMachineNamespacedName := types.NamespacedName{
		Name:      fooTinkerbellMachineName,
		Namespace: clusterNamespace,
	}

	ctx := context.Background()

	fooMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, fooMachine)).To(Succeed(), "Getting first updated machine")

	_, err = reconcileMachineWithClient(client, barTinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	tinkerbellMachineNamespacedName.Name = barTinkerbellMachineName
	barMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, barMachine)).To(Succeed())

	_, err = reconcileMachineWithClient(client, bazTinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred())

	tinkerbellMachineNamespacedName.Name = bazTinkerbellMachineName
	bazMachine := &infrastructurev1.TinkerbellMachine{}
	g.Expect(client.Get(ctx, tinkerbellMachineNamespacedName, bazMachine)).To(Succeed())

	g.Expect(fooMachine.Spec.HardwareName).To(Equal(fooHardwareName))
	g.Expect(barMachine.Spec.HardwareName).To(Equal(barHardwareName))
	g.Expect(bazMachine.Spec.HardwareName).To(Equal(bazHardwareName))
}

//nolint:staticcheck // Deprecated fields must remain functional for existing objects.
func Test_Machine_reconciliation_uses_cluster_level_template_override(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()

	clusterTemplateData := `version: "0.1"
name: cluster_override
global_timeout: 6000
tasks:
  - name: "cluster-task"
    worker: "{{.device_1}}"
    actions:
      - name: "cluster-action"
        image: cluster-image
        timeout: 90`

	tinkCluster := validTinkerbellCluster(clusterName, clusterNamespace)
	tinkCluster.Spec.TemplateOverride = clusterTemplateData

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		tinkCluster,
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	ctx := context.Background()

	template := &tinkv1.Template{}
	g.Expect(client.Get(ctx, types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}, template)).To(Succeed(), "Expected template to be created")

	g.Expect(template.Spec.Data).NotTo(BeNil(), "Expected template data to be set")
	g.Expect(*template.Spec.Data).To(Equal(clusterTemplateData),
		"Expected template data to match cluster-level override, diff: %s",
		cmp.Diff(clusterTemplateData, *template.Spec.Data))
}

//nolint:staticcheck // Deprecated fields must remain functional for existing objects.
func Test_Machine_reconciliation_uses_cluster_level_template_override_ref(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	hardwareUUID := uuid.New().String()

	refTemplateData := `version: "0.1"
name: ref_override
global_timeout: 6000
tasks:
  - name: "ref-task"
    worker: "{{.device_1}}"
    actions:
      - name: "ref-action"
        image: ref-image
        timeout: 90`
	refTemplate := &tinkv1.Template{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-shared-template",
			Namespace: clusterNamespace,
		},
		Spec: tinkv1.TemplateSpec{
			Data: &refTemplateData,
		},
	}

	tinkCluster := validTinkerbellCluster(clusterName, clusterNamespace)
	tinkCluster.Spec.TemplateOverrideRef = &infrastructurev1.ObjectRef{
		Name:      "my-shared-template",
		Namespace: clusterNamespace,
	}

	objects := []runtime.Object{
		validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
		validCluster(clusterName, clusterNamespace),
		tinkCluster,
		refTemplate,
		validHardware(hardwareName, hardwareUUID, hardwareIP),
		validMachine(machineName, clusterNamespace, clusterName),
		validSecret(machineName, clusterNamespace),
	}

	client := kubernetesClientWithObjects(t, objects)

	_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
	g.Expect(err).NotTo(HaveOccurred(), "Unexpected reconciliation error")

	ctx := context.Background()

	template := &tinkv1.Template{}
	g.Expect(client.Get(ctx, types.NamespacedName{
		Name:      tinkerbellMachineName,
		Namespace: clusterNamespace,
	}, template)).To(Succeed(), "Expected template to be created")

	g.Expect(template.Spec.Data).NotTo(BeNil(), "Expected template data to be set")
	g.Expect(*template.Spec.Data).To(Equal(refTemplateData),
		"Expected template data to match referenced template, diff: %s",
		cmp.Diff(refTemplateData, *template.Spec.Data))
}

func Test_Machine_reconciliation_uses_new_template_fields(t *testing.T) {
	t.Parallel()

	const (
		hardwareNamespace = "hardware-namespace"
		referencedData    = "referenced template data"
		annotationData    = "hardware annotation template data"
	)

	tests := []struct {
		name               string
		machineInline      string
		machineRef         bool
		clusterInline      string
		clusterRef         bool
		hardwareAnnotation bool
		wantTemplateData   string
	}{
		{
			name:             "machine templateInline",
			machineInline:    "machine inline template data",
			wantTemplateData: "machine inline template data",
		},
		{
			name:             "machine templateRef",
			machineRef:       true,
			wantTemplateData: referencedData,
		},
		{
			name:             "cluster templateInline",
			clusterInline:    "cluster inline template data",
			wantTemplateData: "cluster inline template data",
		},
		{
			name:             "cluster templateRef",
			clusterRef:       true,
			wantTemplateData: referencedData,
		},
		{
			name:               "machine template takes precedence over hardware annotation",
			machineInline:      "machine inline template data",
			hardwareAnnotation: true,
			wantTemplateData:   "machine inline template data",
		},
		{
			name:               "hardware annotation takes precedence over cluster template",
			clusterInline:      "cluster inline template data",
			hardwareAnnotation: true,
			wantTemplateData:   annotationData,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			hardwareUUID := uuid.New().String()
			tinkerbellMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
			tinkerbellMachine.Spec.TemplateInline = tt.machineInline
			if tt.machineRef {
				tinkerbellMachine.Spec.TemplateRef = &infrastructurev1.LocalObjectRef{Name: "referenced"}
			}

			tinkerbellCluster := validTinkerbellCluster(clusterName, clusterNamespace)
			tinkerbellCluster.Spec.TemplateInline = tt.clusterInline
			if tt.clusterRef {
				tinkerbellCluster.Spec.TemplateRef = &infrastructurev1.LocalObjectRef{Name: "referenced"}
			}

			hardware := validHardware(hardwareName, hardwareUUID, hardwareIP)
			hardware.Namespace = hardwareNamespace
			if tt.hardwareAnnotation {
				hardware.Annotations = map[string]string{
					machine.HardwareTemplateOverrideAnnotation: "annotation-template",
				}
			}

			objects := []runtime.Object{
				tinkerbellMachine,
				validCluster(clusterName, clusterNamespace),
				tinkerbellCluster,
				hardware,
				validMachine(machineName, clusterNamespace, clusterName),
				validSecret(machineName, clusterNamespace),
			}
			if tt.machineRef || tt.clusterRef {
				objects = append(objects, &tinkv1.Template{
					ObjectMeta: metav1.ObjectMeta{Name: "referenced", Namespace: hardwareNamespace},
					Spec:       tinkv1.TemplateSpec{Data: ptr.To(referencedData)},
				})
			}
			if tt.hardwareAnnotation {
				objects = append(objects, &tinkv1.Template{
					ObjectMeta: metav1.ObjectMeta{Name: "annotation-template", Namespace: hardwareNamespace},
					Spec:       tinkv1.TemplateSpec{Data: ptr.To(annotationData)},
				})
			}

			client := kubernetesClientWithObjects(t, objects)
			_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
			g.Expect(err).NotTo(HaveOccurred())

			template := &tinkv1.Template{}
			g.Expect(client.Get(context.Background(), types.NamespacedName{
				Name:      tinkerbellMachineName,
				Namespace: hardwareNamespace,
			}, template)).To(Succeed())
			g.Expect(template.Spec.Data).NotTo(BeNil())
			g.Expect(*template.Spec.Data).To(Equal(tt.wantTemplateData))
		})
	}
}

func Test_Machine_reconciliation_reports_template_ref_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		machineRef     bool
		clusterRef     bool
		templateExists bool
		templateData   *string
		wantField      string
	}{
		{
			name:       "missing machine template",
			machineRef: true,
			wantField:  "machine templateRef",
		},
		{
			name:           "machine template without data",
			machineRef:     true,
			templateExists: true,
			wantField:      "machine templateRef",
		},
		{
			name:       "missing cluster template",
			clusterRef: true,
			wantField:  "cluster templateRef",
		},
		{
			name:           "cluster template without data",
			clusterRef:     true,
			templateExists: true,
			wantField:      "cluster templateRef",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			const hardwareNamespace = "hardware-namespace"
			hardwareUUID := uuid.New().String()
			tinkerbellMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
			if tt.machineRef {
				tinkerbellMachine.Spec.TemplateRef = &infrastructurev1.LocalObjectRef{Name: "referenced"}
			}
			tinkerbellCluster := validTinkerbellCluster(clusterName, clusterNamespace)
			if tt.clusterRef {
				tinkerbellCluster.Spec.TemplateRef = &infrastructurev1.LocalObjectRef{Name: "referenced"}
			}
			hardware := validHardware(hardwareName, hardwareUUID, hardwareIP)
			hardware.Namespace = hardwareNamespace

			objects := []runtime.Object{
				tinkerbellMachine,
				validCluster(clusterName, clusterNamespace),
				tinkerbellCluster,
				hardware,
				validMachine(machineName, clusterNamespace, clusterName),
				validSecret(machineName, clusterNamespace),
			}
			if tt.templateExists {
				objects = append(objects, &tinkv1.Template{
					ObjectMeta: metav1.ObjectMeta{Name: "referenced", Namespace: hardwareNamespace},
					Spec:       tinkv1.TemplateSpec{Data: tt.templateData},
				})
			}

			client := kubernetesClientWithObjects(t, objects)
			_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
			g.Expect(err).To(HaveOccurred())
			g.Expect(err.Error()).To(ContainSubstring(tt.wantField))
			g.Expect(err.Error()).To(ContainSubstring("referenced"))
		})
	}
}

//nolint:staticcheck // Image lookup fields remain supported by the built-in default template.
func Test_Machine_reconciliation_defaults_cluster_os_version_for_image_lookup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		clusterOSDistro string
		machineOSDistro string
		wantOSDistro    string
		wantOSVersion   string
	}{
		{
			name:            "ubuntu cluster uses its default version",
			clusterOSDistro: "ubuntu",
			wantOSDistro:    "ubuntu",
			wantOSVersion:   "2004",
		},
		{
			name:            "non-ubuntu cluster leaves version empty",
			clusterOSDistro: "debian",
			wantOSDistro:    "debian",
		},
		{
			name:            "machine distro override inherits cluster default version",
			clusterOSDistro: "ubuntu",
			machineOSDistro: "alpine",
			wantOSDistro:    "alpine",
			wantOSVersion:   "2004",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			hardwareUUID := uuid.New().String()
			tinkerbellMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
			tinkerbellMachine.Spec.ImageLookupOSDistro = tt.machineOSDistro

			tinkerbellCluster := validTinkerbellCluster(clusterName, clusterNamespace)
			tinkerbellCluster.Spec.ImageLookupFormat = "{{.BaseRegistry}}/{{.OSDistro}}-{{.OSVersion}}:{{.KubernetesVersion}}.gz"
			tinkerbellCluster.Spec.ImageLookupBaseRegistry = "registry.example"
			tinkerbellCluster.Spec.ImageLookupOSDistro = tt.clusterOSDistro
			tinkerbellCluster.Spec.ImageLookupOSVersion = ""

			client := kubernetesClientWithObjects(t, []runtime.Object{
				tinkerbellMachine,
				validCluster(clusterName, clusterNamespace),
				tinkerbellCluster,
				validHardware(hardwareName, hardwareUUID, hardwareIP),
				validMachine(machineName, clusterNamespace, clusterName),
				validSecret(machineName, clusterNamespace),
			})

			_, err := reconcileMachineWithClient(client, tinkerbellMachineName, clusterNamespace)
			g.Expect(err).NotTo(HaveOccurred())

			template := &tinkv1.Template{}
			g.Expect(client.Get(context.Background(), types.NamespacedName{
				Name:      tinkerbellMachineName,
				Namespace: clusterNamespace,
			}, template)).To(Succeed())
			g.Expect(template.Spec.Data).NotTo(BeNil())
			g.Expect(*template.Spec.Data).To(ContainSubstring(
				fmt.Sprintf("IMG_URL: registry.example/%s-%s:1.19.4.gz", tt.wantOSDistro, tt.wantOSVersion),
			))
		})
	}
}

func Test_Machine_reconciliation_pausing(t *testing.T) {
	t.Parallel()

	t.Run("sets_paused_condition_when_machine_has_paused_annotation", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareUUID := uuid.New().String()

		pausedMachine := validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID)
		pausedMachine.Annotations = map[string]string{
			clusterv1.PausedAnnotation: "true",
		}

		objects := []runtime.Object{
			pausedMachine,
			validCluster(clusterName, clusterNamespace),
			validTinkerbellCluster(clusterName, clusterNamespace),
			validHardware(hardwareName, hardwareUUID, hardwareIP),
			validMachine(machineName, clusterNamespace, clusterName),
			validSecret(machineName, clusterNamespace),
		}

		k8sClient := kubernetesClientWithObjects(t, objects)

		result, err := reconcileMachineWithClient(k8sClient, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Reconciling should not fail when machine is paused")
		g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue when paused")

		updatedMachine := &infrastructurev1.TinkerbellMachine{}
		g.Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: tinkerbellMachineName, Namespace: clusterNamespace}, updatedMachine)).To(Succeed())

		pausedCondition := findCondition(updatedMachine.GetConditions(), clusterv1.PausedCondition)
		g.Expect(pausedCondition).NotTo(BeNil(), "Expected Paused condition to be set")
		g.Expect(pausedCondition.Status).To(Equal(metav1.ConditionTrue), "Expected Paused condition to be True")
		g.Expect(pausedCondition.Reason).To(Equal(clusterv1.PausedReason), "Expected Paused reason")
	})

	t.Run("sets_paused_condition_when_machine_has_paused_annotation_without_owner", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		// TinkerbellMachine with paused annotation but no OwnerRef (Machine not yet assigned).
		pausedMachine := &infrastructurev1.TinkerbellMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      tinkerbellMachineName,
				Namespace: clusterNamespace,
				Annotations: map[string]string{
					clusterv1.PausedAnnotation: "true",
				},
			},
		}

		objects := []runtime.Object{
			pausedMachine,
		}

		k8sClient := kubernetesClientWithObjects(t, objects)

		result, err := reconcileMachineWithClient(k8sClient, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Reconciling should not fail when machine is paused without owner")
		g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue when paused")

		updatedMachine := &infrastructurev1.TinkerbellMachine{}
		g.Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: tinkerbellMachineName, Namespace: clusterNamespace}, updatedMachine)).To(Succeed())

		pausedCondition := findCondition(updatedMachine.GetConditions(), clusterv1.PausedCondition)
		g.Expect(pausedCondition).NotTo(BeNil(), "Expected Paused condition to be set even without owner Machine")
		g.Expect(pausedCondition.Status).To(Equal(metav1.ConditionTrue), "Expected Paused condition to be True")
		g.Expect(pausedCondition.Reason).To(Equal(clusterv1.PausedReason), "Expected Paused reason")
	})

	t.Run("sets_paused_condition_when_cluster_is_paused", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareUUID := uuid.New().String()

		pausedCluster := validCluster(clusterName, clusterNamespace)
		pausedCluster.Spec.Paused = ptr.To(true)

		objects := []runtime.Object{
			validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
			pausedCluster,
			validTinkerbellCluster(clusterName, clusterNamespace),
			validHardware(hardwareName, hardwareUUID, hardwareIP),
			validMachine(machineName, clusterNamespace, clusterName),
			validSecret(machineName, clusterNamespace),
		}

		k8sClient := kubernetesClientWithObjects(t, objects)

		result, err := reconcileMachineWithClient(k8sClient, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Reconciling should not fail when cluster is paused")
		g.Expect(result.IsZero()).To(BeTrue(), "Expected no requeue when paused")

		updatedMachine := &infrastructurev1.TinkerbellMachine{}
		g.Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: tinkerbellMachineName, Namespace: clusterNamespace}, updatedMachine)).To(Succeed())

		pausedCondition := findCondition(updatedMachine.GetConditions(), clusterv1.PausedCondition)
		g.Expect(pausedCondition).NotTo(BeNil(), "Expected Paused condition to be set")
		g.Expect(pausedCondition.Status).To(Equal(metav1.ConditionTrue), "Expected Paused condition to be True")
		g.Expect(pausedCondition.Reason).To(Equal(clusterv1.PausedReason), "Expected Paused reason")
	})

	t.Run("sets_not_paused_condition_when_not_paused", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)

		hardwareUUID := uuid.New().String()

		objects := []runtime.Object{
			validTinkerbellMachine(tinkerbellMachineName, clusterNamespace, machineName, hardwareUUID),
			validCluster(clusterName, clusterNamespace),
			validTinkerbellCluster(clusterName, clusterNamespace),
			validHardware(hardwareName, hardwareUUID, hardwareIP),
			validMachine(machineName, clusterNamespace, clusterName),
			validSecret(machineName, clusterNamespace),
		}

		k8sClient := kubernetesClientWithObjects(t, objects)

		_, err := reconcileMachineWithClient(k8sClient, tinkerbellMachineName, clusterNamespace)
		g.Expect(err).NotTo(HaveOccurred(), "Reconciling should not fail")

		updatedMachine := &infrastructurev1.TinkerbellMachine{}
		g.Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: tinkerbellMachineName, Namespace: clusterNamespace}, updatedMachine)).To(Succeed())

		pausedCondition := findCondition(updatedMachine.GetConditions(), clusterv1.PausedCondition)
		g.Expect(pausedCondition).NotTo(BeNil(), "Expected Paused condition to be set")
		g.Expect(pausedCondition.Status).To(Equal(metav1.ConditionFalse), "Expected Paused condition to be False")
		g.Expect(pausedCondition.Reason).To(Equal(clusterv1.NotPausedReason), "Expected NotPaused reason")
	})
}

// findCondition returns the condition with the given type, or nil if not found.
//
//nolint:unparam
func findCondition(conditions []metav1.Condition, conditionType string) *metav1.Condition {
	for i := range conditions {
		if conditions[i].Type == conditionType {
			return &conditions[i]
		}
	}

	return nil
}
