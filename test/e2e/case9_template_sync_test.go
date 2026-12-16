// Copyright (c) 2020 Red Hat, Inc.
// Copyright Contributors to the Open Cluster Management project

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	policiesv1 "open-cluster-management.io/governance-policy-propagator/api/v1"
	"open-cluster-management.io/governance-policy-propagator/controllers/common"
	"open-cluster-management.io/governance-policy-propagator/test/utils"

	fwutils "open-cluster-management.io/governance-policy-framework-addon/controllers/utils"
)

var _ = Describe("Test template sync overrides namespace", func() {
	const (
		namespaceSetPolicyName       string = "case9-test-policy-with-ns"
		namespaceSetPolicyYaml       string = "../resources/case9_template_sync/case9-test-policy-with-ns.yaml"
		namespaceSetConfigPolicyName string = "case9-config-policy-with-ns"
	)

	BeforeEach(func() {
		hubApplyPolicy(namespaceSetPolicyName, namespaceSetPolicyYaml)
	})
	AfterEach(func() {
		By("Deleting a policy on the hub in ns:" + clusterNamespaceOnHub)
		_, err := kubectlHub("delete", "-f", namespaceSetPolicyYaml, "-n", clusterNamespaceOnHub, "--ignore-not-found")
		Expect(err).ShouldNot(HaveOccurred())

		opt := metav1.ListOptions{}
		utils.ListWithTimeout(clientManagedDynamic, gvrPolicy, opt, 0, true, defaultTimeoutSeconds)
	})
	It(
		"should override the namespace in the template and clear a template-error without a spec update",
		func(ctx SpecContext) {
			By("Checking that the ConfigurationPolicy was created in the cluster namespace")

			foundPlc := utils.GetWithTimeout(clientManagedDynamic, gvrConfigurationPolicy, namespaceSetConfigPolicyName,
				clusterNamespace, true, defaultTimeoutSeconds)
			Expect(foundPlc).NotTo(BeNil())

			cfgInt := clientManagedDynamic.Resource(gvrConfigurationPolicy).Namespace(clusterNamespace)

			By("Setting the ConfigurationPolicy status")

			compliancePatch := []byte(`[{"op":"add","path":"/status","value":{"compliant":"Pending"}}]`)
			_, err := cfgInt.Patch(ctx, namespaceSetConfigPolicyName, types.JSONPatchType,
				compliancePatch, metav1.PatchOptions{}, "status")
			Expect(err).ToNot(HaveOccurred())

			polInt := clientManagedDynamic.Resource(gvrPolicy).Namespace(clusterNamespace)
			managedPolicy, err := polInt.Get(ctx, namespaceSetPolicyName, metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred())

			policyCompliance := func(g Gomega) string {
				managedPolicy, err := polInt.Get(ctx, namespaceSetPolicyName, metav1.GetOptions{}, "status")
				g.Expect(err).ToNot(HaveOccurred())

				compliance, _, _ := unstructured.NestedString(managedPolicy.Object, "status", "compliant")

				return compliance
			}

			sendComplianceEvent := func(message string, compliance policiesv1.ComplianceState) {
				err = managedEventSender.SendEvent(
					ctx,
					foundPlc,
					metav1.OwnerReference{
						APIVersion: managedPolicy.GetAPIVersion(),
						Kind:       managedPolicy.GetKind(),
						Name:       managedPolicy.GetName(),
						UID:        managedPolicy.GetUID(),
					},
					fwutils.EventReason(clusterNamespace, namespaceSetConfigPolicyName),
					message,
					compliance,
				)
				Expect(err).ToNot(HaveOccurred())
			}

			By("Setting a transient template-error as the latest Policy status")
			sendComplianceEvent(
				"template-error; Failed to update policy template "+namespaceSetConfigPolicyName+": Timeout",
				policiesv1.NonCompliant,
			)

			Eventually(policyCompliance, defaultTimeoutSeconds, 1).Should(
				Equal(string(policiesv1.NonCompliant)))

			By("Triggering a reconcile without changing the ConfigurationPolicy spec")

			hubPolicyInt := clientHubDynamic.Resource(gvrPolicy).Namespace(clusterNamespaceOnHub)
			disabledPatch := []byte(`[{"op":"replace","path":"/spec/disabled","value":true}]`)
			_, err = hubPolicyInt.Patch(ctx, namespaceSetPolicyName, types.JSONPatchType,
				disabledPatch, metav1.PatchOptions{})
			Expect(err).ToNot(HaveOccurred())

			By("Checking that the ConfigurationPolicy compliance status is reset")
			Eventually(func(g Gomega) {
				cfgPolicy, err := cfgInt.Get(ctx, namespaceSetConfigPolicyName, metav1.GetOptions{}, "status")
				g.Expect(err).ToNot(HaveOccurred())

				_, found, err := unstructured.NestedString(cfgPolicy.Object, "status", "compliant")
				g.Expect(err).ToNot(HaveOccurred())
				g.Expect(found).To(BeFalse())
			}, defaultTimeoutSeconds*2, 1).Should(Succeed())

			By("Sending the ConfigurationPolicy recovery status")
			sendComplianceEvent("No violation detected", policiesv1.Compliant)

			By("Checking that the Policy no longer reports the template-error")
			Eventually(policyCompliance, defaultTimeoutSeconds, 1).Should(
				Equal(string(policiesv1.Compliant)))
		})
})

var _ = Describe("Test template sync", func() {
	const (
		case9PolicyName       string = "case9-test-policy"
		case9PolicyYaml       string = "../resources/case9_template_sync/case9-test-policy.yaml"
		case9ConfigPolicyName string = "case9-config-policy"
	)

	BeforeEach(func() {
		hubApplyPolicy(case9PolicyName, case9PolicyYaml)
	})
	AfterEach(func() {
		By("Deleting a policy on the hub in ns:" + clusterNamespaceOnHub)
		_, err := kubectlHub("delete", "-f", case9PolicyYaml, "-n", clusterNamespaceOnHub, "--ignore-not-found")
		Expect(err).ShouldNot(HaveOccurred())

		opt := metav1.ListOptions{}
		utils.ListWithTimeout(clientManagedDynamic, gvrPolicy, opt, 0, true, defaultTimeoutSeconds)
	})
	It("should create policy template on managed cluster", func() {
		By("Checking the configpolicy CR")

		yamlTrustedPlc := utils.ParseYaml("../resources/case9_template_sync/case9-config-policy.yaml")
		Eventually(func() any {
			trustedPlc := utils.GetWithTimeout(clientManagedDynamic, gvrConfigurationPolicy,
				case9ConfigPolicyName, clusterNamespace, true, defaultTimeoutSeconds)

			return trustedPlc.Object["spec"]
		}, defaultTimeoutSeconds, 1).Should(utils.SemanticEqual(yamlTrustedPlc.Object["spec"]))
	})
	It("should override remediationAction in spec", func(ctx SpecContext) {
		By("Patching policy remediationAction=enforce")

		plc := utils.GetWithTimeout(
			clientHubDynamic, gvrPolicy, case9PolicyName, clusterNamespaceOnHub, true, defaultTimeoutSeconds,
		)
		plc, err := patchRemediationAction(ctx, clientHubDynamic, plc, "enforce")
		Expect(err).ToNot(HaveOccurred())
		Expect(plc.Object["spec"].(map[string]any)["remediationAction"]).To(Equal("enforce"))
		By("Checking template policy remediationAction")
		Eventually(func() any {
			trustedPlc := utils.GetWithTimeout(clientManagedDynamic, gvrConfigurationPolicy,
				case9ConfigPolicyName, clusterNamespace, true, defaultTimeoutSeconds)

			return trustedPlc.Object["spec"].(map[string]any)["remediationAction"]
		}, defaultTimeoutSeconds, 1).Should(Equal("enforce"))
	})
	It("should still override remediationAction in spec when there is no remediationAction", func() {
		By("Updating policy with no remediationAction")
		hubApplyPolicy(case9PolicyName, "../resources/case9_template_sync/case9-test-policy-no-remediation.yaml")

		By("Checking template policy remediationAction")
		Eventually(func() any {
			trustedPlc := utils.GetWithTimeout(clientManagedDynamic, gvrConfigurationPolicy,
				case9ConfigPolicyName, clusterNamespace, true, defaultTimeoutSeconds)

			return trustedPlc.Object["spec"].(map[string]any)["remediationAction"]
		}, defaultTimeoutSeconds, 1).Should(Equal("enforce"))
	})
	It("should contains labels from parent policy", func() {
		By("Checking labels of template policy")

		plc := utils.GetWithTimeout(
			clientManagedDynamic, gvrPolicy, case9PolicyName, clusterNamespace, true, defaultTimeoutSeconds,
		)
		trustedPlc := utils.GetWithTimeout(
			clientManagedDynamic,
			gvrConfigurationPolicy,
			case9ConfigPolicyName,
			clusterNamespace,
			true,
			defaultTimeoutSeconds,
		)
		metadataLabels, ok := plc.Object["metadata"].(map[string]any)["labels"].(map[string]any)
		Expect(ok).To(BeTrue())
		trustedPlcObj, ok := trustedPlc.Object["metadata"].(map[string]any)
		Expect(ok).To(BeTrue())
		trustedPlcLabels, ok := trustedPlcObj["labels"].(map[string]any)
		Expect(ok).To(BeTrue())
		Expect(metadataLabels[common.ClusterNameLabel]).To(
			utils.SemanticEqual(trustedPlcLabels[common.ClusterNameLabel]))
		Expect(metadataLabels[common.ClusterNameLabel]).To(
			utils.SemanticEqual(trustedPlcLabels["cluster-name"]))
		Expect(metadataLabels[common.ClusterNamespaceLabel]).To(
			utils.SemanticEqual(trustedPlcLabels[common.ClusterNamespaceLabel]))
		Expect(metadataLabels[common.ClusterNamespaceLabel]).To(
			utils.SemanticEqual(trustedPlcLabels["cluster-namespace"]))
	})
	It("should delete template policy on managed cluster", func() {
		By("Deleting parent policy")

		_, err := kubectlHub("delete", "-f", case9PolicyYaml, "-n", clusterNamespaceOnHub)
		Expect(err).ShouldNot(HaveOccurred())

		opt := metav1.ListOptions{}
		utils.ListWithTimeout(clientManagedDynamic, gvrPolicy, opt, 0, true, defaultTimeoutSeconds)
		By("Checking the existence of template policy")
		utils.GetWithTimeout(
			clientManagedDynamic,
			gvrConfigurationPolicy,
			case9ConfigPolicyName,
			clusterNamespace,
			false,
			defaultTimeoutSeconds,
		)
	})
})
