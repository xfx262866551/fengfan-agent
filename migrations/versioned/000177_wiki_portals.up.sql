-- 000177_wiki_portals.up.sql (任务179/A90: Wiki 只读知识门户)
--
-- 一个知识库最多一个门户（kb_id 唯一），对外用不可猜的 slug 定位。
-- 三档访问门控见 design D4：
--   company_auth     本公司有效成员可读
--   department_auth  本部门成员或未过期借调授权可读
--   scoped_token     持有有效令牌者（哈希比对、常量时间）
--
-- ⚠️ token_hash 只存 SHA-256 哈希，绝不存明文：明文只在签发时返回一次，
-- 之后服务端无法回显，泄露一行数据也拿不到可用令牌。
-- ⚠️ 个人知识库严禁发布门户，该约束在服务层强制（这里只落数据）。
-- ⚠️ 部门停用后门户必须立即冻结：status 由服务层按租户状态联动，
-- 本表额外保留 status 以便运营手动下线。

CREATE TABLE IF NOT EXISTS wiki_portals (
    id            VARCHAR(36) PRIMARY KEY,
    kb_id         VARCHAR(36) NOT NULL,
    tenant_id     INTEGER NOT NULL,
    slug          VARCHAR(128) NOT NULL,
    title         VARCHAR(512) NOT NULL DEFAULT '',
    description   TEXT NOT NULL DEFAULT '',
    access_mode   VARCHAR(24) NOT NULL DEFAULT 'department_auth',
    token_hash    VARCHAR(64) NOT NULL DEFAULT '',
    expires_at    TIMESTAMPTZ NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'published',
    published_by  VARCHAR(64) NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 一个知识库只有一个门户：重复发布必须走更新而不是新建第二行。
CREATE UNIQUE INDEX IF NOT EXISTS idx_wiki_portals_kb_id
    ON wiki_portals (kb_id);
-- 对外寻址：slug 全局唯一。
CREATE UNIQUE INDEX IF NOT EXISTS idx_wiki_portals_slug
    ON wiki_portals (slug);
CREATE INDEX IF NOT EXISTS idx_wiki_portals_tenant
    ON wiki_portals (tenant_id);
CREATE INDEX IF NOT EXISTS idx_wiki_portals_status
    ON wiki_portals (status);

COMMENT ON COLUMN wiki_portals.access_mode IS
  '任务179/A90: company_auth|department_auth|scoped_token';
COMMENT ON COLUMN wiki_portals.token_hash IS
  '任务179/A90: scoped_token 的 SHA-256 十六进制哈希，绝不存明文';
COMMENT ON COLUMN wiki_portals.status IS
  '任务179/A90: published|revoked；部门停用时服务层按租户状态拒绝访问';
