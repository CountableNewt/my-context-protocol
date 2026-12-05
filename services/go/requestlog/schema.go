// Package requestlog defines private operational MCP request storage. These
// raw diagnostic messages remain operational. With explicit private Space
// history consent, an allowlist of request metadata is also canonical.
package requestlog

const MigrationSQL = `
CREATE TABLE private_request_logs(id UUID PRIMARY KEY,project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE ON UPDATE NO ACTION,release_id UUID REFERENCES releases(id) ON DELETE SET NULL ON UPDATE NO ACTION,timestamp REAL,client_id TEXT,method TEXT NOT NULL,latency_ms INTEGER,status TEXT NOT NULL,error_code TEXT,error_message TEXT,mcp_capability_kind TEXT,mcp_capability_key TEXT);
CREATE INDEX idx_private_request_logs_project_ts ON private_request_logs(project_id,timestamp DESC);
CREATE INDEX idx_private_request_logs_time ON private_request_logs(timestamp,id);
`

// Relation is an internal SQL relation for authenticated operational views. Old
// public/legacy history stays readable without copying it into private storage
// or changing the owner-controlled publication registry.
const Relation = `(SELECT id,project_id,release_id,timestamp,client_id,method,latency_ms,status,error_code,error_message,mcp_capability_kind,mcp_capability_key FROM request_logs UNION ALL SELECT id,project_id,release_id,timestamp,client_id,method,latency_ms,status,error_code,error_message,mcp_capability_kind,mcp_capability_key FROM private_request_logs)`
