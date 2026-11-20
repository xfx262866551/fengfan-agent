package service

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Tencent/WeKnora/internal/types"
)

// 任务111/A22：checkPostgresPrivileges 改造后的真实 PG 正负实测。
// 依赖环境变量提供两个演练账号（本地 docker 演练库造号命令见交付单/自查表）：
//
//	EXTERNAL_PG_RO_DSN  只读账号 DSN（SELECT-only，非超级用户）
//	EXTERNAL_PG_RW_DSN  超级用户 DSN（负对照：必须被拒）
//
// 任一缺失即 Skip——CI 无演练库时以单测覆盖语义。
func TestPostgresReadOnlyProbeAgainstRealPG(t *testing.T) {
	roDSN := os.Getenv("EXTERNAL_PG_RO_DSN")
	rwDSN := os.Getenv("EXTERNAL_PG_RW_DSN")
	if roDSN == "" || rwDSN == "" {
		t.Skip("EXTERNAL_PG_RO_DSN / EXTERNAL_PG_RW_DSN not set; real-PG probe skipped")
	}
	v := NewExternalDBReadOnlyVerifier()

	t.Run("readonly account passes", func(t *testing.T) {
		db, err := sql.Open("postgres", roDSN)
		requireNoError(t, err)
		defer db.Close()
		res, err := v.Verify(context.Background(), db, &types.ExternalDataSource{
			Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
			Database: "WeKnora", Username: "ro_probe",
		})
		requireNoError(t, err)
		if !res.ReadOnly {
			t.Fatalf("SELECT-only account must be judged read-only; reason=%s evidence=%v",
				res.Reason, res.Evidence)
		}
	})

	t.Run("superuser account is rejected", func(t *testing.T) {
		db, err := sql.Open("postgres", rwDSN)
		requireNoError(t, err)
		defer db.Close()
		res, err := v.Verify(context.Background(), db, &types.ExternalDataSource{
			Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
			Database: "WeKnora", Username: "postgres",
		})
		requireNoError(t, err)
		if res.ReadOnly {
			t.Fatalf("superuser must NOT be judged read-only; evidence=%v", res.Evidence)
		}
	})
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
