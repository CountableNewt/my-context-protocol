package turso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const emptyResult = `{"cols":[],"rows":[],"affected_row_count":0,"last_insert_rowid":null}`

func TestExecuteNormalizesHranaUnpaddedBlobs(t *testing.T) {
	for _, data := range [][]byte{{}, {0xff}, {0xff, 0xee}, {0xff, 0xee, 0xdd}, []byte("publication-plan")} {
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
			encoded := encoding.EncodeToString(data)
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, wireResult("execute", fmt.Sprintf(`{"cols":[],"rows":[[{"type":"blob","base64":%q}]],"affected_row_count":0}`, encoded)))
			})
			result, err := client.Execute(context.Background(), Statement{SQL: "SELECT payload", WantRows: true})
			if err != nil {
				t.Fatal(err)
			}
			blob := result.Rows[0][0]
			raw, err := base64.StdEncoding.Strict().DecodeString(*blob.Base64)
			if err != nil || !bytes.Equal(raw, data) || *blob.Base64 != base64.StdEncoding.EncodeToString(data) {
				t.Fatalf("blob did not retain exact bytes: %+v %v", blob, err)
			}
		}
	}
}

func TestBlobNormalizationRejectsMalformedInput(t *testing.T) {
	for _, raw := range []string{`{"type":"blob"}`, `{"type":"blob","base64":"a"}`, `{"type":"blob","base64":"_w"}`, `{"type":"blob","base64":"Zh"}`, `{"type":"blob","base64":"Zg="}`, `{"type":"blob","base64":"Zg\n"}`} {
		var value Value
		if err := json.Unmarshal([]byte(raw), &value); err == nil && normalizeBlob(&value) == nil {
			t.Fatalf("accepted malformed blob: %s", raw)
		}
	}
}

func wireResult(kind, result string) string {
	if kind == "execute" {
		kind = "batch"
		result = fmt.Sprintf(`{"step_results":[%s,%s],"step_errors":[null,null]}`, emptyResult, result)
	}
	return fmt.Sprintf(`{"results":[{"type":"ok","response":{"type":%q,"result":%s}},{"type":"ok","response":{"type":"close"}}]}`, kind, result)
}
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := New(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestExecuteBindsValuesAndClosesStream(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/pipeline" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("incorrect endpoint or authorization")
		}
		var body pipeline
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Requests) != 2 || body.Requests[1].Type != "close" {
			t.Fatal("stream not closed")
		}
		steps := body.Requests[0].Batch.Steps
		if len(steps) != 2 || steps[0].Statement.SQL != "PRAGMA foreign_keys=ON" || steps[1].Condition == nil || *steps[1].Condition.Step != 0 {
			t.Fatal("application SQL is not conditional on foreign key setup")
		}
		stmt := &steps[1].Statement
		if stmt.SQL != "SELECT ?" || stmt.Args[0].Value != "9007199254740993" {
			t.Fatal("integer precision lost")
		}
		fmt.Fprint(w, wireResult("execute", `{"cols":[{"name":"n","decltype":"INTEGER"}],"rows":[[{"type":"integer","value":"9007199254740993"}]],"affected_row_count":0}`))
	})
	result, err := client.Execute(context.Background(), Statement{SQL: "SELECT ?", Args: []Value{Integer(9007199254740993)}, WantRows: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows[0][0].Value != "9007199254740993" {
		t.Fatal("response integer precision lost")
	}
}
func TestBatchTransactionConditions(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body pipeline
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		steps := body.Requests[0].Batch.Steps
		if len(steps) != 6 || steps[0].Statement.SQL != "PRAGMA foreign_keys=ON" || steps[1].Statement.SQL != "BEGIN IMMEDIATE" || steps[4].Statement.SQL != "COMMIT" || steps[5].Statement.SQL != "ROLLBACK" {
			t.Fatal("missing transaction boundaries")
		}
		for i := 1; i <= 4; i++ {
			if steps[i].Condition.Type != "ok" || *steps[i].Condition.Step != i-1 {
				t.Fatal("statement can execute after failed predecessor")
			}
		}
		if steps[5].Condition.Type != "not" || *steps[5].Condition.Cond.Step != 4 {
			t.Fatal("rollback must depend on commit failure")
		}
		fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,%s,%s,%s,%s,null],"step_errors":[null,null,null,null,null,null]}`, emptyResult, emptyResult, emptyResult, emptyResult, emptyResult)))
	})
	results, err := client.Batch(context.Background(), []Statement{{SQL: "INSERT INTO accounts VALUES (?)", Args: []Value{Text("id")}}, {SQL: "UPDATE accounts SET name = ?", Args: []Value{Text("name")}}})
	if err != nil || len(results) != 2 {
		t.Fatalf("batch failed: %v", err)
	}
}
func TestBatchRejectsSQLErrorInsideHTTP200(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,%s,null,null,%s],"step_errors":[null,null,{"code":"SQLITE_CONSTRAINT","message":"secret token"},null,null]}`, emptyResult, emptyResult, emptyResult)))
	})
	_, err := client.Batch(context.Background(), []Statement{{SQL: "INSERT INTO x VALUES (1)"}})
	var dbErr *DatabaseError
	if !errors.As(err, &dbErr) || dbErr.Code != "SQLITE_CONSTRAINT" {
		t.Fatalf("missing SQL error: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatal("error exposes statement data")
	}
}
func TestRejectsMalformedAndOversizedResponses(t *testing.T) {
	for _, body := range []string{`{}`, `{"results":[]}`, `{"results":[{"type":"error","error":{"code":"AUTH","message":"private"}}]}`, strings.Repeat(" ", MaxResponseBytes+1), wireResult("batch", `{}`)} {
		t.Run(fmt.Sprint(len(body)), func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
			if _, err := client.Execute(context.Background(), Statement{SQL: "SELECT 1"}); err == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}
}
func TestRequestLimitsAndCancellation(t *testing.T) {
	calls := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, wireResult("execute", emptyResult))
	})
	if _, err := client.Batch(context.Background(), nil); err == nil {
		t.Fatal("empty batch accepted")
	}
	if _, err := client.Batch(context.Background(), make([]Statement, MaxStatements+1)); err == nil {
		t.Fatal("oversized batch accepted")
	}
	if _, err := client.Execute(context.Background(), Statement{SQL: strings.Repeat("x", MaxRequestBytes+1)}); err == nil {
		t.Fatal("oversized SQL accepted")
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := client.Execute(ctx, Statement{SQL: "SELECT 1"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("context deadline lost: %v", err)
	}
	if calls != 0 {
		t.Fatal("invalid requests reached database")
	}
}
func TestDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed database redirect") }))
	defer target.Close()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if _, err := client.Execute(context.Background(), Statement{SQL: "SELECT 1"}); err == nil {
		t.Fatal("redirect accepted")
	}
}
func TestDatabaseURLValidation(t *testing.T) {
	for _, raw := range []string{"http://db.example.com", "https://user:pass@db.example.com", "https://db.example.com/path", "https://db.example.com?token=x", "ftp://db.example.com", ""} {
		if _, err := New(raw, "secret"); err == nil {
			t.Errorf("accepted URL %q", raw)
		}
	}
	c, err := New("libsql://database.example.com", "secret")
	if err != nil || c.endpoint != "https://database.example.com/v2/pipeline" {
		t.Fatalf("libsql conversion: %v", err)
	}
	if _, err = New("https://database.example.com", ""); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestEmptyBlobAndTextAreNotNull(t *testing.T) {
	for _, tc := range []struct {
		value    Value
		expected string
	}{{Blob(nil), `{"type":"blob","base64":""}`}, {Text(""), `{"type":"text","value":""}`}, {Null(), `{"type":"null"}`}} {
		actual, err := json.Marshal(tc.value)
		if err != nil || string(actual) != tc.expected {
			t.Fatalf("value encoded as %s, expected %s (%v)", actual, tc.expected, err)
		}
	}
}

func newFastRetryClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	client := newTestClient(t, handler)
	client.baseBackoff = time.Millisecond
	return client
}

func TestRetriesSQLiteBusyAndLockedForReadsAndWrites(t *testing.T) {
	for _, code := range []string{"SQLITE_BUSY", "SQLITE_BUSY_SNAPSHOT", "SQLITE_LOCKED"} {
		t.Run(code, func(t *testing.T) {
			calls := 0
			client := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls < 3 {
					fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,null],"step_errors":[null,{"code":%q,"message":"secret lock detail"}]}`, emptyResult, code)))
					return
				}
				fmt.Fprint(w, wireResult("execute", emptyResult))
			})
			if _, err := client.Execute(context.Background(), Statement{SQL: "UPDATE api_keys SET last_used_at=1"}); err != nil || calls != 3 {
				t.Fatalf("write Execute did not recover from %s: calls=%d err=%v", code, calls, err)
			}
			calls = 0
			batchClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,null,null,null,%s],"step_errors":[null,{"code":%q,"message":"secret"},null,null,null]}`, emptyResult, emptyResult, code)))
					return
				}
				fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,%s,%s,%s,null],"step_errors":[null,null,null,null,null]}`, emptyResult, emptyResult, emptyResult, emptyResult)))
			})
			if _, err := batchClient.Batch(context.Background(), []Statement{{SQL: "INSERT INTO x VALUES (1)"}}); err != nil || calls != 2 {
				t.Fatalf("Batch did not recover from %s: calls=%d err=%v", code, calls, err)
			}
		})
	}
	calls := 0
	client := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,null],"step_errors":[null,{"code":"SQLITE_CONSTRAINT","message":"secret value"}]}`, emptyResult)))
	})
	_, err := client.Execute(context.Background(), Statement{SQL: "INSERT INTO x VALUES (1)"})
	if err == nil || calls != 1 || strings.Contains(err.Error(), "secret") {
		t.Fatalf("non-busy SQL error retried or leaked detail: calls=%d err=%v", calls, err)
	}
}

func TestRetriesHTTPStatusRespectingIdempotency(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		calls := 0
		client := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == 1 {
				http.Error(w, "transient overload secret", status)
				return
			}
			fmt.Fprint(w, wireResult("execute", emptyResult))
		})
		if _, err := client.Execute(context.Background(), Statement{SQL: "UPDATE api_keys SET last_used_at=1"}); err != nil || calls != 2 {
			t.Fatalf("HTTP %d write was not retried: calls=%d err=%v", status, calls, err)
		}
	}
	for _, status := range []int{http.StatusBadGateway, http.StatusGatewayTimeout} {
		readCalls := 0
		readClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
			readCalls++
			if readCalls == 1 {
				http.Error(w, "gateway hiccup", status)
				return
			}
			fmt.Fprint(w, wireResult("execute", emptyResult))
		})
		if _, err := readClient.Execute(context.Background(), Statement{SQL: "SELECT 1", WantRows: true}); err != nil || readCalls != 2 {
			t.Fatalf("HTTP %d read was not retried: calls=%d err=%v", status, readCalls, err)
		}
		writeCalls := 0
		writeClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
			writeCalls++
			http.Error(w, "secret gateway body", status)
		})
		_, err := writeClient.Execute(context.Background(), Statement{SQL: "INSERT INTO mcp_rate_limits VALUES (1)"})
		if err == nil || writeCalls != 1 || err.Error() != fmt.Sprintf("Turso HTTP status %d", status) {
			t.Fatalf("HTTP %d write must not retry or leak body: calls=%d err=%v", status, writeCalls, err)
		}
		dryRunCalls := 0
		dryRunClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
			dryRunCalls++
			if dryRunCalls == 1 {
				http.Error(w, "gateway hiccup", status)
				return
			}
			fmt.Fprint(w, wireResult("batch", fmt.Sprintf(`{"step_results":[%s,%s,%s,%s,null],"step_errors":[null,null,null,null,null]}`, emptyResult, emptyResult, emptyResult, emptyResult)))
		})
		if _, err := dryRunClient.DryRunBatch(context.Background(), []Statement{{SQL: "UPDATE x SET y=1"}}); err != nil || dryRunCalls != 2 {
			t.Fatalf("HTTP %d dry run was not retried: calls=%d err=%v", status, dryRunCalls, err)
		}
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusInternalServerError} {
		calls := 0
		client := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			http.Error(w, "secret error", status)
		})
		_, err := client.Execute(context.Background(), Statement{SQL: "SELECT 1", WantRows: true})
		if err == nil || calls != 1 || err.Error() != fmt.Sprintf("Turso HTTP status %d", status) {
			t.Fatalf("HTTP %d must not retry: calls=%d err=%v", status, calls, err)
		}
	}
}

func TestRetriesTransientEOFOnlyForReadOnlyQueries(t *testing.T) {
	var readCalls atomic.Int32
	readClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if readCalls.Add(1) == 1 {
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
					return
				}
			}
		}
		fmt.Fprint(w, wireResult("execute", emptyResult))
	})
	if _, err := readClient.Execute(context.Background(), Statement{SQL: "SELECT 1", WantRows: true}); err != nil || readCalls.Load() != 2 {
		t.Fatalf("read query did not recover from abrupt EOF: calls=%d err=%v", readCalls.Load(), err)
	}
	var writeCalls atomic.Int32
	writeClient := newFastRetryClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeCalls.Add(1)
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
				return
			}
		}
	})
	if _, err := writeClient.Execute(context.Background(), Statement{SQL: "INSERT INTO private_request_logs VALUES (1)"}); err == nil || writeCalls.Load() != 1 {
		t.Fatalf("write query retried after abrupt EOF: calls=%d err=%v", writeCalls.Load(), err)
	}
}

func TestRetryStopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var calls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		cancel()
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	client.baseBackoff = 5 * time.Second
	start := time.Now()
	_, err := client.Execute(ctx, Statement{SQL: "SELECT 1", WantRows: true})
	if !errors.Is(err, context.Canceled) && err == nil {
		t.Fatalf("expected error on canceled context, got %v", err)
	}
	if calls.Load() != 1 || time.Since(start) > time.Second {
		t.Fatalf("retry did not stop promptly on cancel: calls=%d elapsed=%v err=%v", calls.Load(), time.Since(start), err)
	}
}
