package snapshotimport

import (
	"errors"
	"regexp"
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/appschema"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
)

const ownedRegistryDDL = "CREATE TABLE go_schema_migrations(version TEXT PRIMARY KEY,checksum TEXT NOT NULL,applied_at REAL NOT NULL)"

var addColumnPattern = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+("[^"]+"|[a-zA-Z_][a-zA-Z_0-9]*)\s+ADD\s+COLUMN\s+("[^"]+"|[a-zA-Z_][a-zA-Z_0-9]*)\s+(.+)$`)
var embeddedTableConstraintPattern = regexp.MustCompile(`(?i),\s*(PRIMARY\s+KEY|UNIQUE\s*\(|CHECK\s*\(|CONSTRAINT\s|FOREIGN\s+KEY)`)
var ifNotExistsPattern = regexp.MustCompile(`(?i)\bIF\s+NOT\s+EXISTS\s+`)

func normalizedCreate(sql string) string {
	return normalized(ifNotExistsPattern.ReplaceAllString(sql, ""))
}

func additiveMigrations() []migrations.Migration { return appschema.Registry() }

// Only shipped schema objects can accompany a staged import. In particular,
// unknown triggers must never execute as a side effect of resumed inserts.
func ownedSchema() (map[string]string, error) {
	current, _, err := ownedSchemaDefinitions()
	return current, err
}

// Historical entries are exact definitions at completed shipped migration
// boundaries. They keep older backups usable without accepting arbitrary drift.
func ownedSchemaDefinitions() (map[string]string, map[string][]string, error) {
	expected, _, e := baseline()
	if e != nil {
		return nil, nil, e
	}
	history := map[string][]string{}
	remember := func() {
		for name, ddl := range expected {
			found := false
			for _, prior := range history[name] {
				found = found || prior == ddl
			}
			if !found {
				history[name] = append(history[name], ddl)
			}
		}
	}
	remember()
	scripts := []string{ownedRegistryDDL, runDDL, progressDDL}
	for _, addition := range additiveMigrations() {
		if addition.Version == migrations.AccountIdentityVersion {
			continue
		}
		scripts = append(scripts, addition.SQL)
	}
	for _, script := range scripts {
		statements, e := migrations.SplitSQL(script)
		if e != nil {
			return nil, nil, e
		}
		for _, sql := range statements {
			parts := createPattern.FindStringSubmatch(sql)
			if len(parts) != 3 {
				if err := applyOwnedAddColumn(expected, sql); err != nil {
					return nil, nil, err
				}
				continue
			}
			name := strings.Trim(parts[2], `"`)
			ddl := normalizedCreate(sql)
			if prior, exists := expected[name]; exists && normalizedCreate(prior) != ddl {
				return nil, nil, errors.New("conflicting owned schema definition")
			}
			expected[name] = ddl
		}
		remember()
	}
	return expected, history, nil
}

// Only ADD COLUMN in the reviewed registry is interpreted. Inputs from a
// snapshot are compared to the resulting DDL; they never authorize ALTER.
func applyOwnedAddColumn(expected map[string]string, sql string) error {
	parts := addColumnPattern.FindStringSubmatch(sql)
	if len(parts) != 4 {
		return errors.New("unsupported owned schema definition")
	}
	name, column := strings.Trim(parts[1], `"`), strings.Trim(parts[2], `"`)
	prior, ok := expected[name]
	definition := createPattern.FindStringSubmatch(prior)
	if !ok || len(definition) != 3 || !strings.EqualFold(definition[1], "TABLE") || embeddedTableConstraintPattern.MatchString(prior) {
		return errors.New("unsupported owned column addition")
	}
	columns, err := columnsOf(prior)
	if err != nil {
		return err
	}
	for _, existing := range columns {
		if existing == column {
			return errors.New("duplicate owned column addition")
		}
	}
	end := strings.LastIndexByte(prior, ')')
	if end < 0 || strings.TrimSpace(prior[end+1:]) != "" {
		return errors.New("unsupported owned column addition")
	}
	updated := prior[:end] + ", " + parts[2] + " " + parts[3] + prior[end:]
	added, err := columnsOf(updated)
	if err != nil || len(added) != len(columns)+1 || added[len(added)-1] != column {
		return errors.New("invalid owned column addition")
	}
	expected[name] = normalizedCreate(updated)
	return nil
}
