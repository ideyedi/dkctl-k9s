// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for dkctl: P6 tests. See PATCHES.md.

package render_test

import (
	"testing"

	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/render"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	mv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

func TestNodeRender(t *testing.T) {
	pom := render.NodeWithMetrics{
		Raw: load(t, "no"),
		MX:  makeNodeMX("n1", "10m", "20Mi"),
	}

	var no render.Node
	r := model1.NewRow(14)
	err := no.Render(&pom, "", &r)
	require.NoError(t, err)

	assert.Equal(t, "minikube", r.ID)
	e := model1.Fields{"minikube", "Ready", "master", "amd64", "0", "v1.15.2", "Buildroot 2018.05.3", "4.15.0", "192.168.64.107", "<none>", "0", "n/a", "n/a", "n/a", "n/a", "10", "4000", "0", "20", "7874", "0", "n/a", "n/a"}
	assert.Equal(t, e, r.Fields[:23])
}

func TestNodeRenderAllocated(t *testing.T) {
	pom := render.NodeWithMetrics{
		Raw:      load(t, "no"),
		PodCount: 3,
		Allocated: &render.NodeAllocated{
			Requests: makeRes("1", "1Gi"),
			Limits:   makeRes("2", "2Gi"),
		},
	}

	var no render.Node
	r := model1.NewRow(14)
	require.NoError(t, no.Render(&pom, "", &r))

	// 1000m/4000m, 1Gi/7874Mi, 2000m/4000m, 2Gi/7874Mi
	assert.Equal(t, model1.Fields{"3", "25", "13", "50", "26"}, r.Fields[10:15])
}

func BenchmarkNodeRender(b *testing.B) {
	var (
		no  render.Node
		r   = model1.NewRow(14)
		pom = render.NodeWithMetrics{
			Raw: load(b, "no"),
			MX:  makeNodeMX("n1", "10m", "10Mi"),
		}
	)

	b.ResetTimer()
	b.ReportAllocs()
	for range b.N {
		_ = no.Render(&pom, "", &r)
	}
}

// ----------------------------------------------------------------------------
// Helpers...

func makeNodeMX(name, cpu, mem string) *mv1beta1.NodeMetrics {
	return &mv1beta1.NodeMetrics{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
		},
		Usage: makeRes(cpu, mem),
	}
}
