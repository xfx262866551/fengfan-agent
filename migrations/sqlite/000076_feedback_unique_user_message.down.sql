-- 任务156返工 P1-1 回滚（SQLite 版，对应 versioned/000170.down）。
-- 不回填已删除的重复行（那是历史垃圾数据）。

DROP INDEX IF EXISTS uq_message_feedback_user_message;
