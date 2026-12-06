package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "github.com/duckdb/duckdb-go/v2"
)

// duckdbExtensions is the list of DuckDB extensions required by WeKnora's
// data analysis tool. `spatial` is used for layer metadata (st_read_meta)
// so we can enumerate sheet names from Excel files, while `excel` provides
// the dedicated read_xlsx reader with proper type inference.
var duckdbExtensions = []string{"spatial", "excel"}

func downloadExtensions() {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("WITH_DUCKDB_EXT")), "0") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("WITH_DUCKDB_EXT")), "false") {
		return
	}
	ctx := context.Background()

	sqlDB, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		panic(err)
	}
	defer sqlDB.Close()

	if customRepo := strings.TrimSpace(os.Getenv("DUCKDB_EXTENSION_REPO")); customRepo != "" {
		escaped := strings.ReplaceAll(customRepo, "'", "''")
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("SET custom_extension_repository = '%s';", escaped)); err != nil {
			panic(fmt.Errorf("failed to set custom_extension_repository: %w", err))
		}
	}

	for _, ext := range duckdbExtensions {
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("INSTALL %s;", ext)); err != nil {
			panic(fmt.Errorf("failed to install %s extension: %w", ext, err))
		}
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("LOAD %s;", ext)); err != nil {
			panic(fmt.Errorf("failed to load %s extension: %w", ext, err))
		}
	}
}

func main() {
	downloadExtensions()
}
