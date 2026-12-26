package main

import (
	"context"
	"sort"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.pvc.list: what is provisioned, not what is used.
//
// **Deliberately capacity, not %-used.** The PVC object states requested and
// (once bound) actual capacity; how full the filesystem inside it is is a
// different question the object cannot answer — that number lives in the
// kubelet's per-node stats/summary endpoint (cAdvisor volume stats), reached
// through a node proxy rather than a plain `kubectl get -o json`, and is not
// what this capability does. A capacity-only PVC list without that caveat
// would silently read as more than it is; the caveat is worth stating rather
// than shipping the column disguised as something it is not.

type pvcItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		StorageClassName string `json:"storageClassName"`
		Resources        struct {
			Requests struct {
				Storage string `json:"storage"`
			} `json:"requests"`
		} `json:"resources"`
	} `json:"spec"`
	Status struct {
		Phase    string `json:"phase"`
		Capacity struct {
			Storage string `json:"storage"`
		} `json:"capacity"`
	} `json:"status"`
}

func fetchPVCs(ctx context.Context, s selection) ([]pvcItem, *view.Error) {
	var pvcs list[pvcItem]
	if verr := getJSON(ctx, s, "persistentvolumeclaims", &pvcs); verr != nil {
		return nil, verr
	}
	sort.Slice(pvcs.Items, func(i, j int) bool {
		a, b := pvcs.Items[i].Metadata, pvcs.Items[j].Metadata
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Name < b.Name
	})
	return pvcs.Items, nil
}

func runPVCList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	pvcs, unread, verr := readListing(ctx, l, fetchPVCs)
	if verr != nil {
		return nil, verr
	}

	cols := []view.Column{}
	if l.wide() {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	cols = append(cols,
		view.Column{Name: "pvc", Role: view.RoleTitle},
		view.Column{Name: "status", Kind: view.KindStatus},
		view.Column{Name: "capacity", Kind: view.KindBytes},
		view.Column{Name: "requested", Kind: view.KindBytes, Priority: 2},
		view.Column{Name: "storage class", Priority: 1},
		view.Column{Name: "age", Kind: view.KindDuration},
	)
	claims := view.Table{Columns: cols}
	for _, p := range pvcs {
		var row []view.Cell
		if l.wide() {
			row = append(row, view.Plain(p.Metadata.Namespace))
		}
		claims.Add(append(row,
			view.Plain(p.Metadata.Name), claimCell(p.Status.Phase),
			quantityCell(p.Status.Capacity.Storage),
			quantityCell(p.Spec.Resources.Requests.Storage),
			view.Plain(p.Spec.StorageClassName), ageCell(p.Metadata.CreationTimestamp))...)
	}
	claims.Total = len(claims.Rows)
	t := withEmpty(claims,
		"no persistent volume claims in "+l.scopeWords())
	return withUnread(t, unread, 1), nil
}

// quantityBytes renders a Kubernetes byte quantity through this codebase's
// shared format.Bytes, so a PVC's capacity reads in the same units as every
// other byte count rta shows — rather than passing "10Gi" through as-is,
// which looks the same until a neighbouring row is "500Mi" and the two no
// longer share a scale at a glance. An unparseable or absent value (a PVC
// still Pending has no status.capacity yet) reports "" rather than "0 B",
// which would read as an empty volume instead of an unknown one.
func quantityBytes(q string) string {
	b, ok := parseBytes(q)
	if !ok {
		return ""
	}
	return format.Bytes(b)
}

// claimCell is a claim's phase, graded here where rta has no grade for its word.
// Pending is one it knows.
func claimCell(phase string) view.Cell {
	switch phase {
	case "Bound":
		return view.Status(phase, view.GradeOK)
	case "Lost":
		return view.Status(phase, view.GradeFail)
	}
	return view.Plain(phase)
}

// quantityCell is quantityBytes as a table's cell, valued in bytes.
func quantityCell(q string) view.Cell {
	b, ok := parseBytes(q)
	if !ok {
		return view.Plain("")
	}
	return view.Bytes(b)
}
