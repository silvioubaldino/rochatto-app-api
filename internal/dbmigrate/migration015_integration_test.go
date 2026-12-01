package dbmigrate

import (
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Migração 015 (AYD-012 §2.5): colunas da prévia e confirmação em mcp_tool_calls; linhas antigas ficam com nulo.
func TestIntegration_Migration015EditConfirmation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL não definida")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	dbName := fmt.Sprintf("mig015_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + dbName); err != nil {
		t.Skipf("sem permissão para criar banco descartável: %v", err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS " + dbName + " WITH (FORCE)")

	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = dbName
	connStr := stdlib.RegisterConnConfig(cfg)
	defer stdlib.UnregisterConnConfig(connStr)
	m, err := New(connStr)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.M.Migrate(14); err != nil {
		t.Fatalf("migrate 14: %v", err)
	}
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%v: %v", q, err)
		}
	}
	// Linha de auditoria anterior à 015.
	old := "11111111-1111-1111-1111-111111111111"
	exec(`INSERT INTO mcp_tool_calls(call_id, tool, arguments_hash, outcome) VALUES ($1, 'update_sale', 'h', 'OK')`, old)

	if err := m.M.Migrate(15); err != nil {
		t.Fatalf("migrate 15: %v", err)
	}
	var phase, stateHash, confirmed sql.NullString
	if err := db.QueryRow(`SELECT phase, state_hash, confirmed_by_call_id::text FROM mcp_tool_calls WHERE call_id = $1`, old).
		Scan(&phase, &stateHash, &confirmed); err != nil {
		t.Fatal(err)
	}
	if phase.Valid || stateHash.Valid || confirmed.Valid {
		t.Errorf("linha antiga deve ficar com nulo: %v %v %v", phase, stateHash, confirmed)
	}
	exec(`INSERT INTO mcp_tool_calls(call_id, tool, arguments_hash, outcome, phase, state_hash)
		VALUES ('22222222-2222-2222-2222-222222222222', 'update_sale', 'h', 'OK', 'PREVIEW', 's')`)
	if _, err := db.Exec(`INSERT INTO mcp_tool_calls(call_id, tool, arguments_hash, outcome, phase)
		VALUES ('33333333-3333-3333-3333-333333333333', 'update_sale', 'h', 'OK', 'OTHER')`); err == nil {
		t.Error("phase fora de PREVIEW/APPLY deveria ser recusada")
	}

	if err := m.M.Migrate(14); err != nil {
		t.Fatalf("down para 14: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'mcp_tool_calls'
		AND column_name IN ('phase', 'state_hash', 'confirmed_by_call_id')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("down deveria remover as colunas (restam %d, err %v)", n, err)
	}
}
