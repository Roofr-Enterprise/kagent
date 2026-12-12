package substrate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	ateapipb "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kagent-dev/kagent/go/api/v1alpha3"
	"github.com/kagent-dev/kagent/go/core/internal/egress"
)

func TestSandboxPreparationPinsCompleteInputs(t *testing.T) {
	template := &v1alpha3.SandboxTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "scratch", UID: "uid"}, Spec: v1alpha3.SandboxTemplateSpec{
		Workload:  v1alpha3.SandboxTemplateWorkload{Image: "tools@sha256:" + strings.Repeat("a", 64)},
		Substrate: v1alpha3.RuntimeSubstratePolicy{WorkerPoolRef: corev1.LocalObjectReference{Name: "default"}, SnapshotPolicy: v1alpha3.RuntimeSnapshotPolicy{Location: "s3://snapshots/"}},
	}}
	policy := SandboxPolicy{GuestImage: "guest@sha256:" + strings.Repeat("b", 64), CPU: "1", Memory: "1Gi"}
	actor, digest, snapshot, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	require.NotEqual(t, "5bf14bc98818a54bf4e59e5aca83de9bde5df22e9efa206b65e1389069a188c3", digest,
		"namespace-scoped placement must create a fresh immutable ActorTemplate")
	testWorkerPoolSelection(t, actor, template.Namespace, template.Spec.Substrate.WorkerPoolRef.Name)
	require.Contains(t, string(snapshot), policy.GuestImage)
	require.Equal(t, []string{"/run/kagent/guest/usr/local/bin/kagent-sandbox-guest"}, actor.Containers[0].Command)
	require.Equal(t, policy.GuestImage, actor.Volumes[1].Image.Reference)
	require.Equal(t, int64(1000), actor.Resources.Limits.CpuMillicores)
	require.Equal(t, int64(1<<30), actor.Resources.Limits.MemoryBytes)
	require.Equal(t, ateapipb.SnapshotFidelity_SNAPSHOT_FIDELITY_VOLUMES, actor.GetSnapshotConfig().GetPreferredFidelity())
	require.Equal(t, ateapipb.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_ENABLED, actor.GetSnapshotConfig().GetGoldenSnapshotConfig().GetMode())
	trust := actor.Volumes[2].GetSystemInfo().GetDataSources()[0].GetTrustBundle()
	require.Equal(t, []string{"egress-mitm.ate.dev"}, trust.GetNames())
	require.Equal(t, "trust-bundle.pem", trust.GetPath())
	_, same, _, err := SandboxActorTemplate(template, atev1.SandboxClassGvisor, policy, nil, egress.Access{})
	require.NoError(t, err)
	require.Equal(t, digest, same)
	template.Spec.EgressPolicyRefs = []v1alpha3.EgressPolicyReference{{Name: "live"}}
	_, unchanged, source, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	require.Equal(t, digest, unchanged, "policy references are live authorization")
	var recorded sandboxInputs
	require.NoError(t, json.Unmarshal(source, &recorded))
	require.Equal(t, template.Spec, recorded.Spec, "provenance retains the complete source spec")
	for _, change := range []struct {
		name   string
		mutate func(*v1alpha3.SandboxTemplate, *SandboxPolicy)
		class  atev1.SandboxClass
	}{
		{"guest", func(_ *v1alpha3.SandboxTemplate, p *SandboxPolicy) {
			p.GuestImage = "guest@sha256:" + strings.Repeat("c", 64)
		}, ""},
		{"identity", func(s *v1alpha3.SandboxTemplate, _ *SandboxPolicy) { s.UID = "new" }, ""},
		{"resources", func(_ *v1alpha3.SandboxTemplate, p *SandboxPolicy) { p.Memory = "2Gi" }, ""},
		{"class", func(_ *v1alpha3.SandboxTemplate, _ *SandboxPolicy) {}, atev1.SandboxClassMicroVM},
	} {
		t.Run(change.name, func(t *testing.T) {
			input, settings := template.DeepCopy(), policy
			change.mutate(input, &settings)
			_, changed, _, err := SandboxActorTemplate(input, change.class, settings, nil, egress.Access{})
			require.NoError(t, err)
			require.NotEqual(t, digest, changed)
		})
	}
	template.Spec.Env = []v1alpha3.RuntimeEnvVar{{Name: "SSL_CERT_FILE", Value: "/untrusted"}}
	actor, _, _, err = SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.ErrorContains(t, err, "reserved")
	require.Nil(t, actor)
}

func TestSandboxTemplateResourcesOverridePolicy(t *testing.T) {
	cpu, memory := resource.MustParse("4"), resource.MustParse("8Gi")
	template := &v1alpha3.SandboxTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "dev", UID: "uid"}, Spec: v1alpha3.SandboxTemplateSpec{
		Workload:  v1alpha3.SandboxTemplateWorkload{Image: "tools@sha256:" + strings.Repeat("a", 64)},
		Substrate: v1alpha3.RuntimeSubstratePolicy{WorkerPoolRef: corev1.LocalObjectReference{Name: "default"}},
		Resources: &v1alpha3.HarnessResources{CPU: &cpu, Memory: &memory},
	}}
	policy := SandboxPolicy{GuestImage: "guest@sha256:" + strings.Repeat("b", 64), CPU: "1", Memory: "1Gi"}
	actor, digest, _, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	require.Equal(t, int64(4000), actor.Resources.Limits.CpuMillicores)
	require.Equal(t, int64(8<<30), actor.Resources.Limits.MemoryBytes)

	template.Spec.Resources.Memory = nil
	actor, changed, _, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	require.Equal(t, int64(1<<30), actor.Resources.Limits.MemoryBytes, "omitted limit uses the controller policy")
	require.NotEqual(t, digest, changed, "resources are a revision input")
}

func TestSandboxExternalVolumes(t *testing.T) {
	template := &v1alpha3.SandboxTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "dev", UID: "uid"}, Spec: v1alpha3.SandboxTemplateSpec{
		Workload:  v1alpha3.SandboxTemplateWorkload{Image: "tools@sha256:" + strings.Repeat("a", 64)},
		Substrate: v1alpha3.RuntimeSubstratePolicy{WorkerPoolRef: corev1.LocalObjectReference{Name: "default"}},
		Volumes:   []v1alpha3.SandboxExternalVolume{{Name: "work", MountPath: "/work", Capacity: resource.MustParse("30Gi"), ExternalVolumeClass: "csi-nfs"}},
	}}
	policy := SandboxPolicy{GuestImage: "guest@sha256:" + strings.Repeat("b", 64), CPU: "1", Memory: "1Gi"}
	actor, digest, _, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	last := actor.Volumes[len(actor.Volumes)-1]
	require.Equal(t, "work", last.Name)
	require.Equal(t, int64(30<<30), last.GetExternal().GetTemplate().GetCapacityBytes())
	require.Equal(t, "csi-nfs", last.GetExternal().GetTemplate().GetExternalVolumeClass().GetName())
	mounts := actor.Containers[0].VolumeMounts
	require.Equal(t, "work", mounts[len(mounts)-1].GetName())
	require.Equal(t, "/work", mounts[len(mounts)-1].GetMountPath())

	template.Spec.Volumes[0].Capacity = resource.MustParse("40Gi")
	_, changed, _, err := SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.NoError(t, err)
	require.NotEqual(t, digest, changed, "volume size is an immutable revision input")

	template.Spec.Volumes[0].Name = "data"
	_, _, _, err = SandboxActorTemplate(template, "", policy, nil, egress.Access{})
	require.ErrorContains(t, err, "reserved")
}
