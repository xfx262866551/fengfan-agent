## 变更说明 / Summary

<!-- 请简述本次 PR 解决的问题、核心设计及关联的 Issue（如 Fixes #123） -->

## 变更类型 / Type of Change

- [ ] Bug fix（修复缺陷）
- [ ] New feature（新增功能）
- [ ] Refactor / Performance（重构或性能优化）
- [ ] Docs / CI / Chore（文档、构建或运维改进）

## 验证清单 / Verification Checklist

- [ ] 已本地运行 `python scripts/verify-enterprise.py --fast --skip-go`（或完整门禁）并通过
- [ ] 涉及数据库表结构变更时，已成对更新 `migrations/versioned/` 与 `migrations/sqlite/`
- [ ] 已补充或更新对应的单元测试 / 安全负向测试
- [ ] 已确认无真实密钥、内网 IP、本机路径等敏感信息混入提交
