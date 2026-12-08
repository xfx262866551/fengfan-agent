# 风帆企业智能助手平台 — 企业架构与运维文档

本目录维护风帆企业智能助手平台（Fengfan Enterprise Agent Platform）的**架构说明、接口与数据模型、生产部署 Runbook 与评测基准数据集**。

通用使用、部署与功能操作手册见 [`website-docs/`](../../website-docs/README.md)。

## 文档索引

| 文档 | 说明 |
| :--- | :--- |
| [产品全景图.md](产品全景图.md) | 产品定位、用户角色、三级知识库模型与核心能力全景 |
| [api-contract.md](api-contract.md) | 企业级管理与业务接口契约说明 |
| [data-model.md](data-model.md) | 多租户组织架构、知识库授权、工作流与治理数据模型 |
| [migration-guidelines.md](migration-guidelines.md) | PostgreSQL / SQLite 双驱动成对迁移编写与演进规范 |
| [技能编写与交付验证规范.md](技能编写与交付验证规范.md) | 内置办公与业务技能结构及交付自检规范（由 `scripts/lint-skills.py` 校验） |
| [私有化交付外部凭据与环境准入清单.md](私有化交付外部凭据与环境准入清单.md) | 钉钉 / 飞书 / 企微 SSO、组织同步与外部 OA/ERP 联调准入清单 |
| [阶段5-生产联调验收Runbook.md](阶段5-生产联调验收Runbook.md) | 私有化生产环境冷启动、联调与上线前验收 Runbook |
| [沙箱镜像发布流程-LibreOffice渲染门.md](沙箱镜像发布流程-LibreOffice渲染门.md) | 隔离沙箱镜像构建与办公文档渲染校验流程 |
| `eval/` | 黄金评测基准集（`golden_stage1.yaml`、`golden_rag_cn_30.json`、`golden_nl2sql_cn_24.yaml`）与 DocReader 基准报告 |

## 自动化验证门禁

改动架构、配置或代码前，可运行统一验证门禁：

```bash
python scripts/verify-enterprise.py
python scripts/lint-skills.py
```
