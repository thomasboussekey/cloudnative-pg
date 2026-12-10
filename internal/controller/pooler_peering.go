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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	apiv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/specs/pgbouncer"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"
)

// reconcilePeerIDs makes sure every Pod of a Pooler with peering enabled
// has a unique peer_id annotation.
func (r *PoolerReconciler) reconcilePeerIDs(ctx context.Context, pooler *apiv1.Pooler) error {
	if !pooler.Spec.PgBouncer.IsPeeringEnabled() {
		return nil
	}

	contextLogger := log.FromContext(ctx)

	var pods corev1.PodList
	if err := r.List(ctx, &pods,
		client.InNamespace(pooler.Namespace),
		client.MatchingLabels{utils.PgbouncerNameLabel: pooler.Name},
	); err != nil {
		return fmt.Errorf("while listing the pods of the pooler: %w", err)
	}

	changes, err := pgbouncer.AllocatePeerIDs(pods.Items)
	if err != nil {
		return err
	}

	for i := range pods.Items {
		pod := &pods.Items[i]
		id, ok := changes[pod.Name]
		if !ok {
			continue
		}

		contextLogger.Info("Assigning peer_id to pooler pod", "podName", pod.Name, "peerID", id)
		original := pod.DeepCopy()
		if pod.Annotations == nil {
			pod.Annotations = make(map[string]string, 1)
		}
		pod.Annotations[utils.PoolerPeerIDAnnotationName] = fmt.Sprint(id)
		// The merge patch is optimistic-locked: if the Pod changed in the
		// meantime the reconciliation is retried with fresh data, so two
		// concurrent changes cannot produce a duplicated ID.
		if err := r.Patch(ctx, pod, client.MergeFromWithOptions(
			original, client.MergeFromWithOptimisticLock{},
		)); err != nil {
			return fmt.Errorf("while setting the peer_id of pod %s: %w", pod.Name, err)
		}
	}

	return nil
}

// mapPodToPooler enqueues the Pooler owning a Pod
func mapPodToPooler(_ context.Context, obj client.Object) []reconcile.Request {
	name, ok := obj.GetLabels()[utils.PgbouncerNameLabel]
	if !ok {
		return nil
	}
	return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: obj.GetNamespace(), Name: name}}}
}

// poolerPodPredicate filters the Pod events relevant for the peer_id
// allocation: creation, deletion and the changes of the fields the
// allocation depends on.
var poolerPodPredicate = predicate.Funcs{
	CreateFunc:  func(e event.CreateEvent) bool { return isPoolerPod(e.Object) },
	DeleteFunc:  func(e event.DeleteEvent) bool { return isPoolerPod(e.Object) },
	GenericFunc: func(event.GenericEvent) bool { return false },
	UpdateFunc: func(e event.UpdateEvent) bool {
		oldPod, okOld := e.ObjectOld.(*corev1.Pod)
		newPod, okNew := e.ObjectNew.(*corev1.Pod)
		if !okOld || !okNew || !isPoolerPod(newPod) {
			return false
		}
		return oldPod.Status.Phase != newPod.Status.Phase ||
			oldPod.DeletionTimestamp.IsZero() != newPod.DeletionTimestamp.IsZero() ||
			oldPod.Annotations[utils.PoolerPeerIDAnnotationName] !=
				newPod.Annotations[utils.PoolerPeerIDAnnotationName]
	},
}

func isPoolerPod(obj client.Object) bool {
	_, ok := obj.GetLabels()[utils.PgbouncerNameLabel]
	return ok
}
