package service

import (
	"context"
	"encoding/json"
	"time"
)

func (s *Service) ParcelGraph(ctx context.Context, parcelID string) (map[string]any, error) {
	exists, err := s.repo.ParcelExists(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrUnknownParcel
	}
	nodes, edges, err := s.repo.GraphForParcel(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	nodeOut := make([]map[string]any, 0, len(nodes))
	for _, node := range nodes {
		item := map[string]any{
			"id":       node.ID,
			"kind":     node.Kind,
			"has_geom": node.HasGeom,
		}
		if node.RefID != nil {
			item["ref_id"] = *node.RefID
		}
		if len(node.Props) > 0 {
			var props any
			if json.Unmarshal(node.Props, &props) == nil {
				item["props"] = props
			}
		}
		nodeOut = append(nodeOut, item)
	}
	edgeOut := make([]map[string]any, 0, len(edges))
	for _, edge := range edges {
		item := map[string]any{
			"id":       edge.ID,
			"src":      edge.Src,
			"rel":      edge.Rel,
			"dst":      edge.Dst,
			"valid_at": edge.ValidAt.UTC().Format(time.RFC3339Nano),
		}
		if len(edge.Props) > 0 {
			var props any
			if json.Unmarshal(edge.Props, &props) == nil {
				item["props"] = props
			}
		}
		edgeOut = append(edgeOut, item)
	}
	return map[string]any{
		"parcel_id": parcelID,
		"node_id":   "parcel:" + parcelID,
		"nodes":     nodeOut,
		"edges":     edgeOut,
		"triples":   len(edgeOut),
	}, nil
}
