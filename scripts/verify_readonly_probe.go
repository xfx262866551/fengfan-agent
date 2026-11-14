//go:build ignore

// 阶段3 任务33/A21 现场验证：只读账号必须通过、读写账号必须被拒。
//
// 用法: go run scripts/verify_readonly_probe.go <host> <port> <db> <user> <password>
//
// 安全约束：只允许连接本机回环地址（演练环境）。
// 该程序不读写任何业务数据——只做权限探测与一个会话级临时表。
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
)

func main() {
	if len(os.Args) != 6 {
		fmt.Fprintln(os.Stderr, "usage: verify_readonly_probe <host> <port> <db> <user> <password>")
		os.Exit(2)
	}
	host := os.Args[1]
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		fmt.Fprintln(os.Stderr, "refusing non-loopback host (drill tool only):", host)
		os.Exit(2)
	}
	port, err := strconv.Atoi(os.Args[2])
	if err != nil {
		panic(err)
	}
	ds := &types.ExternalDataSource{
		Driver: types.ExternalDBPostgres, Host: host, Port: port,
		Database: os.Args[3], Username: os.Args[4],
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	conn := service.NewExternalDBConnector()
	db, err := conn.Open(ctx, ds, os.Args[5])
	if err != nil {
		fmt.Printf("OPEN FAILED: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	fmt.Println("connection: OK")

	res, err := service.NewExternalDBReadOnlyVerifier().Verify(ctx, db, ds)
	if err != nil {
		fmt.Printf("VERIFY ERROR: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("read_only=%v\n", res.ReadOnly)
	if res.Reason != "" {
		fmt.Printf("reason=%s\n", res.Reason)
	}
	for _, e := range res.Evidence {
		fmt.Println("  evidence:", e)
	}
	if !res.ReadOnly {
		os.Exit(3) // 非零：本程序用于断言"应被拒"
	}
}
