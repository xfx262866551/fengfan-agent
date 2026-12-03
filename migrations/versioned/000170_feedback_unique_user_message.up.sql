-- ⚠️ IRREVERSIBLE: This migration deletes duplicate feedback rows.
-- The down migration only drops the unique index; deleted rows cannot be recovered.
-- Always backup the message_feedback table before running this migration in production.
--
-- 任务156返工 P1-1：同一用户对同一消息只保留一条反馈。
--
-- 背景：任务156 的 Submit 只做 Create，同一 (tenant,user,message) 每提交一次就
-- 多一行，运营队列的 total 与 reason_counts 被重复提交放大。这里补唯一约束，
-- 并把 Submit 改成 upsert。
--
-- 注意：message_feedback 表**没有 deleted_at 列**（000146 建表时就没建，这是
-- 一张只追加的事实表），所以唯一索引不带 deleted_at 谓词。若照搬"软删过滤"
-- 的常规写法会让迁移直接失败。
--
-- 为什么要先 DELETE：历史版本每次提交都插新行，库里可能已有重复。直接建唯一
-- 索引会失败，必须先清洗。只保留最新一条：点踩原因的语义是「用户当前的判断」，
-- 以最后一次为准。

DELETE FROM message_feedback a
USING message_feedback b
WHERE a.message_id <> ''
  AND a.message_id = b.message_id
  AND a.tenant_id  = b.tenant_id
  AND a.user_id    = b.user_id
  AND (a.created_at < b.created_at
       OR (a.created_at = b.created_at AND a.id < b.id));

-- 空串 message_id 的行不纳入唯一约束：
-- 000146 建表时 message_id 默认就是 ''，历史上有空值行，
-- 若纳入约束，多条空串行会互相冲突导致迁移失败。
CREATE UNIQUE INDEX IF NOT EXISTS uq_message_feedback_user_message
    ON message_feedback (tenant_id, user_id, message_id)
    WHERE message_id <> '';
