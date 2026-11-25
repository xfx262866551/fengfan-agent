-- 任务156返工 P1-1 回滚：移除「同用户同消息唯一」约束。
--
-- 不回填已删除的重复行：删掉的是历史重复提交产生的垃圾数据，没有恢复价值。
-- 回滚后 Submit 的 upsert 分支仍会先查后写，所以即便约束没了也不会立刻产生
-- 重复行；只是并发下的最终防线不在了。

DROP INDEX IF EXISTS uq_message_feedback_user_message;
