// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Added for dkctl: P7 tests. See PATCHES.md.

package render

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	v1 "k8s.io/api/core/v1"
)

func TestToContainerStateTerminated(t *testing.T) {
	uu := map[string]struct {
		s v1.ContainerState
		e string
	}{
		"reason":    {s: v1.ContainerState{Terminated: &v1.ContainerStateTerminated{Reason: "Completed"}}, e: "Completed"},
		"no-reason": {s: v1.ContainerState{Terminated: &v1.ContainerStateTerminated{ExitCode: 137}}, e: "Terminated"},
		"waiting":   {s: v1.ContainerState{Waiting: &v1.ContainerStateWaiting{}}, e: "Waiting"},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			assert.Equal(t, u.e, ToContainerState(u.s))
		})
	}
}

func TestNodeStatusUnknown(t *testing.T) {
	uu := map[string]struct {
		conds  []v1.NodeCondition
		cordon bool
		e      string
	}{
		"ready":          {conds: []v1.NodeCondition{{Type: v1.NodeReady, Status: v1.ConditionTrue}}, e: "Ready"},
		"not-ready":      {conds: []v1.NodeCondition{{Type: v1.NodeReady, Status: v1.ConditionFalse}}, e: "NotReady"},
		"no-ready":       {conds: []v1.NodeCondition{{Type: v1.NodeMemoryPressure, Status: v1.ConditionFalse}}, e: "Unknown"},
		"none":           {e: "Unknown"},
		"none-cordoned":  {cordon: true, e: "SchedulingDisabled,Unknown"},
		"ready-cordoned": {conds: []v1.NodeCondition{{Type: v1.NodeReady, Status: v1.ConditionTrue}}, cordon: true, e: "Ready,SchedulingDisabled"},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			ss := make(sort.StringSlice, 10)
			status(u.conds, u.cordon, ss)
			sort.Sort(ss)
			assert.Equal(t, u.e, join(ss, ","))
		})
	}
}
