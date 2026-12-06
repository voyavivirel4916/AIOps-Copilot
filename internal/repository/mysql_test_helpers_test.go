package repository

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func openIncidentTestDB(t *testing.T) *sql.DB {
	t.Helper()
	password, ok := os.LookupEnv("AIOPS_TEST_MYSQL_PASSWORD")
	if !ok {
		t.Skip("set AIOPS_TEST_MYSQL_PASSWORD to run isolated MySQL tests")
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd = "root", password
	cfg.Net, cfg.Addr = "tcp", "127.0.0.1:3306"
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 5*time.Second, 5*time.Second
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	// Only a newly created, randomly named test database is eligible for cleanup.
	name := "aiops_test_" + hex.EncodeToString(token[:])
	if _, err := admin.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + name); err != nil {
			t.Errorf("cleanup test database %s: %v", name, err)
		}
	})
	cfg.DBName = name
	cfg.MultiStatements = true
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, file := range []string{"001_core.up.sql", "002_diagnosis_log.up.sql", "seed.sql"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		script := strings.TrimPrefix(string(data), "\ufeff")
		script = strings.ReplaceAll(script, "aiops_copilot", name)
		if _, err := db.Exec(script); err != nil {
			t.Fatalf("initialize %s: %v", file, err)
		}
	}
	var actual string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&actual); err != nil || actual != name {
		t.Fatalf("database selection: actual=%q expected=%q error=%v", actual, name, err)
	}
	t.Logf("isolated database: %s", actual)
	return db
}
