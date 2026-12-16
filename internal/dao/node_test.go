// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for dkctl: P6 tests. See PATCHES.md.

package dao_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/dao"
	"github.com/derailed/k9s/internal/render"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

func makeNodeFactory(nodes, podsPerNode int) dao.Factory {
	nn := make([]runtime.Object, 0, nodes)
	pp := make([]runtime.Object, 0, nodes*podsPerNode)
	for n := range nodes {
		name := fmt.Sprintf("node-%d", n)
		nn = append(nn, &unstructured.Unstructured{Object: map[string]any{
			"metadata": map[string]any{"name": name},
		}})
		for p := range podsPerNode {
			pp = append(pp, &unstructured.Unstructured{Object: map[string]any{
				"metadata": map[string]any{"namespace": "default", "name": fmt.Sprintf("%s-pod-%d", name, p)},
				"spec":     map[string]any{"nodeName": name},
			}})
		}
	}

	return &testFactory{inventory: map[string]map[*client.GVR][]runtime.Object{
		client.BlankNamespace: {client.NodeGVR: nn, client.PodGVR: pp},
	}}
}

func nodeListContext() context.Context {
	ctx := context.WithValue(context.Background(), internal.KeyPodCounting, true)
	return context.WithValue(ctx, internal.KeyWithMetrics, false)
}

func TestNodeListPodCount(t *testing.T) {
	f := makeNodeFactory(3, 2)
	oo, err := f.List(client.PodGVR, client.BlankNamespace, false, nil)
	require.NoError(t, err)
	// A pod that is not scheduled yet belongs to no node.
	oo = append(oo, &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"namespace": "default", "name": "pending"},
		"spec":     map[string]any{},
	}})
	f.(*testFactory).inventory[client.BlankNamespace][client.PodGVR] = oo

	var n dao.Node
	n.Init(f, client.NodeGVR)
	nn, err := n.List(nodeListContext(), client.BlankNamespace)
	require.NoError(t, err)
	require.Len(t, nn, 3)
	for _, o := range nn {
		nmx, ok := o.(*render.NodeWithMetrics)
		require.True(t, ok)
		assert.Equal(t, 2, nmx.PodCount, nmx.Raw.GetName())
	}
}

func TestNodeGetPodCount(t *testing.T) {
	var n dao.Node
	n.Init(makeNodeFactory(3, 2), client.NodeGVR)

	o, err := n.Get(nodeListContext(), "node-1")
	require.NoError(t, err)
	nmx, ok := o.(*render.NodeWithMetrics)
	require.True(t, ok)
	assert.Equal(t, 2, nmx.PodCount)
}

func BenchmarkNodeList(b *testing.B) {
	for _, nodes := range []int{50, 200, 1_000} {
		const podsPerNode = 30
		b.Run(fmt.Sprintf("nodes=%d/pods=%d", nodes, nodes*podsPerNode), func(b *testing.B) {
			var n dao.Node
			n.Init(makeNodeFactory(nodes, podsPerNode), client.NodeGVR)
			ctx := nodeListContext()

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := n.List(ctx, client.BlankNamespace); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkNodeGet(b *testing.B) {
	const nodes, podsPerNode = 200, 30
	var n dao.Node
	n.Init(makeNodeFactory(nodes, podsPerNode), client.NodeGVR)
	ctx := nodeListContext()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := n.Get(ctx, "node-1"); err != nil {
			b.Fatal(err)
		}
	}
}

func podWithResources(name, node, phase string, init, containers []map[string]any) runtime.Object {
	return &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"namespace": "default", "name": name},
		"spec": map[string]any{
			"nodeName":       node,
			"initContainers": toAnySlice(init),
			"containers":     toAnySlice(containers),
		},
		"status": map[string]any{"phase": phase},
	}}
}

func toAnySlice(mm []map[string]any) []any {
	aa := make([]any, 0, len(mm))
	for _, m := range mm {
		aa = append(aa, m)
	}
	return aa
}

func container(name, reqCPU, reqMem, limCPU, limMem string) map[string]any {
	return map[string]any{
		"name": name,
		"resources": map[string]any{
			"requests": map[string]any{"cpu": reqCPU, "memory": reqMem},
			"limits":   map[string]any{"cpu": limCPU, "memory": limMem},
		},
	}
}

func TestNodeListAllocated(t *testing.T) {
	f := makeNodeFactory(1, 0)
	f.(*testFactory).inventory[client.BlankNamespace][client.PodGVR] = []runtime.Object{
		podWithResources("a", "node-0", "Running", nil, []map[string]any{
			container("c1", "100m", "100Mi", "200m", "200Mi"),
			container("c2", "50m", "50Mi", "100m", "100Mi"),
		}),
		// An init container larger than the app containers sets the pod request.
		podWithResources("b", "node-0", "Pending",
			[]map[string]any{container("i", "500m", "10Mi", "1", "10Mi")},
			[]map[string]any{container("c", "100m", "100Mi", "200m", "200Mi")},
		),
		// Terminated pods are counted but not allocated, like kubectl describe node.
		podWithResources("done", "node-0", "Succeeded", nil, []map[string]any{
			container("c", "1", "1Gi", "1", "1Gi"),
		}),
	}

	var n dao.Node
	n.Init(f, client.NodeGVR)
	nn, err := n.List(nodeListContext(), client.BlankNamespace)
	require.NoError(t, err)
	require.Len(t, nn, 1)
	nmx, ok := nn[0].(*render.NodeWithMetrics)
	require.True(t, ok)
	assert.Equal(t, 3, nmx.PodCount)
	require.NotNil(t, nmx.Allocated)
	assert.Equal(t, int64(650), nmx.Allocated.Requests.Cpu().MilliValue())
	assert.Equal(t, int64(250*1024*1024), nmx.Allocated.Requests.Memory().Value())
	assert.Equal(t, int64(1300), nmx.Allocated.Limits.Cpu().MilliValue())
	assert.Equal(t, int64(500*1024*1024), nmx.Allocated.Limits.Memory().Value())
}

func TestNodeListNoPodCounting(t *testing.T) {
	var n dao.Node
	n.Init(makeNodeFactory(1, 2), client.NodeGVR)
	ctx := context.WithValue(context.Background(), internal.KeyPodCounting, false)
	ctx = context.WithValue(ctx, internal.KeyWithMetrics, false)
	nn, err := n.List(ctx, client.BlankNamespace)
	require.NoError(t, err)
	nmx, ok := nn[0].(*render.NodeWithMetrics)
	require.True(t, ok)
	assert.Equal(t, -1, nmx.PodCount)
	assert.Nil(t, nmx.Allocated)
}
