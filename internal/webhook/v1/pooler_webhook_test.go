/*
Copyright © contributors to CloudNativePG, established as
CloudNativePG a Series of LF Projects, LLC.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

SPDX-License-Identifier: Apache-2.0
*/

package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/ptr"

	apiv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Pooler validation", func() {
	var v *PoolerCustomValidator
	BeforeEach(func() {
		v = &PoolerCustomValidator{}
	})

	It("doesn't allow specifying authQuerySecret without any authQuery", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					AuthQuerySecret: &apiv1.LocalObjectReference{
						Name: "test",
					},
				},
			},
		}

		Expect(v.validatePgBouncer(pooler)).NotTo(BeEmpty())
	})

	It("doesn't allow specifying authQuery without any authQuerySecret", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					AuthQuery: "test",
				},
			},
		}

		Expect(v.validatePgBouncer(pooler)).NotTo(BeEmpty())
	})

	It("allows having both authQuery and authQuerySecret", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					AuthQuery: "test",
					AuthQuerySecret: &apiv1.LocalObjectReference{
						Name: "test",
					},
				},
			},
		}

		Expect(v.validatePgBouncer(pooler)).To(BeEmpty())
	})

	It("allows the autoconfiguration mode", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{},
			},
		}

		Expect(v.validatePgBouncer(pooler)).To(BeEmpty())
	})

	It("doesn't allow not specifying a cluster name", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				Cluster: apiv1.LocalObjectReference{Name: ""},
			},
		}
		Expect(v.validateCluster(pooler)).NotTo(BeEmpty())
	})

	It("doesn't allow to have a pooler with the same name of the cluster", func() {
		pooler := &apiv1.Pooler{
			ObjectMeta: metav1.ObjectMeta{
				Name: "test",
			},
			Spec: apiv1.PoolerSpec{
				Cluster: apiv1.LocalObjectReference{
					Name: "test",
				},
			},
		}
		Expect(v.validateCluster(pooler)).NotTo(BeEmpty())
	})

	It("doesn't complain when specifying a cluster name", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				Cluster: apiv1.LocalObjectReference{Name: "cluster-example"},
			},
		}
		Expect(v.validateCluster(pooler)).To(BeEmpty())
	})

	It("does complain when given a fixed parameter", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					Parameters: map[string]string{"pool_mode": "test"},
				},
			},
		}
		errs := v.validatePgbouncerGenericParameters(pooler)
		Expect(errs).To(HaveLen(1))
		Expect(errs[0].Field).To(Equal("spec.pgbouncer.parameters"))
	})

	It("does not complain when given a valid parameter", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					Parameters: map[string]string{"verbose": "10"},
				},
			},
		}
		Expect(v.validatePgbouncerGenericParameters(pooler)).To(BeEmpty())
	})

	It("does not complain when overriding auth_user", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					Parameters: map[string]string{"auth_user": "pgbouncer"},
				},
			},
		}
		Expect(v.validatePgbouncerGenericParameters(pooler)).To(BeEmpty())
	})
})

var _ = Describe("Pooler validateMonitoring", func() {
	var v *PoolerCustomValidator
	BeforeEach(func() {
		v = &PoolerCustomValidator{}
	})

	// tlsOnPooler builds a Pooler with monitoring.tls.enabled=true and the
	// requested PodMonitor/clientTLSSecret state. Every validateMonitoring
	// test below exercises the tls-enabled branch; the tls-disabled short-
	// circuit has its own dedicated test above.
	tlsOnPooler := func(enablePodMonitor bool, clientTLSSecret *apiv1.LocalObjectReference) *apiv1.Pooler {
		return &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				PgBouncer: &apiv1.PgBouncerSpec{
					ClientTLSSecret: clientTLSSecret,
				},
				Monitoring: &apiv1.PoolerMonitoringConfiguration{
					EnablePodMonitor: enablePodMonitor, //nolint:staticcheck
					TLSConfig:        &apiv1.PoolerMonitoringTLSConfiguration{Enabled: true},
				},
			},
		}
	}

	It("returns no error when metrics TLS is disabled", func() {
		Expect(v.validateMonitoring(&apiv1.Pooler{})).To(BeEmpty())
	})

	It("returns no error when metrics TLS is enabled and clientTLSSecret is set", func() {
		pooler := tlsOnPooler(true, &apiv1.LocalObjectReference{Name: "my-tls"})
		Expect(v.validateMonitoring(pooler)).To(BeEmpty())
	})

	It("returns no error when metrics TLS is enabled and the generated PodMonitor is disabled",
		func() {
			// Escape hatch: with enablePodMonitor=false (the default) the operator does not
			// generate a PodMonitor, so there is no misleading operator-side TLS config to
			// prevent. The user is wiring up their own scraper.
			pooler := tlsOnPooler(false, nil)
			Expect(v.validateMonitoring(pooler)).To(BeEmpty())
		})

	It("rejects when metrics TLS is enabled, generated PodMonitor is on, and clientTLSSecret is missing",
		func() {
			pooler := tlsOnPooler(true, nil)
			errs := v.validateMonitoring(pooler)
			Expect(errs).To(HaveLen(1))
			Expect(errs[0].Field).To(Equal("spec.pgbouncer.clientTLSSecret"))
			Expect(errs[0].Type).To(Equal(field.ErrorTypeRequired))
		})

	It("rejects when clientTLSSecret has an empty name", func() {
		pooler := tlsOnPooler(true, &apiv1.LocalObjectReference{Name: ""})
		Expect(v.validateMonitoring(pooler)).To(HaveLen(1))
	})

	It("rejects when pgbouncer is nil", func() {
		pooler := &apiv1.Pooler{
			Spec: apiv1.PoolerSpec{
				Monitoring: &apiv1.PoolerMonitoringConfiguration{
					EnablePodMonitor: true, //nolint:staticcheck
					TLSConfig:        &apiv1.PoolerMonitoringTLSConfiguration{Enabled: true},
				},
			},
		}
		Expect(v.validateMonitoring(pooler)).To(HaveLen(1))
	})
})

var _ = Describe("Pooler peering validation", func() {
	var v *PoolerCustomValidator

	newPooler := func(image string, instances int32) *apiv1.Pooler {
		return &apiv1.Pooler{
			ObjectMeta: metav1.ObjectMeta{Name: "pooler"},
			Spec: apiv1.PoolerSpec{
				Cluster:   apiv1.LocalObjectReference{Name: "cluster"},
				Instances: ptr.To(instances),
				PgBouncer: &apiv1.PgBouncerSpec{
					Image:         image,
					EnablePeering: ptr.To(true),
				},
			},
		}
	}

	BeforeEach(func() {
		v = &PoolerCustomValidator{}
	})

	DescribeTable("checks the PgBouncer version deduced from the image tag",
		func(image string, expectError bool) {
			errs := v.validatePeering(newPooler(image, 2))
			if expectError {
				Expect(errs).To(HaveLen(1))
			} else {
				Expect(errs).To(BeEmpty())
			}
		},
		Entry("rejects 1.18", "ghcr.io/cloudnative-pg/pgbouncer:1.18.0", true),
		Entry("rejects 1.17 with a registry port", "registry:5000/pgbouncer:1.17.9-debian", true),
		Entry("accepts 1.19", "ghcr.io/cloudnative-pg/pgbouncer:1.19.0", false),
		Entry("accepts 1.26", "ghcr.io/cloudnative-pg/pgbouncer:1.26.1", false),
		Entry("accepts 2.0", "pgbouncer:2.0.0", false),
		Entry("accepts a tag that is not a version", "pgbouncer:latest", false),
		Entry("accepts an image without a tag", "registry:5000/pgbouncer", false),
		Entry("ignores the digest", "pgbouncer:1.18.0@sha256:abc", true),
		Entry("accepts the default image", "", false),
	)

	It("does not validate the version when peering is disabled", func() {
		pooler := newPooler("pgbouncer:1.18.0", 2)
		pooler.Spec.PgBouncer.EnablePeering = ptr.To(false)
		Expect(v.validatePeering(pooler)).To(BeEmpty())
	})

	It("does not validate the version of an image catalog", func() {
		pooler := newPooler("", 2)
		pooler.Spec.PgBouncer.ImageCatalogRef = &apiv1.ImageCatalogComponentRef{}
		Expect(v.validatePeering(pooler)).To(BeEmpty())
	})

	It("reports an invalid peer_id parameter as reserved", func() {
		pooler := newPooler("", 2)
		pooler.Spec.PgBouncer.Parameters = map[string]string{"peer_id": "3"}
		Expect(v.validatePgbouncerGenericParameters(pooler)).To(HaveLen(1))
	})

	It("warns when peering is enabled with a single instance", func() {
		Expect(v.getAdmissionWarnings(newPooler("", 1))).To(ContainElement(ContainSubstring("enablePeering")))
		Expect(v.getAdmissionWarnings(newPooler("", 2))).ToNot(ContainElement(ContainSubstring("enablePeering")))
	})
})
