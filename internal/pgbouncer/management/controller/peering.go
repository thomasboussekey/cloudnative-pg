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
	"context"
	"fmt"

	"github.com/cloudnative-pg/machinery/pkg/log"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"

	apiv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/management/pgbouncer/config"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/specs/pgbouncer"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"
)

// buildPeering computes the peering information of the Pod named selfName
// given the Pods of the Pooler. It returns nil when this Pod has no peer_id yet.
func buildPeering(selfName string, pods []corev1.Pod) *config.Peering {
	selfID := 0
	for i := range pods {
		if pods[i].Name == selfName {
			selfID = pgbouncer.GetPeerID(&pods[i])
			break
		}
	}
	if selfID == 0 {
		return nil
	}

	peering := &config.Peering{SelfID: selfID}
	for i := range pods {
		pod := &pods[i]
		id := pgbouncer.GetPeerID(pod)
		// A duplicated ID is transient, the operator is going to fix it
		if pod.Name == selfName || id == 0 || id == selfID || !pgbouncer.IsPeerCandidate(pod) {
			continue
		}
		peering.Peers = append(peering.Peers, config.Peer{ID: id, Host: pod.Status.PodIP})
	}

	return peering
}

// getPeering discovers the peer_id of this Pod and the other Pods of the
// Pooler. In case of errors the last known peering is returned, to avoid
// dropping the peers because of a transient failure.
func (r *PgBouncerReconciler) getPeering(ctx context.Context, pooler *apiv1.Pooler) *config.Peering {
	if !pooler.Spec.PgBouncer.IsPeeringEnabled() {
		r.lastPeering = nil
		return nil
	}

	contextLogger := log.FromContext(ctx)

	var pods corev1.PodList
	if err := r.client.List(ctx, &pods,
		ctrl.InNamespace(pooler.Namespace),
		ctrl.MatchingLabels{utils.PgbouncerNameLabel: pooler.Name},
	); err != nil {
		contextLogger.Error(err, "while listing the pods of the pooler, keeping the last known peers")
		return r.lastPeering
	}

	if r.podName == "" {
		contextLogger.Error(fmt.Errorf("POD_NAME is not set"), "cannot determine the peer_id of this pod")
		return r.lastPeering
	}

	r.lastPeering = buildPeering(r.podName, pods.Items)
	return r.lastPeering
}
