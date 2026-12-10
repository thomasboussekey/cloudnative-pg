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
	"sort"
	"strconv"

	corev1 "k8s.io/api/core/v1"

	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"
)

// MaxPeerID is the maximum value PgBouncer accepts as peer_id
const MaxPeerID = 16383

// GetPeerID returns the peer_id stored in the annotation of a Pod, or 0
// when the Pod has no valid one
func GetPeerID(pod *corev1.Pod) int {
	value, ok := pod.Annotations[utils.PoolerPeerIDAnnotationName]
	if !ok {
		return 0
	}
	id, err := strconv.Atoi(value)
	if err != nil || id < 1 || id > MaxPeerID {
		return 0
	}
	return id
}

// IsPeerCandidate returns whether a Pod takes part in the peering: it must
// be running, not being deleted and have an IP.
func IsPeerCandidate(pod *corev1.Pod) bool {
	return pod.DeletionTimestamp.IsZero() &&
		pod.Status.Phase == corev1.PodRunning &&
		pod.Status.PodIP != ""
}

// holdsPeerID returns whether a Pod keeps its peer_id reserved: only the
// Pods that are terminated release it. A Pod being deleted keeps it
// until it is gone, as it may still be serving queries.
func holdsPeerID(pod *corev1.Pod) bool {
	return pod.Status.Phase != corev1.PodFailed && pod.Status.Phase != corev1.PodSucceeded
}

// AllocatePeerIDs computes the peer_id to assign to the Pods of a Pooler.
// It returns the Pod names that need to be annotated, with the ID to set.
//
// Existing valid IDs are kept. When more Pods claim the same ID, the oldest
// one (then the lowest name) keeps it and the others get a new one. Pods
// without an ID get the lowest free one. Pods that are being deleted are
// never given a new ID.
func AllocatePeerIDs(pods []corev1.Pod) (map[string]int, error) {
	sorted := make([]*corev1.Pod, 0, len(pods))
	for i := range pods {
		if holdsPeerID(&pods[i]) {
			sorted = append(sorted, &pods[i])
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
			return a.CreationTimestamp.Before(&b.CreationTimestamp)
		}
		return a.Name < b.Name
	})

	used := make(map[int]struct{}, len(sorted))
	var pending []*corev1.Pod
	for _, pod := range sorted {
		id := GetPeerID(pod)
		if _, taken := used[id]; id == 0 || taken {
			pending = append(pending, pod)
			continue
		}
		used[id] = struct{}{}
	}

	changes := make(map[string]int, len(pending))
	next := 1
	for _, pod := range pending {
		if !pod.DeletionTimestamp.IsZero() {
			continue
		}
		for _, taken := used[next]; taken; _, taken = used[next] {
			next++
		}
		if next > MaxPeerID {
			return nil, fmt.Errorf("no free peer_id available, the maximum is %d", MaxPeerID)
		}
		used[next] = struct{}{}
		changes[pod.Name] = next
	}

	return changes, nil
}
