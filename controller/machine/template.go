package machine

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"regexp"
	"strings"
	"text/template"

	tinkv1 "github.com/tinkerbell/tinkerbell/api/v1alpha1/tinkerbell"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	infrastructurev1 "github.com/tinkerbell/cluster-api-provider-tinkerbell/api/v1beta1"
)

var (
	// ErrMissingName is the error returned when the WorfklowTemplate Name is not specified.
	ErrMissingName = fmt.Errorf("name can't be empty")

	// ErrMissingImageURL is the error returned when the WorfklowTemplate ImageURL is not specified.
	ErrMissingImageURL = fmt.Errorf("imageURL can't be empty")

	// ErrTemplateOverrideRefNoData is returned when a Template referenced by TemplateOverrideRef has no spec.data.
	ErrTemplateOverrideRefNoData = fmt.Errorf("template referenced by cluster TemplateOverrideRef has no spec.data")
)

const (
	workflowTemplate = `
version: "0.1"
name: {{.Name}}
global_timeout: 6000
tasks:
  - name: "{{.Name}}"
    worker: "{{.DeviceTemplateName}}"
    volumes:
      - /dev:/dev
      - /dev/console:/dev/console
      - /lib/firmware:/lib/firmware:ro
    actions:
      - name: "stream image"
        image: quay.io/tinkerbell/actions/oci2disk
        timeout: 600
        environment:
          IMG_URL: {{.ImageURL}}
          DEST_DISK: {{.DestDisk}}
          COMPRESSED: true
      - name: "add tink cloud-init config"
        image: quay.io/tinkerbell/actions/writefile
        timeout: 90
        environment:
          DEST_DISK: {{.DestPartition}}
          FS_TYPE: ext4
          DEST_PATH: /etc/cloud/cloud.cfg.d/10_tinkerbell.cfg
          UID: 0
          GID: 0
          MODE: 0600
          DIRMODE: 0700
          CONTENTS: |
            datasource:
              Ec2:
                metadata_urls: ["{{.MetadataURL}}"]
                strict_id: false
            system_info:
              default_user:
                name: tink
                groups: [wheel, adm]
                sudo: ["ALL=(ALL) NOPASSWD:ALL"]
                shell: /bin/bash
            manage_etc_hosts: localhost
            warnings:
              dsid_missing_source: off
      - name: "add tink cloud-init ds-config"
        image: quay.io/tinkerbell/actions/writefile
        timeout: 90
        environment:
          DEST_DISK: {{.DestPartition}}
          FS_TYPE: ext4
          DEST_PATH: /etc/cloud/ds-identify.cfg
          UID: 0
          GID: 0
          MODE: 0600
          DIRMODE: 0700
          CONTENTS: |
            datasource: Ec2
      - name: "kexec image"
        image: ghcr.io/jacobweinstock/waitdaemon:latest
        timeout: 90
        pid: host
        environment:
          BLOCK_DEVICE: {{.DestPartition}}
          FS_TYPE: ext4
          IMAGE: quay.io/tinkerbell/actions/kexec
          WAIT_SECONDS: 5
        volumes:
          - /var/run/docker.sock:/var/run/docker.sock
`
)

// WorkflowTemplate is a helper struct for rendering CAPT Template data.
type WorkflowTemplate struct {
	Name               string
	MetadataURL        string
	ImageURL           string
	DestDisk           string
	DestPartition      string
	DeviceTemplateName string
}

// Render renders workflow template for a given machine including user-data.
func (wt *WorkflowTemplate) Render() (string, error) {
	if wt.Name == "" {
		return "", ErrMissingName
	}

	if wt.ImageURL == "" {
		return "", ErrMissingImageURL
	}

	if wt.DeviceTemplateName == "" {
		wt.DeviceTemplateName = "{{.device_1}}"
	}

	tpl, err := template.New("template").Parse(workflowTemplate)
	if err != nil {
		return "", fmt.Errorf("unable to parse template: %w", err)
	}

	buf := &bytes.Buffer{}

	err = tpl.Execute(buf, wt)
	if err != nil {
		return "", fmt.Errorf("unable to execute template: %w", err)
	}

	return buf.String(), nil
}

func (scope *machineReconcileScope) templateExists() (bool, error) {
	namespacedName := types.NamespacedName{
		Name:      scope.tinkerbellMachine.Name,
		Namespace: scope.tinkerbellNamespace(),
	}

	templateObject := &tinkv1.Template{}
	err := scope.tinkerbellClient.Get(scope.ctx, namespacedName, templateObject)
	if err == nil {
		if !scope.ownsTemplate(templateObject) {
			return false, fmt.Errorf("template %q exists but is not owned by TinkerbellMachine %s/%s",
				namespacedName.String(), scope.tinkerbellMachine.Namespace, scope.tinkerbellMachine.Name)
		}

		return true, nil
	}

	if !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("checking if template exists: %w", err)
	}

	return false, nil
}

func (scope *machineReconcileScope) ownsTemplate(templateObject *tinkv1.Template) bool {
	labels := templateObject.GetLabels()
	if labels[LabelMachineName] != scope.tinkerbellMachine.Name ||
		labels[LabelMachineNamespace] != scope.tinkerbellMachine.Namespace {
		return false
	}

	return scope.hasExpectedTemplateControllerReference(templateObject)
}

func (scope *machineReconcileScope) hasExpectedTemplateControllerReference(templateObject *tinkv1.Template) bool {
	if !scope.isExternal() && templateObject.Namespace == scope.tinkerbellMachine.Namespace {
		owner := metav1.GetControllerOf(templateObject)
		return owner != nil &&
			owner.APIVersion == infrastructurev1.GroupVersion.String() &&
			owner.Kind == "TinkerbellMachine" &&
			owner.Name == scope.tinkerbellMachine.Name &&
			owner.UID == scope.tinkerbellMachine.UID
	}

	return true
}

type templateSource struct {
	name       string
	configured bool
}

type templateSelection struct {
	data    string
	reason  string
	message string
}

func validateTemplateSources(resource string, sources ...templateSource) error {
	var configured []string
	for _, source := range sources {
		if source.configured {
			configured = append(configured, source.name)
		}
	}
	if len(configured) > 1 {
		return fmt.Errorf("%s has multiple template sources set: %s", resource, strings.Join(configured, ", "))
	}

	return nil
}

//nolint:staticcheck // Deprecated fields remain supported as aliases.
func (scope *machineReconcileScope) validateClusterTemplateSources() error {
	if scope.tinkerbellCluster == nil {
		return nil
	}

	return validateTemplateSources(
		"cluster",
		templateSource{name: "templateInline", configured: scope.tinkerbellCluster.Spec.TemplateInline != ""},
		templateSource{name: "templateRef", configured: scope.tinkerbellCluster.Spec.TemplateRef != nil},
		templateSource{name: "templateOverride", configured: scope.tinkerbellCluster.Spec.TemplateOverride != ""},
		templateSource{name: "templateOverrideRef", configured: scope.tinkerbellCluster.Spec.TemplateOverrideRef != nil},
	)
}

//nolint:staticcheck // Deprecated fields remain supported as aliases.
func (scope *machineReconcileScope) clusterTemplateData() (templateSelection, error) {
	selection := templateSelection{reason: TinkerbellMachineTemplateFromClusterReason}
	switch {
	case scope.tinkerbellCluster.Spec.TemplateInline != "":
		selection.data = scope.tinkerbellCluster.Spec.TemplateInline
		selection.message = "cluster templateInline"
	case scope.tinkerbellCluster.Spec.TemplateRef != nil:
		name := scope.tinkerbellCluster.Spec.TemplateRef.Name
		data, err := scope.templateDataFromLocalRef(name, "cluster templateRef")
		if err != nil {
			return templateSelection{}, err
		}
		selection.data = data
		selection.message = fmt.Sprintf("cluster templateRef: Template %s/%s", scope.tinkerbellNamespace(), name)
	case scope.tinkerbellCluster.Spec.TemplateOverride != "":
		selection.data = scope.tinkerbellCluster.Spec.TemplateOverride
		selection.message = "cluster templateOverride (deprecated)"
	case scope.tinkerbellCluster.Spec.TemplateOverrideRef != nil:
		ref := scope.tinkerbellCluster.Spec.TemplateOverrideRef
		refTemplate := &tinkv1.Template{}
		namespacedName := types.NamespacedName{
			Name:      ref.Name,
			Namespace: cmp.Or(ref.Namespace, scope.tinkerbellNamespace()),
		}
		if err := scope.tinkerbellClient.Get(scope.ctx, namespacedName, refTemplate); err != nil {
			return templateSelection{}, fmt.Errorf("failed to get Template %q referenced by cluster TemplateOverrideRef: %w", namespacedName.String(), err)
		}
		if refTemplate.Spec.Data == nil || *refTemplate.Spec.Data == "" {
			return templateSelection{}, fmt.Errorf("%w: %s", ErrTemplateOverrideRefNoData, namespacedName.String())
		}
		selection.data = *refTemplate.Spec.Data
		selection.message = fmt.Sprintf("cluster templateOverrideRef: Template %s (deprecated)", namespacedName.String())
	}

	return selection, nil
}

func (scope *machineReconcileScope) templateDataFromLocalRef(name, field string) (string, error) {
	namespacedName := types.NamespacedName{
		Name:      name,
		Namespace: scope.tinkerbellNamespace(),
	}
	templateObject := &tinkv1.Template{}
	if err := scope.tinkerbellClient.Get(scope.ctx, namespacedName, templateObject); err != nil {
		return "", fmt.Errorf("failed to get Template %q referenced by %s: %w", namespacedName.String(), field, err)
	}
	if templateObject.Spec.Data == nil || *templateObject.Spec.Data == "" {
		return "", fmt.Errorf("%s %q has no spec.data", field, namespacedName.String())
	}

	return *templateObject.Spec.Data, nil
}

//nolint:staticcheck // Deprecated machine template aliases remain supported.
func (scope *machineReconcileScope) validateMachineTemplateSources() error {
	return validateTemplateSources(
		"machine",
		templateSource{name: "templateInline", configured: scope.tinkerbellMachine.Spec.TemplateInline != ""},
		templateSource{name: "templateRef", configured: scope.tinkerbellMachine.Spec.TemplateRef != nil},
		templateSource{name: "templateOverride", configured: scope.tinkerbellMachine.Spec.TemplateOverride != ""},
	)
}

//nolint:staticcheck // Deprecated machine template aliases remain supported.
func (scope *machineReconcileScope) machineTemplateData() (templateSelection, error) {
	selection := templateSelection{reason: TinkerbellMachineTemplateFromMachineReason}
	switch {
	case scope.tinkerbellMachine.Spec.TemplateInline != "":
		selection.data = scope.tinkerbellMachine.Spec.TemplateInline
		selection.message = "machine templateInline"
	case scope.tinkerbellMachine.Spec.TemplateRef != nil:
		name := scope.tinkerbellMachine.Spec.TemplateRef.Name
		data, err := scope.templateDataFromLocalRef(name, "machine templateRef")
		if err != nil {
			return templateSelection{}, err
		}
		selection.data = data
		selection.message = fmt.Sprintf("machine templateRef: Template %s/%s", scope.tinkerbellNamespace(), name)
	case scope.tinkerbellMachine.Spec.TemplateOverride != "":
		selection.data = scope.tinkerbellMachine.Spec.TemplateOverride
		selection.message = "machine templateOverride (deprecated)"
	}
	return selection, nil
}

func (scope *machineReconcileScope) templateData(hw *tinkv1.Hardware) (templateSelection, error) {
	if err := scope.validateClusterTemplateSources(); err != nil {
		return templateSelection{}, err
	}
	if err := scope.validateMachineTemplateSources(); err != nil {
		return templateSelection{}, err
	}

	annotationData, err := scope.templateFromAnnotation(hw)
	if err != nil {
		return templateSelection{}, fmt.Errorf("failed to get template from hardware annotation: %w", err)
	}
	if annotationData != "" {
		return templateSelection{
			data:   annotationData,
			reason: TinkerbellMachineTemplateFromHardwareReason,
			message: fmt.Sprintf("Template %s/%s from Hardware %s/%s annotation %s",
				hw.Namespace, hw.Annotations[HardwareTemplateOverrideAnnotation], hw.Namespace, hw.Name, HardwareTemplateOverrideAnnotation),
		}, nil
	}

	selection, err := scope.machineTemplateData()
	if err != nil || selection.data != "" {
		return selection, err
	}
	selection, err = scope.clusterTemplateData()
	if err != nil || selection.data != "" {
		return selection, err
	}
	data, err := scope.generateDefaultTemplate(hw)
	if err != nil {
		return templateSelection{}, err
	}
	return templateSelection{
		data: data, reason: TinkerbellMachineTemplateDefaultReason, message: "built-in default template (deprecated)",
	}, nil
}

func (scope *machineReconcileScope) createTemplate(hw *tinkv1.Hardware) error {
	if len(hw.Spec.Disks) < 1 {
		return ErrHardwareMissingDiskConfiguration
	}

	selection, err := scope.templateData(hw)
	if err != nil {
		scope.setTemplateResolutionFailedCondition(err)
		return err
	}
	scope.setTemplateResolvedCondition(selection)
	if err := scope.patch(); err != nil {
		return fmt.Errorf("persisting template selection: %w", err)
	}
	scope.log.Info("resolved template", "source", selection.reason, "detail", selection.message)

	templateObject := &tinkv1.Template{
		ObjectMeta: metav1.ObjectMeta{
			Name:      scope.tinkerbellMachine.Name,
			Namespace: scope.tinkerbellNamespace(),
		},
		Spec: tinkv1.TemplateSpec{
			Data: &selection.data,
		},
	}

	if err := scope.setResourceOwnership(templateObject); err != nil {
		return fmt.Errorf("setting template ownership: %w", err)
	}

	if err := scope.tinkerbellClient.Create(scope.ctx, templateObject); err != nil {
		return fmt.Errorf("creating Tinkerbell template: %w", err)
	}

	return nil
}

func (scope *machineReconcileScope) generateDefaultTemplate(hw *tinkv1.Hardware) (string, error) {
	targetDisk := hw.Spec.Disks[0].Device
	targetDevice := firstPartitionFromDevice(targetDisk)

	imageURL, err := scope.imageURL()
	if err != nil {
		return "", fmt.Errorf("failed to generate imageURL: %w", err)
	}

	metadataIP := os.Getenv("TINKERBELL_IP")
	if metadataIP == "" {
		metadataIP = "192.168.1.1"
	}

	metadataURL := fmt.Sprintf("http://%s:50061", metadataIP)

	workflowTemplate := WorkflowTemplate{
		Name:          scope.tinkerbellMachine.Name,
		MetadataURL:   metadataURL,
		ImageURL:      imageURL,
		DestDisk:      targetDisk,
		DestPartition: targetDevice,
	}

	templateData, err := workflowTemplate.Render()
	if err != nil {
		return "", fmt.Errorf("rendering template: %w", err)
	}
	return templateData, nil
}

func (scope *machineReconcileScope) templateFromAnnotation(hw *tinkv1.Hardware) (string, error) {
	templateData := ""
	// Check if hardware has an annotation 'hardware.tinkerbell.org/capt-template-override', if so,
	// use it as the name of a Template resource in the same namespace as the Hardware, load it,
	// and use it's spec.data as the template.
	scope.log.Info("hardware annotations", "annotations", hw.Annotations)
	if templateName, ok := hw.Annotations[HardwareTemplateOverrideAnnotation]; ok {
		scope.log.Info("found template override in Hardware annotation", "templateName", templateName, "namespace", hw.Namespace)
		overrideTemplate := &tinkv1.Template{}
		namespacedName := types.NamespacedName{
			Name:      templateName,
			Namespace: hw.Namespace,
		}
		if err := scope.tinkerbellClient.Get(scope.ctx, namespacedName, overrideTemplate); err != nil {
			return "", fmt.Errorf("failed to get Template %q specified in hardware annotation: %w", templateName, err)
		}
		if overrideTemplate.Spec.Data == nil || *overrideTemplate.Spec.Data == "" {
			return "", fmt.Errorf("template %q specified in hardware annotation has no spec.data", namespacedName.String())
		}
		scope.log.V(4).Info("found template override in Hardware annotations, using it as template", "templateName", templateName)
		templateData = *overrideTemplate.Spec.Data
	}
	return templateData, nil
}

func firstPartitionFromDevice(device string) string {
	nvmeDevice := regexp.MustCompile(`^/dev/nvme\d+n\d+$`)
	emmcDevice := regexp.MustCompile(`^/dev/mmcblk\d+$`)

	switch {
	case nvmeDevice.MatchString(device), emmcDevice.MatchString(device):
		return fmt.Sprintf("%sp1", device)
	default:
		return fmt.Sprintf("%s1", device)
	}
}

func (scope *machineReconcileScope) ensureTemplate(hardware *tinkv1.Hardware) error {
	// TODO: should this reconccile the template instead of just ensuring it exists?
	templateExists, err := scope.templateExists()
	if err != nil {
		return fmt.Errorf("checking if Template exists: %w", err)
	}

	if templateExists {
		return nil
	}

	scope.log.Info("template for machine does not exist, creating")

	return scope.createTemplate(hardware)
}

// removeTemplate makes sure template for TinkerbellMachine has been cleaned up.
func (scope *machineReconcileScope) removeTemplate() error {
	namespacedName := types.NamespacedName{
		Name:      scope.tinkerbellMachine.Name,
		Namespace: scope.tinkerbellNamespace(),
	}
	templateObject := &tinkv1.Template{}

	err := scope.tinkerbellClient.Get(scope.ctx, namespacedName, templateObject)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}

		return fmt.Errorf("checking if template exists: %w", err)
	}

	if !scope.ownsTemplate(templateObject) {
		scope.log.Info("Leaving Template not owned by machine", "name", namespacedName)
		return nil
	}

	scope.log.Info("Removing Template", "name", namespacedName)
	if err := scope.tinkerbellClient.Delete(scope.ctx, templateObject); err != nil {
		return fmt.Errorf("ensuring template has been removed: %w", err)
	}

	return nil
}

//nolint:staticcheck // Image lookup fields are deprecated but remain supported by the default template.
func (scope *machineReconcileScope) imageURL() (string, error) {
	imageLookupFormat := scope.tinkerbellMachine.Spec.ImageLookupFormat
	if imageLookupFormat == "" {
		imageLookupFormat = scope.tinkerbellCluster.Spec.ImageLookupFormat
	}

	imageLookupBaseRegistry := scope.tinkerbellMachine.Spec.ImageLookupBaseRegistry
	if imageLookupBaseRegistry == "" {
		imageLookupBaseRegistry = scope.tinkerbellCluster.Spec.ImageLookupBaseRegistry
	}

	imageLookupOSDistro := scope.tinkerbellMachine.Spec.ImageLookupOSDistro
	if imageLookupOSDistro == "" {
		imageLookupOSDistro = scope.tinkerbellCluster.Spec.ImageLookupOSDistro
	}

	imageLookupOSVersion := scope.tinkerbellMachine.Spec.ImageLookupOSVersion
	if imageLookupOSVersion == "" {
		imageLookupOSVersion = scope.tinkerbellCluster.Spec.ImageLookupOSVersion
	}

	return imageURL(
		imageLookupFormat,
		imageLookupBaseRegistry,
		imageLookupOSDistro,
		imageLookupOSVersion,
		scope.machine.Spec.Version,
	)
}

func imageURL(imageFormat, baseRegistry, osDistro, osVersion, kubernetesVersion string) (string, error) {
	type image struct {
		BaseRegistry      string
		OSDistro          string
		OSVersion         string
		KubernetesVersion string
	}

	imageParams := image{
		BaseRegistry:      baseRegistry,
		OSDistro:          strings.ToLower(osDistro),
		OSVersion:         strings.ReplaceAll(osVersion, ".", ""),
		KubernetesVersion: kubernetesVersion,
	}

	var buf bytes.Buffer

	template, err := template.New("image").Parse(imageFormat)
	if err != nil {
		return "", fmt.Errorf("failed to create template from string %q: %w", imageFormat, err)
	}

	if err := template.Execute(&buf, imageParams); err != nil {
		return "", fmt.Errorf("failed to populate template %q: %w", imageFormat, err)
	}

	return buf.String(), nil
}
