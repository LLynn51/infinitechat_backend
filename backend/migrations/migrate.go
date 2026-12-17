// Package migrations applies embedded, checksummed, forward-only MySQL schema
// migrations. A named database lock serializes independent application starts.
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

//go:embed *.sql
var files embed.FS

type Version struct {
	Name     string `json:"name"`
	Checksum string `json:"checksum"`
	Dirty    bool   `json:"dirty"`
}

func Apply(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var database string
	if err := conn.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&database); err != nil {
		return err
	}
	lockName := fmt.Sprintf("infinitechat:migrate:%x", sha256.Sum256([]byte(database)))[:64]
	var locked int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 30)", lockName).Scan(&locked); err != nil {
		return err
	}
	if locked != 1 {
		return fmt.Errorf("could not acquire migration lock")
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", lockName)
	_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name VARCHAR(255) NOT NULL PRIMARY KEY, checksum CHAR(64) NOT NULL,
		dirty BOOLEAN NOT NULL DEFAULT TRUE, applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	if err != nil {
		return err
	}
	entries, err := files.ReadDir(".")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		data, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		// Git/Windows newline conversion must not change a migration's identity.
		rawChecksum := fmt.Sprintf("%x", sha256.Sum256(data))
		data = []byte(strings.ReplaceAll(string(data), "\r\n", "\n"))
		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		var stored string
		var dirty bool
		err = conn.QueryRowContext(ctx, "SELECT checksum, dirty FROM schema_migrations WHERE name=?", name).Scan(&stored, &dirty)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			if stored == rawChecksum && rawChecksum != checksum {
				if _, err := conn.ExecContext(ctx, "UPDATE schema_migrations SET checksum=? WHERE name=? AND checksum=?", checksum, name, stored); err != nil {
					return err
				}
				stored = checksum
			}
			if stored != checksum {
				return fmt.Errorf("migration %s checksum mismatch; restore the applied migration", name)
			}
			if !dirty {
				continue
			}
		} else {
			if _, err = conn.ExecContext(ctx, "INSERT INTO schema_migrations(name,checksum,dirty) VALUES(?,?,TRUE)", name, checksum); err != nil {
				return err
			}
		}
		// Table creation and plain-column index creation can be safely resumed
		// after MySQL's implicit DDL commits. Other alterations remain rejected.
		for _, statement := range strings.Split(string(data), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if match := indexPattern.FindStringSubmatch(statement); match != nil {
				var columns sql.NullString
				if err := conn.QueryRowContext(ctx, "SELECT GROUP_CONCAT(column_name ORDER BY seq_in_index) FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name=? AND index_name=?", match[2], match[1]).Scan(&columns); err != nil {
					return err
				}
				expected := strings.Join(strings.Fields(match[3]), "")
				if columns.Valid {
					if columns.String != expected {
						return fmt.Errorf("migration %s: existing index definition differs", name)
					}
					continue
				}
			} else if !strings.HasPrefix(statement, "CREATE TABLE IF NOT EXISTS ") {
				return fmt.Errorf("migration %s must contain resumable table or plain-column index creation", name)
			}
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		if _, err = conn.ExecContext(ctx, "UPDATE schema_migrations SET dirty=FALSE, applied_at=CURRENT_TIMESTAMP WHERE name=?", name); err != nil {
			return err
		}
	}
	return nil
}

var indexPattern = regexp.MustCompile(`^CREATE INDEX ([a-zA-Z_][a-zA-Z0-9_]*) ON ([a-zA-Z_][a-zA-Z0-9_]*)\(([a-zA-Z0-9_,\s]+)\)$`)

func Status(ctx context.Context, db *sql.DB) ([]Version, error) {
	rows, err := db.QueryContext(ctx, "SELECT name, checksum, dirty FROM schema_migrations ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Version{}
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.Name, &v.Checksum, &v.Dirty); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
