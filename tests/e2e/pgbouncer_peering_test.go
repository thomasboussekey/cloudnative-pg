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

package e2e

import (
	"fmt"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	apiv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	pkgutils "github.com/cloudnative-pg/cloudnative-pg/pkg/utils"
	"github.com/cloudnative-pg/cloudnative-pg/tests"
	clusterasserts "github.com/cloudnative-pg/cloudnative-pg/tests/internal/asserts/cluster"
	pgbouncerasserts "github.com/cloudnative-pg/cloudnative-pg/tests/internal/asserts/pgbouncer"
	"github.com/cloudnative-pg/cloudnative-pg/tests/utils/secrets"
	"github.com/cloudnative-pg/cloudnative-pg/tests/utils/yaml"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("PgBouncer peering", Ordered, Label(tests.LabelServiceConnectivity), func() {
	const (
		sampleFile       = fixturesDir + "/pgbouncer/cluster-pgbouncer.yaml.template"
		poolerSampleFile = fixturesDir + "/pgbouncer/pgbouncer_peering/pgbouncer-pooler-peering-rw.yaml"
		level            = tests.Low
		instances        = 3
		cancelAttempts   = 12
	)
	var namespace, clusterName, poolerName string

	BeforeEach(func() {
		if testLevelEnv.Depth < int(level) {
			Skip("Test depth is lower than the amount requested for this test")
		}
	})

	getPoolerPods := func(g Gomega) []corev1.Pod {
		podList := &corev1.PodList{}
		g.Expect(env.Client.List(env.Ctx, podList, ctrlclient.InNamespace(namespace),
			ctrlclient.MatchingLabels{pkgutils.PgbouncerNameLabel: poolerName})).To(Succeed())
		var pods []corev1.Pod
		for _, pod := range podList.Items {
			if pkgutils.IsPodActive(pod) && pkgutils.IsPodReady(pod) {
				pods = append(pods, pod)
			}
		}
		return pods
	}

	// assertPeersAreConfigured checks that every pooler Pod has a unique peer_id
	// and that its pgbouncer.ini lists all the other Pods as peers
	assertPeersAreConfigured := func() {
		GinkgoHelper()
		Eventually(func(g Gomega) {
			pods := getPoolerPods(g)
			g.Expect(pods).To(HaveLen(instances))

			ids := make(map[string]int, len(pods))
			seen := make(map[int]struct{}, len(pods))
			for i := range pods {
				id, err := strconv.Atoi(pods[i].Annotations[pkgutils.PoolerPeerIDAnnotationName])
				g.Expect(err).ToNot(HaveOccurred(), "pod %s has no peer_id", pods[i].Name)
				g.Expect(id).To(BeNumerically(">=", 1))
				g.Expect(seen).ToNot(HaveKey(id), "duplicated peer_id %d", id)
				seen[id] = struct{}{}
				ids[pods[i].Name] = id
			}

			timeout := 10 * time.Second
			for i := range pods {
				ini, _, err := env.EventuallyExecCommand(env.Ctx, pods[i], "pgbouncer", &timeout,
					"cat", "controller/configs/pgbouncer.ini")
				g.Expect(err).ToNot(HaveOccurred())
				g.Expect(ini).To(ContainSubstring(fmt.Sprintf("peer_id = %d\n", ids[pods[i].Name])))
				for j := range pods {
					if i == j {
						continue
					}
					g.Expect(ini).To(ContainSubstring(
						fmt.Sprintf("%d = host=%s port=5432", ids[pods[j].Name], pods[j].Status.PodIP)))
				}
			}
		}).WithTimeout(2 * time.Minute).Should(Succeed())
	}

	// assertCancellationsWork cancels long queries going through the pooler
	// Service several times. A cancel request is sent over a new connection,
	// that may be balanced to a Pod other than the one running the query:
	// without peering most of them would be lost.
	assertCancellationsWork := func() {
		GinkgoHelper()
		appUser, appPassword, err := secrets.GetCredentials(
			env.Ctx, env.Client, clusterName, namespace, apiv1.ApplicationUserSecretSuffix)
		Expect(err).ToNot(HaveOccurred())

		// psql sends a cancel request when it receives SIGINT. A query still
		// running after the timeout means the cancel request was lost.
		script := fmt.Sprintf(`
export PGPASSWORD=%q
ok=0
for i in $(seq 1 %d); do
  out=$(timeout -s INT -k 8 3 psql -h %s.%s.svc -U %s -d app -c 'SELECT pg_sleep(30)' 2>&1)
  if echo "$out" | grep -q 'canceling statement due to user request'; then ok=$((ok+1)); fi
done
echo "cancelled=$ok"
`, appPassword, cancelAttempts, poolerName, namespace, appUser)

		primaryPod := corev1.Pod{}
		Expect(env.Client.Get(env.Ctx,
			ctrlclient.ObjectKey{Namespace: namespace, Name: clusterName + "-1"}, &primaryPod)).To(Succeed())

		timeout := 10 * time.Minute
		out, _, err := env.EventuallyExecCommand(env.Ctx, primaryPod, "postgres", &timeout, "bash", "-c", script)
		Expect(err).ToNot(HaveOccurred())
		Expect(out).To(ContainSubstring(fmt.Sprintf("cancelled=%d", cancelAttempts)))
	}

	BeforeAll(func() {
		var err error
		namespace, err = env.CreateUniqueTestNamespace(env.Ctx, env.Client, "pgbouncer-peering")
		Expect(err).ToNot(HaveOccurred())
		clusterName, err = yaml.GetResourceNameFromYAML(env.Scheme, sampleFile)
		Expect(err).ToNot(HaveOccurred())
		poolerName, err = yaml.GetResourceNameFromYAML(env.Scheme, poolerSampleFile)
		Expect(err).ToNot(HaveOccurred())
		clusterasserts.AssertCreateCluster(env, testTimeouts, namespace, clusterName, sampleFile)
		pgbouncerasserts.AssertPgBouncerPoolerIsSetUp(env, namespace, poolerSampleFile, instances)
	})

	It("assigns a unique peer_id to every Pod and configures the peers", func() {
		assertPeersAreConfigured()
	})

	It("forwards the query cancellation requests to the Pod owning the session", func() {
		assertCancellationsWork()
	})

	It("keeps the peers consistent after a Pod is deleted", func() {
		By("deleting a pooler Pod", func() {
			pods := getPoolerPods(Default)
			Expect(pods).To(HaveLen(instances))
			Expect(env.Client.Delete(env.Ctx, &pods[0])).To(Succeed())
		})

		pgbouncerasserts.AssertPgBouncerPodsAreReady(env, namespace, poolerSampleFile, instances)
		assertPeersAreConfigured()
		assertCancellationsWork()
	})
})
