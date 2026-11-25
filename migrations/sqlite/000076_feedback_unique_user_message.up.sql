-- 任务156返工 P1-1（SQLite 版，对应 versioned/000170）：同一用户对同一消息只留一条。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (75 → 76)。
--
-- SQLite 不支持 DELETE ... USING，用保留最大 rowid 的子查询实现同样的清洗：
-- 每组 (tenant_id, user_id, message_id) 只留最后插入的那一行。
--
-- message_feedback 表没有 deleted_at 列，唯一索引因此不带该谓词。

DELETE FROM message_feedback
WHERE message_id <> ''
  AND rowid NOT IN (
      SELECT MAX(rowid) FROM message_feedback
      WHERE message_id <> ''
      GROUP BY tenant_id, user_id, message_id
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_message_feedback_user_message
    ON message_feedback (tenant_id, user_id, message_id)
    WHERE message_id <> '';
