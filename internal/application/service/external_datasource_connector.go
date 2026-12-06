package service

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/go-sql-driver/mysql"
	// postgres 驱动。这里显式 import 而不是 blank-import：任务111/A22 起建连
	// 要经 pq.NewConnector + 自定义 Dialer 注入 SSRF 安全拨号器（sql.Open("postgres")
	// 的默认拨号会完全绕过 SSRF 检查），blank-import 拿不到 Connector 类型。
	"github.com/lib/pq"
	// sqlserver 驱动（任务139/A21,A22）：显式 import 以使用 mssql.NewConnector
	// 并注入实现 HostDialer 的 SSRF 安全拨号器，严禁裸 sql.Open("sqlserver") 绕过 SSRF。
	mssql "github.com/microsoft/go-mssqldb"
)

// 外部数据源连接管理（阶段3 任务32/A22）。
//
// 安全要点：
//   - SSRF：所有 TCP 拨号走 utils.SSRFSafeDialContext，与上游对外请求同一套
//     内网/保留段/受限端口判定。数据源配置是管理员填的，但"管理员填了内网地址"
//     正是 SSRF 的典型形态（误配或被社工），不能因为"是管理员"就免检。
//   - 连接池：每个数据源 MaxOpenConns=2。客户 OA 是生产库，一个数据源
//     开几十个连接会直接把它拖慢。
//   - 密码只在构造 DSN 的那一刻以明文出现在内存，不进日志、不进错误消息。

// ExternalDBConnectError 区分"连不上"与"配置错误"，便于前端给出可操作提示。
var ErrExternalDBConnect = errors.New("external datasource: connection failed")

// ExternalDBConnector 建立一个外部数据源连接（返回 *sql.DB，调用方负责 Close）。
type ExternalDBConnector interface {
	Open(ctx context.Context, ds *types.ExternalDataSource, password string) (*sql.DB, error)
}

// maxConnsPerExternalDS 每个外部数据源的连接上限。
// 2 = 允许一个查询 + 一个探测并发，同时不给客户生产库造成压力。
const maxConnsPerExternalDS = 2

// NewExternalDBConnector constructs the connector.
func NewExternalDBConnector() ExternalDBConnector {
	return &externalDBConnector{}
}

type externalDBConnector struct{}

// Open 按驱动构造连接。
// password 由调用方解密后传入：连接器不碰密文，也不持有解密职责。
func (c *externalDBConnector) Open(
	ctx context.Context, ds *types.ExternalDataSource, password string,
) (*sql.DB, error) {
	if ds == nil {
		return nil, fmt.Errorf("%w: nil datasource", ErrExternalDBConnect)
	}
	if !ds.Driver.Valid() {
		return nil, fmt.Errorf("%w: unsupported driver %q", ErrExternalDBConnect, ds.Driver)
	}
	if err := validateExternalDBTarget(ds); err != nil {
		return nil, err
	}

	var (
		db  *sql.DB
		err error
	)
	switch ds.Driver {
	case types.ExternalDBMySQL:
		db, err = openMySQL(ds, password)
	case types.ExternalDBPostgres:
		db, err = openPostgres(ds, password)
	case types.ExternalDBSQLServer:
		db, err = openSQLServer(ds, password)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrExternalDBConnect, sanitizeConnErr(err, password))
	}
	db.SetMaxOpenConns(maxConnsPerExternalDS)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(10 * time.Minute)

	// Ping 也要带超时：连不上的库不该让请求挂 30 秒。
	pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %v", ErrExternalDBConnect, sanitizeConnErr(err, password))
	}
	return db, nil
}

// validateExternalDBTarget 做静态目标校验：地址形式合法、端口在合法范围。
// 真正的内网/受限端口判定交给拨号器（SSRFSafeDialContext），那里有完整的
// CIDR 与端口表；这里只挡明显错误的输入，避免把垃圾送到拨号器。
func validateExternalDBTarget(ds *types.ExternalDataSource) error {
	if strings.TrimSpace(ds.Host) == "" {
		return fmt.Errorf("%w: host is required", ErrExternalDBConnect)
	}
	if ds.Port <= 0 || ds.Port > 65535 {
		return fmt.Errorf("%w: port %d out of range", ErrExternalDBConnect, ds.Port)
	}
	// host 里不允许出现 scheme/路径/空格——否则拼进 DSN 会产生歧义
	//（例如 host="evil.com/x?y=" 之类）。
	if strings.ContainsAny(ds.Host, "/\\ ?#@") {
		return fmt.Errorf("%w: host contains invalid characters", ErrExternalDBConnect)
	}
	return nil
}

// mysqlSSRFNetworkOnce 保证拨号器只注册一次（包内 driver 全局状态）。
var mysqlSSRFNetworkOnce sync.Once

// mysqlDialNetwork 返回应使用的 mysql 网络名。
// 每次都走 SSRF 安全拨号器；若注册失败则拒绝连接（fail-closed）。
func mysqlDialNetwork() string {
	mysqlSSRFNetworkOnce.Do(func() {
		utils.RegisterMySQLSSRFDialer()
	})
	return utils.MySQLSSRFNetwork
}

var mysqlTLSRegMu sync.Mutex
var mysqlTLSRegKeys = map[string]bool{}

func registerMySQLTLSForHost(host string) (string, error) {
	cleanHost := strings.TrimSpace(host)
	sum := sha256.Sum256([]byte(cleanHost))
	name := "fengfan_tls_" + hex.EncodeToString(sum[:8])
	mysqlTLSRegMu.Lock()
	defer mysqlTLSRegMu.Unlock()
	if mysqlTLSRegKeys[name] {
		return name, nil
	}
	if err := mysql.RegisterTLSConfig(name, &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: cleanHost,
	}); err != nil {
		return "", err
	}
	mysqlTLSRegKeys[name] = true
	return name, nil
}

func openMySQL(ds *types.ExternalDataSource, password string) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = ds.Username
	cfg.Passwd = password
	cfg.Net = mysqlDialNetwork()
	cfg.Addr = net.JoinHostPort(ds.Host, strconv.Itoa(ds.Port))
	cfg.DBName = ds.Database
	cfg.Timeout = 8 * time.Second
	cfg.ReadTimeout = 20 * time.Second
	cfg.WriteTimeout = 20 * time.Second
	cfg.AllowNativePasswords = true
	cfg.ParseTime = true
	switch strings.ToLower(strings.TrimSpace(ds.TLSMode)) {
	case "", "disable", "false":
	case "skip-verify":
		cfg.TLSConfig = "skip-verify"
	case "preferred":
		cfg.TLSConfig = "preferred"
	case "true", "require", "verify-ca", "verify-full":
		tlsName, err := registerMySQLTLSForHost(ds.Host)
		if err != nil {
			return nil, fmt.Errorf("%w: register mysql tls: %v", ErrExternalDBConnect, err)
		}
		cfg.TLSConfig = tlsName
	default:
		tlsName, err := registerMySQLTLSForHost(ds.Host)
		if err != nil {
			return nil, fmt.Errorf("%w: register mysql tls: %v", ErrExternalDBConnect, err)
		}
		cfg.TLSConfig = tlsName
	}
	return sql.Open("mysql", cfg.FormatDSN())
}

// ssrfPQDialer 把 lib/pq 的建连拨号收进 SSRF 安全拨号器（任务111/A22）。
// lib/pq 默认用 net.Dial，完全绕过 SSRF 检查——管理员把数据源配成云元数据
// 地址或内网地址时会被直接放行。经 Connector.Dialer 注入后，每次建连都过
// utils.SSRFSafeDialContext 的内网 CIDR / 云元数据 / 受限端口检查；pq 内部
// 优先识别 DialerContext 接口，Dial/DialTimeout 仅为满足接口签名保留。
type ssrfPQDialer struct{}

func (ssrfPQDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return utils.SSRFSafeDialContext(ctx, network, address)
}

func (ssrfPQDialer) Dial(network, address string) (net.Conn, error) {
	return utils.SSRFSafeDialContext(context.Background(), network, address)
}

func (ssrfPQDialer) DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return utils.SSRFSafeDialContext(ctx, network, address)
}

func openPostgres(ds *types.ExternalDataSource, password string) (*sql.DB, error) {
	// lib/pq 的 DSN 用 URL 形式，必须正确转义密码里的特殊字符。
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(ds.Username, password),
		Host:   net.JoinHostPort(ds.Host, strconv.Itoa(ds.Port)),
		Path:   "/" + ds.Database,
	}
	q := url.Values{}
	q.Set("connect_timeout", "8")
	q.Set("statement_timeout", "15000") // ms：库侧兜底，防慢查询拖住连接
	switch strings.TrimSpace(ds.TLSMode) {
	case "", "disable":
		q.Set("sslmode", "disable")
	case "require", "verify-ca", "verify-full":
		q.Set("sslmode", strings.TrimSpace(ds.TLSMode))
	default:
		q.Set("sslmode", "require")
	}
	u.RawQuery = q.Encode()
	// 任务111/A22：不用 sql.Open（默认 net.Dial 绕过 SSRF），改经 Connector
	// 注入 SSRF 安全拨号器——每一条新建连接（含连接池补连）都会被检查。
	connector, err := pq.NewConnector(u.String())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid postgres DSN: %v", ErrExternalDBConnect, err)
	}
	connector.Dialer(ssrfPQDialer{})
	return sql.OpenDB(connector), nil
}

// ssrfMSSQLDialer 把 go-mssqldb 的建连拨号收进 SSRF 安全拨号器（任务139/A22）。
// 同时实现 mssql.HostDialer（提供 HostName()），使 go-mssqldb 不在驱动层提前调
// net.LookupIP，而是直接把 host:port 交给 utils.SSRFSafeDialContext 统一做
// 域名白名单、内网 CIDR、云元数据地址与受限端口检查。
type ssrfMSSQLDialer struct {
	host string
}

func (d ssrfMSSQLDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return utils.SSRFSafeDialContext(ctx, network, address)
}

func (d ssrfMSSQLDialer) HostName() string {
	return d.host
}

func openSQLServer(ds *types.ExternalDataSource, password string) (*sql.DB, error) {
	u := &url.URL{
		Scheme: "sqlserver",
		User:   url.UserPassword(ds.Username, password),
		Host:   net.JoinHostPort(ds.Host, strconv.Itoa(ds.Port)),
	}
	q := url.Values{}
	if strings.TrimSpace(ds.Database) != "" {
		q.Set("database", ds.Database)
	}
	q.Set("connection timeout", "8")
	q.Set("dial timeout", "8")
	q.Set("app name", "FengfanReadOnlyConnector")
	q.Set("ApplicationIntent", "ReadOnly")
	switch strings.ToLower(strings.TrimSpace(ds.TLSMode)) {
	case "", "disable":
		q.Set("encrypt", "disable")
	case "skip-verify":
		q.Set("encrypt", "true")
		q.Set("TrustServerCertificate", "true")
	case "require", "verify-ca", "verify-full":
		q.Set("encrypt", "true")
		q.Set("TrustServerCertificate", "false")
	default:
		q.Set("encrypt", "true")
		q.Set("TrustServerCertificate", "false")
	}
	u.RawQuery = q.Encode()

	connector, err := mssql.NewConnector(u.String())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid sqlserver DSN: %v", ErrExternalDBConnect, err)
	}
	connector.Dialer = ssrfMSSQLDialer{host: ds.Host}
	return sql.OpenDB(connector), nil
}

// sanitizeConnErr 从驱动错误里抹掉密码。
// lib/pq 与 mysql 的某些错误会回显 DSN；不抹掉就会把密码写进日志与 API 响应。
func sanitizeConnErr(err error, password string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if password != "" && strings.Contains(msg, password) {
		msg = strings.ReplaceAll(msg, password, "***")
	}
	return errors.New(msg)
}
