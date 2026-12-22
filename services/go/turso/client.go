// Package turso implements bounded, stateless Hrana HTTP requests.
// No transaction or session state is retained in a function instance.
package turso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const MaxStatements = 128
const MaxRequestBytes = 4 << 20
const MaxResponseBytes = 4 << 20

// Value preserves SQLite integers as decimal strings without float64 truncation.
// Types are null, integer, float, text or blob (base64 in Base64).
type Value struct {
	Type   string  `json:"type"`
	Value  any     `json:"value,omitempty"`
	Base64 *string `json:"base64,omitempty"`
}

// Hrana servers emit unpadded standard base64. Normalize response blobs so
// snapshots and publication recovery share one encoding without changing numbers.
func normalizeBlob(v *Value) error {
	if v.Type != "blob" {
		return nil
	}
	if v.Base64 == nil || strings.ContainsAny(*v.Base64, "\r\n\t ") {
		return errors.New("invalid Turso blob encoding")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(*v.Base64)
	if err != nil {
		raw, err = base64.RawStdEncoding.Strict().DecodeString(*v.Base64)
	}
	if err != nil {
		return errors.New("invalid Turso blob encoding")
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	v.Base64 = &encoded
	return nil
}

func Text(value string) Value   { return Value{Type: "text", Value: value} }
func Integer(value int64) Value { return Value{Type: "integer", Value: fmt.Sprint(value)} }
func Blob(value []byte) Value {
	encoded := base64.StdEncoding.EncodeToString(value)
	return Value{Type: "blob", Base64: &encoded}
}
func Null() Value { return Value{Type: "null"} }

type Statement struct {
	SQL      string  `json:"sql"`
	Args     []Value `json:"args,omitempty"`
	WantRows bool    `json:"want_rows"`
}
type Column struct {
	Name     *string `json:"name"`
	DeclType *string `json:"decltype"`
}
type Result struct {
	Columns          []Column  `json:"cols"`
	Rows             [][]Value `json:"rows"`
	AffectedRowCount int64     `json:"affected_row_count"`
	LastInsertRowID  *string   `json:"last_insert_rowid"`
}
type DatabaseError struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}

// Error deliberately excludes server error text, which may contain stored secrets.
func (e *DatabaseError) Error() string { return "Turso statement failed (" + e.Code + ")" }

type httpStatusError struct {
	StatusCode int
}

func (e *httpStatusError) Error() string { return fmt.Sprintf("Turso HTTP status %d", e.StatusCode) }

type Client struct {
	endpoint    string
	token       string
	http        *http.Client
	maxAttempts int
	baseBackoff time.Duration
}

const defaultMaxAttempts = 3
const defaultBaseBackoff = 50 * time.Millisecond

// New requires TLS, except for loopback HTTP used by local tests/development.
// A private client prevents redirects from moving database authorization elsewhere.
func New(rawURL, token string) (*Client, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("invalid Turso URL")
	}
	if parsed.Scheme == "libsql" {
		parsed.Scheme = "https"
	}
	local := parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1"
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") || (parsed.Scheme != "https" && !(local && parsed.Scheme == "http")) {
		return nil, errors.New("Turso URL must be an HTTPS database origin")
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("Turso auth token is required")
	}
	parsed.Path = "/v2/pipeline"
	var transport http.RoundTripper
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := base.Clone()
		cloned.IdleConnTimeout = 30 * time.Second
		transport = cloned
	}
	return &Client{
		endpoint:    parsed.String(),
		token:       token,
		http:        &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		maxAttempts: defaultMaxAttempts,
		baseBackoff: defaultBaseBackoff,
	}, nil
}

type condition struct {
	Type string     `json:"type"`
	Step *int       `json:"step,omitempty"`
	Cond *condition `json:"cond,omitempty"`
}
type step struct {
	Condition *condition `json:"condition,omitempty"`
	Statement Statement  `json:"stmt"`
}

func ok(index int) *condition { return &condition{Type: "ok", Step: &index} }

type batch struct {
	Steps []step `json:"steps"`
}
type request struct {
	Type      string     `json:"type"`
	Statement *Statement `json:"stmt,omitempty"`
	Batch     *batch     `json:"batch,omitempty"`
}
type pipeline struct {
	Requests []request `json:"requests"`
}

// Execute runs one statement and closes its stream in the same HTTP request.
func (c *Client) Execute(ctx context.Context, stmt Statement) (*Result, error) {
	op := request{Type: "batch", Batch: &batch{Steps: []step{
		{Statement: Statement{SQL: "PRAGMA foreign_keys=ON"}},
		{Condition: ok(0), Statement: stmt},
	}}}
	var out *Result
	err := c.withRetry(ctx, isReadOnlySQL(stmt.SQL), func() error {
		raw, err := c.send(ctx, op)
		if err != nil {
			return err
		}
		results, err := decodeBatch(raw, 2, 1)
		if err != nil {
			return err
		}
		out = results[1]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Batch executes all statements in one explicit transaction. Each step depends
// on its predecessor, COMMIT depends on the final statement, and ROLLBACK runs
// if COMMIT did not succeed. close also releases the stream on any error.
// SQL is application-owned; callers must not pass transaction-control SQL here.
func (c *Client) Batch(ctx context.Context, statements []Statement) ([]Result, error) {
	return c.batch(ctx, statements, false, false)
}

// SchemaBatch is restricted to explicit operator migrations which rebuild a
// referenced table. Foreign keys are checked inside the transaction before it
// can commit; ordinary application writes must use Batch with enforcement on.
func (c *Client) SchemaBatch(ctx context.Context, statements []Statement) ([]Result, error) {
	return c.batch(ctx, statements, true, false)
}

// DryRunBatch evaluates owned application commands in order and always rolls
// them back. It is used to derive canonical changes without publishing SQL state.
func (c *Client) DryRunBatch(ctx context.Context, statements []Statement) ([]Result, error) {
	return c.batch(ctx, statements, false, true)
}

func (c *Client) batch(ctx context.Context, statements []Statement, rebuild, dryRun bool) ([]Result, error) {
	if len(statements) == 0 || len(statements) > MaxStatements {
		return nil, fmt.Errorf("batch requires 1 to %d statements", MaxStatements)
	}
	foreignKeys := "PRAGMA foreign_keys=ON"
	if rebuild {
		foreignKeys = "PRAGMA foreign_keys=OFF"
	}
	steps := []step{{Statement: Statement{SQL: foreignKeys}}, {Condition: ok(0), Statement: Statement{SQL: "BEGIN IMMEDIATE"}}}
	for _, stmt := range statements {
		steps = append(steps, step{Condition: ok(len(steps) - 1), Statement: stmt})
	}
	if rebuild {
		for _, sql := range []string{
			"CREATE TEMP TABLE schema_foreign_key_guard(violations INTEGER NOT NULL CHECK(violations=0))",
			"INSERT INTO schema_foreign_key_guard SELECT COUNT(*) FROM pragma_foreign_key_check",
			"DROP TABLE schema_foreign_key_guard",
		} {
			steps = append(steps, step{Condition: ok(len(steps) - 1), Statement: Statement{SQL: sql}})
		}
	}
	commitIndex := len(steps)
	end := "COMMIT"
	if dryRun {
		end = "ROLLBACK"
	}
	steps = append(steps, step{Condition: ok(commitIndex - 1), Statement: Statement{SQL: end}})
	steps = append(steps, step{Condition: &condition{Type: "not", Cond: ok(commitIndex)}, Statement: Statement{SQL: "ROLLBACK"}})
	op := request{Type: "batch", Batch: &batch{Steps: steps}}
	var results []*Result
	err := c.withRetry(ctx, dryRun, func() error {
		raw, err := c.send(ctx, op)
		if err != nil {
			return err
		}
		decoded, err := decodeBatch(raw, len(steps), commitIndex)
		if err != nil {
			return err
		}
		results = decoded
		return nil
	})
	if err != nil {
		return nil, err
	}
	output := make([]Result, len(statements))
	for i := range output {
		output[i] = *results[i+2]
	}
	return output, nil
}

func (c *Client) withRetry(ctx context.Context, idempotent bool, run func() error) error {
	attempts := c.maxAttempts
	if attempts < 1 {
		attempts = 1
	}
	base := c.baseBackoff
	if base <= 0 {
		base = defaultBaseBackoff
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		err := run()
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt+1 >= attempts || ctx.Err() != nil || !isRetryable(err, idempotent) {
			return err
		}
		delay := base << attempt
		jitter := delay / 2
		if jitter > 0 {
			delay = jitter + rand.N(jitter+1)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

// isReadOnlySQL conservatively identifies single-statement SELECT queries that
// have no side effects and are safe to retry on transient network/502/504 errors.
func isReadOnlySQL(sql string) bool {
	trimmed := strings.TrimSpace(sql)
	trimmed = strings.TrimSuffix(trimmed, ";")
	if strings.Contains(trimmed, ";") || len(trimmed) < 7 {
		return false
	}
	if !strings.EqualFold(trimmed[:6], "SELECT") {
		return false
	}
	switch trimmed[6] {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func isBusyCode(code string) bool {
	upper := strings.ToUpper(strings.TrimSpace(code))
	return upper == "SQLITE_BUSY" || strings.HasPrefix(upper, "SQLITE_BUSY_") || upper == "SQLITE_LOCKED" || strings.HasPrefix(upper, "SQLITE_LOCKED_")
}

func isRetryable(err error, idempotent bool) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var dbErr *DatabaseError
	if errors.As(err, &dbErr) {
		// SQLite aborted or rolled back without committing; safe for both reads and writes.
		return isBusyCode(dbErr.Code)
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			return true
		case http.StatusBadGateway, http.StatusGatewayTimeout:
			return idempotent
		default:
			return false
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return idempotent
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if opErr.Op == "dial" {
			return true
		}
		return idempotent
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return idempotent
	}
	return false
}

func decodeBatch(raw json.RawMessage, count, requiredThrough int) ([]*Result, error) {
	var result struct {
		Results []*Result        `json:"step_results"`
		Errors  []*DatabaseError `json:"step_errors"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, errors.New("invalid Turso batch result")
	}
	if len(result.Results) != count || len(result.Errors) != count {
		return nil, errors.New("incomplete Turso batch result")
	}
	for i := 0; i <= requiredThrough; i++ {
		if result.Errors[i] != nil {
			return nil, result.Errors[i]
		}
		if result.Results[i] == nil {
			return nil, fmt.Errorf("Turso transaction step %d did not execute", i)
		}
	}
	for _, result := range result.Results {
		if result == nil {
			continue
		}
		for _, row := range result.Rows {
			for i := range row {
				if err := normalizeBlob(&row[i]); err != nil {
					return nil, err
				}
			}
		}
	}
	return result.Results, nil
}

func (c *Client) send(ctx context.Context, operation request) (json.RawMessage, error) {
	encoded, err := json.Marshal(pipeline{Requests: []request{operation, {Type: "close"}}})
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxRequestBytes {
		return nil, errors.New("Turso request exceeds size limit")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Turso HTTP request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{StatusCode: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxResponseBytes {
		return nil, errors.New("Turso response exceeds size limit")
	}
	var decoded struct {
		Results []struct {
			Type     string         `json:"type"`
			Error    *DatabaseError `json:"error"`
			Response struct {
				Type   string          `json:"type"`
				Result json.RawMessage `json:"result"`
			} `json:"response"`
		} `json:"results"`
	}
	if err = json.Unmarshal(body, &decoded); err != nil {
		return nil, errors.New("invalid Turso response")
	}
	if len(decoded.Results) != 2 {
		return nil, errors.New("incomplete Turso pipeline response")
	}
	for _, item := range decoded.Results {
		if item.Type == "error" && item.Error != nil {
			return nil, item.Error
		}
		if item.Type != "ok" {
			return nil, errors.New("invalid Turso pipeline result")
		}
	}
	if decoded.Results[0].Response.Type != operation.Type || decoded.Results[1].Response.Type != "close" || len(decoded.Results[0].Response.Result) == 0 || string(decoded.Results[0].Response.Result) == "null" {
		return nil, errors.New("invalid Turso operation response")
	}
	return decoded.Results[0].Response.Result, nil
}
