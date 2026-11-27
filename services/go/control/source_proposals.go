package control

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// Receipts are private operational state; reading a started operation never
// retries its external mutation or implies its outcome has been confirmed.
func (s *Service) sourceProposals(r *http.Request, project string) (any, int, error) {
	q := r.URL.Query()
	limit, offset := 25, 0
	for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if raw := q.Get(key); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 0 || key == "limit" && (value < 1 || value > 100) || key == "offset" && value > 1000000 {
				return nil, 0, bad("Invalid source proposal pagination")
			}
			*target = value
		}
	}
	where, args := " WHERE project_id=?", []any{project}
	if id := q.Get("operation_id"); id != "" {
		where += " AND operation_id=?"
		args = append(args, id)
	}
	items, err := s.query(r.Context(), "SELECT operation_id,status,receipt_json,created_at FROM source_proposals"+where+" ORDER BY created_at DESC,operation_id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	for _, item := range items {
		item["created_at"] = requiredDate(item["created_at"])
		if raw := str(item["receipt_json"]); raw != "" {
			var receipt map[string]any
			if json.Unmarshal([]byte(raw), &receipt) == nil {
				// Retain the exact provider receipt rather than losing native IDs.
				item["receipt_json"] = encode(receipt)
			}
		}
	}
	return row{"proposals": items, "limit": limit, "offset": offset}, 200, nil
}
