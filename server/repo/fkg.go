package repo

import (
	"context"
	"encoding/json"
	"time"
)

type FKGNode struct {
	ID      string
	Kind    string
	RefID   *string
	Props   json.RawMessage
	HasGeom bool
}

type FKGEdge struct {
	ID      int64
	Src     string
	Rel     string
	Dst     string
	Props   json.RawMessage
	ValidAt time.Time
}

func (r *Repo) GraphForParcel(ctx context.Context, parcelID string) ([]FKGNode, []FKGEdge, error) {
	nodeID := "parcel:" + parcelID
	nodeRows, err := r.pool.Query(ctx, `
		WITH linked AS (
			SELECT $1::text AS id
			UNION
			SELECT DISTINCT e.dst
			FROM fkg_edges e
			JOIN LATERAL (
				SELECT max(valid_at) AS valid_at
				FROM fkg_edges e2
				WHERE e2.src = e.src AND e2.rel = e.rel AND e2.dst = e.dst
			) latest ON latest.valid_at = e.valid_at
			WHERE e.src = $1
			UNION
			SELECT DISTINCT e.src
			FROM fkg_edges e
			JOIN LATERAL (
				SELECT max(valid_at) AS valid_at
				FROM fkg_edges e2
				WHERE e2.src = e.src AND e2.rel = e.rel AND e2.dst = e.dst
			) latest ON latest.valid_at = e.valid_at
			WHERE e.dst = $1
		)
		SELECT n.id, n.kind, n.ref_id, n.props, n.geom IS NOT NULL
		FROM fkg_nodes n
		JOIN linked l ON l.id = n.id
		ORDER BY n.kind, n.id
	`, nodeID)
	if err != nil {
		return nil, nil, err
	}
	defer nodeRows.Close()
	var nodes []FKGNode
	for nodeRows.Next() {
		var row FKGNode
		if err := nodeRows.Scan(&row.ID, &row.Kind, &row.RefID, &row.Props, &row.HasGeom); err != nil {
			return nil, nil, err
		}
		nodes = append(nodes, row)
	}
	if err := nodeRows.Err(); err != nil {
		return nil, nil, err
	}

	edgeRows, err := r.pool.Query(ctx, `
		SELECT e.id, e.src, e.rel, e.dst, e.props, e.valid_at
		FROM fkg_edges e
		JOIN LATERAL (
			SELECT max(valid_at) AS valid_at
			FROM fkg_edges e2
			WHERE e2.src = e.src AND e2.rel = e.rel AND e2.dst = e.dst
		) latest ON latest.valid_at = e.valid_at
		WHERE e.src = $1 OR e.dst = $1
		ORDER BY e.rel, e.valid_at DESC, e.id
	`, nodeID)
	if err != nil {
		return nil, nil, err
	}
	defer edgeRows.Close()
	var edges []FKGEdge
	for edgeRows.Next() {
		var row FKGEdge
		if err := edgeRows.Scan(&row.ID, &row.Src, &row.Rel, &row.Dst, &row.Props, &row.ValidAt); err != nil {
			return nil, nil, err
		}
		edges = append(edges, row)
	}
	return nodes, edges, edgeRows.Err()
}
