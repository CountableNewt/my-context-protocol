package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// Feedback workflow is private operational state, separate from optionally
// published feedback evidence. Reconciliation must not erase a user's triage.
const FeedbackMigrationSQL = `CREATE TABLE feedback_triage(feedback_id TEXT PRIMARY KEY REFERENCES skill_feedback(id) ON DELETE CASCADE,status TEXT NOT NULL CHECK(status IN ('open','acknowledged','resolved','dismissed')),revision INTEGER NOT NULL CHECK(revision>0),resolution TEXT,resolution_kind TEXT CHECK(resolution_kind IN ('updated','removed')),source_proposal_id TEXT REFERENCES source_proposals(operation_id) ON DELETE SET NULL,resolved_release_id TEXT REFERENCES releases(id) ON DELETE SET NULL,resolved_version TEXT,updated_at INTEGER NOT NULL);
CREATE INDEX feedback_project_created ON skill_feedback(project_id,created_at,id);`

const feedbackSelect = `SELECT f.*,COALESCE(t.status,'open') AS status,COALESCE(t.revision,0) AS revision,t.resolution,t.resolution_kind,t.source_proposal_id,t.resolved_release_id,t.resolved_version,t.updated_at FROM skill_feedback f LEFT JOIN feedback_triage t ON t.feedback_id=f.id`

func feedbackView(v row) row {
	v["created_at"] = requiredDate(v["created_at"])
	v["updated_at"] = date(v["updated_at"])
	return v
}

func (s *Service) feedback(r *http.Request, p row, parts []string) (any, int, error) {
	ctx, pid := r.Context(), str(p["id"])
	if len(parts) == 0 {
		if r.Method == "POST" {
			var args map[string]json.RawMessage
			if err := decode(r, &args); err != nil {
				return nil, 0, err
			}
			available, err := s.one(ctx, "SELECT p.id FROM projects p JOIN releases r ON r.id=p.active_release_id AND r.project_id=p.id WHERE p.id=? AND r.status='ready' AND NOT EXISTS(SELECT 1 FROM project_archives a WHERE a.project_id=p.id)", pid)
			if err != nil {
				return nil, 0, err
			}
			if available == nil {
				return nil, 0, apiError{409, "Feedback reporting requires an unarchived project with an active ready release"}
			}
			store := mcp.SQLStore{DB: s.db}
			snapshot, err := store.Snapshot(ctx, pid)
			if err != nil {
				return nil, 0, err
			}
			result, err := store.Feedback(ctx, snapshot, args)
			var input *mcp.InputError
			if errors.As(err, &input) {
				return nil, 0, bad(input.Message)
			}
			return result, 200, err
		}
		if r.Method != "GET" {
			return nil, 0, missing("Not found")
		}
		q := r.URL.Query()
		limit, offset := 25, 0
		for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
			if raw := q.Get(key); raw != "" {
				v, err := strconv.Atoi(raw)
				if err != nil || v < 0 || (key == "limit" && (v < 1 || v > 100)) || (key == "offset" && v > 1000000) {
					return nil, 0, bad("Invalid feedback pagination")
				}
				*target = v
			}
		}
		where, args := " WHERE f.project_id=?", []any{pid}
		if status := q.Get("status"); status != "" {
			if !member(status, "open", "acknowledged", "resolved", "dismissed") {
				return nil, 0, bad("Invalid feedback status")
			}
			where += " AND COALESCE(t.status,'open')=?"
			args = append(args, status)
		}
		if skill := q.Get("skill_id"); skill != "" {
			if len(skill) > 128 {
				return nil, 0, bad("Invalid skill_id")
			}
			where += " AND f.skill_id=?"
			args = append(args, skill)
		}
		count, err := s.one(ctx, "SELECT COUNT(*) AS total FROM skill_feedback f LEFT JOIN feedback_triage t ON t.feedback_id=f.id"+where, args...)
		if err != nil {
			return nil, 0, err
		}
		items, err := s.query(ctx, feedbackSelect+where+" ORDER BY f.created_at DESC,f.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
		if err != nil {
			return nil, 0, err
		}
		for _, item := range items {
			feedbackView(item)
		}
		return row{"feedback": items, "total": count["total"], "limit": limit, "offset": offset}, 200, nil
	}
	if len(parts) != 1 {
		return nil, 0, missing("Not found")
	}
	id, err := uuid(parts[0])
	if err != nil {
		return nil, 0, bad("Invalid feedback ID")
	}
	current, err := s.one(ctx, feedbackSelect+" WHERE f.project_id=? AND f.id=?", pid, id)
	if err != nil {
		return nil, 0, err
	}
	if current == nil {
		return nil, 0, missing("Feedback not found")
	}
	if r.Method == "GET" {
		return feedbackView(current), 200, nil
	}
	if r.Method != "PATCH" {
		return nil, 0, missing("Not found")
	}
	var body struct {
		Status           string `json:"status"`
		ExpectedRevision *int64 `json:"expected_revision"`
		Resolution       string `json:"resolution"`
		ResolutionKind   string `json:"resolution_kind"`
		ProposalID       string `json:"source_proposal_id"`
		ReleaseID        string `json:"resolved_release_id"`
		Version          string `json:"resolved_version"`
	}
	if err := decode(r, &body); err != nil {
		return nil, 0, err
	}
	if body.ExpectedRevision == nil || *body.ExpectedRevision < 0 || !member(body.Status, "open", "acknowledged", "resolved", "dismissed") {
		return nil, 0, bad("status and nonnegative expected_revision are required")
	}
	if int64(num(current["revision"])) != *body.ExpectedRevision {
		return nil, 0, apiError{409, "Feedback changed; fetch it before retrying"}
	}
	body.Resolution = strings.TrimSpace(body.Resolution)
	if utf8.RuneCountInString(body.Resolution) > 8000 || len(body.Version) > 512 {
		return nil, 0, bad("Feedback resolution is too long")
	}
	if body.ProposalID != "" {
		proposal, err := s.one(ctx, "SELECT operation_id FROM source_proposals WHERE operation_id=? AND project_id=? AND status='complete'", body.ProposalID, pid)
		if err != nil {
			return nil, 0, err
		}
		if proposal == nil {
			return nil, 0, bad("Source proposal must be completed and belong to this project")
		}
	}
	if body.Status == "resolved" {
		if body.ResolutionKind == "" {
			body.ResolutionKind = "updated"
		}
		if !member(body.ResolutionKind, "updated", "removed") {
			return nil, 0, bad("resolution_kind must be updated or removed")
		}
		if body.Resolution == "" || body.ReleaseID == "" {
			return nil, 0, bad("Resolved feedback requires resolution and resolved_release_id")
		}
		body.ReleaseID, err = uuid(body.ReleaseID)
		if err != nil {
			return nil, 0, bad("Invalid resolved release ID")
		}
		if body.ResolutionKind == "removed" {
			if body.Version != "" {
				return nil, 0, bad("Removed guidelines do not accept resolved_version")
			}
		} else if body.Version == "" || body.Version == str(current["skill_version"]) {
			return nil, 0, bad("Updated guidelines require a corrected resolved_version")
		}
	} else if body.ReleaseID != "" || body.Version != "" || body.ResolutionKind != "" {
		return nil, 0, bad("Release, version and resolution kind links require resolved status")
	}
	if body.Status == "dismissed" && body.Resolution == "" {
		return nil, 0, bad("Dismissing feedback requires a resolution explanation")
	}
	// Revision and active corrected-skill predicates are checked again in the
	// atomic write, so concurrent triage or activation cannot produce false closure.
	guard := ""
	args := []any{id, body.Status, body.Resolution, optional(body.ResolutionKind), optional(body.ProposalID), optional(body.ReleaseID), optional(body.Version), s.now().Unix(), pid, id, *body.ExpectedRevision}
	if body.Status == "resolved" {
		guard = " AND EXISTS(SELECT 1 FROM projects p JOIN releases r ON r.id=p.active_release_id WHERE p.id=f.project_id AND NOT EXISTS(SELECT 1 FROM project_archives a WHERE a.project_id=p.id) AND r.project_id=p.id AND r.id=? AND r.status='ready' AND EXISTS(SELECT 1 FROM validation_reports v WHERE v.id=(SELECT latest.id FROM validation_reports latest WHERE latest.release_id=r.id ORDER BY latest.created_at DESC,latest.id DESC LIMIT 1) AND CASE WHEN json_valid(v.report_json) THEN json_type(v.report_json,'$.is_valid') END='true')"
		args = append(args, body.ReleaseID)
		if body.ResolutionKind == "removed" {
			guard += " AND NOT EXISTS(SELECT 1 FROM compiled_skills c WHERE c.release_id=r.id AND c.skill_id=f.skill_id AND c.status='ready'))"
		} else {
			guard += " AND EXISTS(SELECT 1 FROM compiled_skills c WHERE c.release_id=r.id AND c.skill_id=f.skill_id AND c.version=? AND c.status='ready'))"
			args = append(args, body.Version)
		}
	}
	args = append(args, *body.ExpectedRevision)
	result, err := s.db.Execute(ctx, turso.Statement{SQL: `INSERT INTO feedback_triage(feedback_id,status,revision,resolution,resolution_kind,source_proposal_id,resolved_release_id,resolved_version,updated_at) SELECT ?,?,1,?,?,?,?,?,? FROM skill_feedback f WHERE f.project_id=? AND f.id=? AND COALESCE((SELECT revision FROM feedback_triage WHERE feedback_id=f.id),0)=?` + guard + ` ON CONFLICT(feedback_id) DO UPDATE SET status=excluded.status,revision=feedback_triage.revision+1,resolution=excluded.resolution,resolution_kind=excluded.resolution_kind,source_proposal_id=excluded.source_proposal_id,resolved_release_id=excluded.resolved_release_id,resolved_version=excluded.resolved_version,updated_at=excluded.updated_at WHERE feedback_triage.revision=? RETURNING revision`, Args: values(args...), WantRows: true})
	if err != nil {
		return nil, 0, err
	}
	if len(result.Rows) != 1 {
		return nil, 0, apiError{409, "Feedback or active corrected release changed; fetch current state before retrying"}
	}
	updated, err := s.one(ctx, feedbackSelect+" WHERE f.project_id=? AND f.id=?", pid, id)
	if err != nil {
		return nil, 0, err
	}
	return feedbackView(updated), 200, nil
}
