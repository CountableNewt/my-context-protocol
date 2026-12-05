package domainrecords

import (
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// migrationGuards closes the gap between reviewing the source and installing its
// first private canonical projection. Both row sets are compared inside the same
// transaction as projection, so concurrent edits cannot be overwritten after the
// remote snapshot was accepted. Unselected telemetry and private columns remain
// outside this consent-bound source comparison.
func (e Engine) migrationGuards(review Review, token string, includeTelemetry bool) []turso.Statement {
	guards := []turso.Statement{}
	for _, d := range e.definitions() {
		if d.Telemetry && !includeTelemetry {
			continue
		}
		source := []string{d.IDColumn() + " AS row_id"}
		staged := []string{"row_id"}
		compared := []string{"row_id"}
		canonicalJSON := false
		for _, field := range d.Fields {
			actual := field.Name
			expected := "json_extract(fields_json,'$." + field.Name + "')"
			actualType, expectedType := "typeof("+actual+")", "typeof("+expected+")"
			if field.Type == "decimal" {
				// SQLite's REAL affinity and the transport may represent integral
				// measurements differently. Normalize numeric values, retaining a
				// distinct type for nonnumeric cells rather than coercing them to 0.
				actualType = "CASE WHEN typeof(" + actual + ") IN ('integer','real') THEN 'real' ELSE typeof(" + actual + ") END"
				actual = "CASE WHEN typeof(" + actual + ") IN ('integer','real') THEN CAST(" + actual + " AS REAL) ELSE " + actual + " END"
				expected = "CAST(" + expected + " AS REAL)"
				expectedType = "typeof(" + expected + ")"
			}
			valueName, typeName := "v_"+field.Name, "t_"+field.Name
			source = append(source, actual+" AS "+valueName, actualType+" AS "+typeName)
			staged = append(staged, expected+" AS "+valueName, expectedType+" AS "+typeName)
			compared = append(compared, typeName)
			if field.Name == "canonical_json" {
				canonicalJSON = true
			} else {
				compared = append(compared, valueName)
			}
		}
		columns := strings.Join(compared, ",")
		left := "SELECT " + columns + " FROM migration_source"
		right := "SELECT " + columns + " FROM migration_staged"
		matches := "NOT EXISTS(" + left + " EXCEPT " + right + ") AND NOT EXISTS(" + right + " EXCEPT " + left + ")"
		if canonicalJSON {
			// The encoder removes generated instructions and normalizes JSON
			// object formatting. Compare typed trees so harmless key order and
			// whitespace do not count as edits, but all authored values do.
			actual := "SELECT fullkey,type,atom FROM json_tree(json_remove(s.v_canonical_json,'$.instructions'))"
			expected := "SELECT fullkey,type,atom FROM json_tree(p.v_canonical_json)"
			matches += " AND NOT EXISTS(SELECT 1 FROM migration_source s JOIN migration_staged p USING(row_id) WHERE EXISTS(" + actual + " EXCEPT " + expected + ") OR EXISTS(" + expected + " EXCEPT " + actual + "))"
		}
		sql := "WITH migration_source AS(SELECT " + strings.Join(source, ",") + " FROM " + d.Table + " WHERE " + d.Selector + "), migration_staged AS(SELECT " + strings.Join(staged, ",") + " FROM domain_projection_rows WHERE project_id=? AND generation=? AND table_name=?) INSERT INTO domain_projection_guards(token,valid) SELECT ?,CASE WHEN " + matches + " THEN 1 ELSE 0 END"
		guards = append(guards, statement(sql, turso.Text(review.ProjectID), turso.Text(review.ProjectID), turso.Text(review.Digest), turso.Text(d.Table), turso.Text(token+":migration:"+d.Table)))
	}
	return guards
}
