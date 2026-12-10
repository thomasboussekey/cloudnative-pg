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

package controller

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/cloudnative-pg/cloudnative-pg/pkg/management/pgbouncer/config"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("buildPeering", func() {
	newPod := func(name, id, ip string) corev1.Pod {
		pod := corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, PodIP: ip},
		}
		if id != "" {
			pod.Annotations = map[string]string{utils.PoolerPeerIDAnnotationName: id}
		}
		return pod
	}

	It("returns the other running Pods as peers", func() {
		Expect(buildPeering("a", []corev1.Pod{
			newPod("a", "1", "10.0.0.1"), newPod("b", "2", "10.0.0.2"), newPod("c", "3", "10.0.0.3"),
		})).To(Equal(&config.Peering{
			SelfID: 1,
			Peers:  []config.Peer{{ID: 2, Host: "10.0.0.2"}, {ID: 3, Host: "10.0.0.3"}},
		}))
	})

	It("returns nil while this Pod has no peer_id", func() {
		Expect(buildPeering("a", []corev1.Pod{newPod("a", "", "10.0.0.1"), newPod("b", "2", "10.0.0.2")})).To(BeNil())
	})

	It("returns nil when this Pod is not found", func() {
		Expect(buildPeering("a", []corev1.Pod{newPod("b", "2", "10.0.0.2")})).To(BeNil())
	})

	It("skips the Pods without ID, without IP, not running, or with a duplicated ID", func() {
		pending := newPod("pending", "4", "10.0.0.4")
		pending.Status.Phase = corev1.PodPending
		Expect(buildPeering("a", []corev1.Pod{
			newPod("a", "1", "10.0.0.1"),
			newPod("noid", "", "10.0.0.2"),
			newPod("noip", "3", ""),
			pending,
			newPod("dup", "1", "10.0.0.5"),
		})).To(Equal(&config.Peering{SelfID: 1}))
	})
})
