/**
 * 任务126/A69：画布内容清洗与人审门禁判定（纯函数，无 Vue / Pinia 依赖）。
 *
 * 抽成独立模块的原因：CanvasPanel.vue 与 chatCanvas store 都要用这套判定，
 * 而单元测试（`npm test` / tsx --test）不能解析 `@/` 别名，也不便注入 pinia——
 * 纯函数放这里，store 与组件都从它导入，测试直接相对路径导入，三方同源。
 */

/** 公文/审批文稿在画布里的最小判定字段。 */
export type WorkflowGateShape = {
  kind: string
  workflowId?: string
  workflowStatus?: string
  docType?: string
  /** 数据中台问数结果挂在这里（任务125）；有列即结构化透视表，不是公文。 */
  dataView?: { columns?: string[] }
}

/**
 * 顶部「提交审批 / 待审批」状态条是否显示（任务124/125 返工 P1-4）。
 *
 * 数据中台问数推上来的画布内容同样是 `kind: 'text'`（`data` 存 Markdown
 * 兼容后备，`dataView` 携带结构化表格）。若仍按 kind 判定，用户会在 OA
 * 透视表上方看到莫名其妙的「提交审批」公文按钮——点下去会凭空建一份
 * 公文工作流。所以有结构化列时一律不显示公文门禁。
 */
export function shouldShowWorkflowGate(
  payload: WorkflowGateShape | null | undefined,
): boolean {
  if (!payload || payload.kind !== 'text') return false
  return !(payload.dataView?.columns?.length)
}

/**
 * 知识问答引用占位标签（`<kb doc="..." chunk_id="..." />`）在对话气泡里渲染成
 * 角标，推入画布前剥离——画布正文是给用户阅读的文稿，不是协议流。
 *
 * 用 `<kb\b` 而不是 `<kb`：`<kbd>` 这类正常 HTML 标签不能被误剥。
 */
export function stripKbTags(text: string): string {
  // 自闭合 <kb ... /> 与成对 <kb ...>...</kb> 两种写法都清掉：
  return text
    .replace(/<kb\b[^>]*\/?>/gi, '')
    .replace(/<\/kb\s*>/gi, '')
}

/** 是否公文/审批文稿产物（有 workflowId / workflowStatus / docType 的文本）。 */
export function isWorkflowCanvasPayload(
  payload: WorkflowGateShape | null | undefined,
): boolean {
  if (!payload || payload.kind !== 'text') return false
  return Boolean(payload.workflowId || payload.workflowStatus || payload.docType)
}

/**
 * 未批准（草稿/审批中/驳回）的公文产物禁止导出下发。
 * 与后端 ExportDocumentWorkflow 的 409 门禁同口径：画布下载不能成为绕过通道。
 */
export function isWorkflowDownloadBlocked(
  payload: WorkflowGateShape | null | undefined,
): boolean {
  if (!isWorkflowCanvasPayload(payload)) return false
  return payload?.workflowStatus !== 'approved' && payload?.workflowStatus !== 'published'
}
