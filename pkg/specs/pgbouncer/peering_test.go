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

package pgbouncer

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("peer_id allocation", func() {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	newPod := func(name string, age int, id string) corev1.Pod {
		pod := corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:              name,
				CreationTimestamp: metav1.NewTime(base.Add(time.Duration(age) * time.Minute)),
			},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		}
		if id != "" {
			pod.Annotations = map[string]string{utils.PoolerPeerIDAnnotationName: id}
		}
		return pod
	}

	It("assigns the lowest free IDs to the Pods without one", func() {
		changes, err := AllocatePeerIDs([]corev1.Pod{
			newPod("a", 0, "2"), newPod("b", 1, ""), newPod("c", 2, ""),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"b": 1, "c": 3}))
	})

	It("changes nothing when every Pod has a unique ID", func() {
		changes, err := AllocatePeerIDs([]corev1.Pod{newPod("a", 0, "1"), newPod("b", 1, "2")})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(BeEmpty())
	})

	It("lets the oldest Pod keep a duplicated ID", func() {
		changes, err := AllocatePeerIDs([]corev1.Pod{newPod("new", 5, "1"), newPod("old", 0, "1")})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"new": 2}))
	})

	It("replaces invalid IDs", func() {
		changes, err := AllocatePeerIDs([]corev1.Pod{
			newPod("a", 0, "abc"), newPod("b", 1, "0"), newPod("c", 2, "16384"),
		})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"a": 1, "b": 2, "c": 3}))
	})

	It("releases the ID of terminated Pods", func() {
		failed := newPod("failed", 0, "1")
		failed.Status.Phase = corev1.PodFailed
		changes, err := AllocatePeerIDs([]corev1.Pod{failed, newPod("b", 1, "")})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"b": 1}))
	})

	It("keeps reserved the ID of a Pod being deleted, without assigning it a new one", func() {
		now := metav1.Now()
		deleting := newPod("deleting", 0, "1")
		deleting.DeletionTimestamp = &now
		noID := newPod("noid", 1, "")
		noID.DeletionTimestamp = &now
		changes, err := AllocatePeerIDs([]corev1.Pod{deleting, noID, newPod("c", 2, "")})
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"c": 2}))
	})

	It("is deterministic", func() {
		pods := []corev1.Pod{newPod("b", 0, ""), newPod("a", 0, "")}
		changes, err := AllocatePeerIDs(pods)
		Expect(err).ToNot(HaveOccurred())
		Expect(changes).To(Equal(map[string]int{"a": 1, "b": 2}))
	})

	It("fails when no ID is left", func() {
		pods := make([]corev1.Pod, 0, MaxPeerID+1)
		for i := 1; i <= MaxPeerID; i++ {
			pods = append(pods, newPod(fmt.Sprintf("p%d", i), i, fmt.Sprint(i)))
		}
		pods = append(pods, newPod("extra", MaxPeerID+1, ""))
		_, err := AllocatePeerIDs(pods)
		Expect(err).To(HaveOccurred())
	})

	It("selects the Pods taking part in the peering", func() {
		ready := newPod("a", 0, "1")
		ready.Status.PodIP = "10.0.0.1"
		Expect(IsPeerCandidate(&ready)).To(BeTrue())

		noIP := ready
		noIP.Status.PodIP = ""
		Expect(IsPeerCandidate(&noIP)).To(BeFalse())

		now := metav1.Now()
		deleting := ready
		deleting.DeletionTimestamp = &now
		Expect(IsPeerCandidate(&deleting)).To(BeFalse())
	})
})
