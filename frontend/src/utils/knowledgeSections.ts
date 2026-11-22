/**
 * 任务147/A73③（设计 §3.2 / 风险 R3）：知识库编辑器与上传弹窗的页签可见性与
 * 默认页签选择（纯函数，无 Vue / Pinia 依赖）。
 *
 * 为什么要单独抽出来：
 *   - 解析引擎 / 向量库 / 存储引擎 / 嵌入模型收归公司管理员后，「默认页签」不能
 *     再写死 `'parser'`——普通员工打开重解析弹窗会看到右侧空白；
 *   - 这套判定被 KnowledgeBaseEditorModal.vue 与 UploadConfirmDialog.vue 共用，
 *     测试（tsx --test）不能解析 `@/` 别名，纯函数放这里便于直接单测。
 */

/** 只有公司管理员可见的基础设施页签。 */
export const INFRASTRUCTURE_SECTIONS = ['parser', 'vectorStore', 'storage', 'models'] as const

/** 判断一个页签是否属于「仅公司管理员可见」的基础设施配置。 */
export function isInfrastructureSection(key: string): boolean {
  return (INFRASTRUCTURE_SECTIONS as ReadonlyArray<string>).includes(key)
}

/** 过滤出当前调用者可见的页签集合。 */
export function visibleSections(
  all: ReadonlyArray<string>,
  companyAdmin: boolean,
): string[] {
  if (companyAdmin) return [...all]
  return all.filter((key) => !isInfrastructureSection(key))
}

/**
 * 为一个期望页签找出实际应该选中的页签。
 *
 * 规则：
 *   1. 期望页签在可见集合里 → 就用它（保留公司管理员原有的落点习惯）；
 *   2. 否则按 `fallbackOrder` 找第一个可见项；
 *   3. 再否则用可见集合的第一项；
 *   4. 全部不可见（空集合）→ 返回空串，调用方应视为「无可用页签」。
 *
 * 关键点：绝不返回一个不可见的页签。这正是修复「重解析弹窗右侧空白」的判据。
 */
export function firstVisibleSection(
  desired: string,
  visible: ReadonlyArray<string>,
  fallbackOrder: ReadonlyArray<string> = [],
): string {
  if (visible.includes(desired)) return desired
  for (const candidate of fallbackOrder) {
    if (visible.includes(candidate)) return candidate
  }
  return visible[0] ?? ''
}
