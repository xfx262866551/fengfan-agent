/**
 * 任务96/A48：上游 WeKnora Cloud（腾讯托管服务，weknora.weixin.qq.com）的
 * 界面隐藏清单。
 *
 * 我们用自己的 AI Work 网关模型，从未配置过 WeKnora Cloud。用户定：代码
 * 保留（删改会与上游合并冲突），界面不出现。所以这里只在展示层过滤：
 *   - 模型服务商下拉 → `stores/modelProvidersState.ts` 的 visibleProviders
 *   - 设置页导航与内容 → 本文件的 HIDDEN_SETTINGS_SECTIONS
 *   - 解析引擎列表 → 本文件的 HIDDEN_PARSER_ENGINES
 *
 * 后端 provider 注册表、i18n 语言文件、解析引擎实现一律不动。
 * 将来要恢复：清空对应集合即可。
 */
export const HIDDEN_SETTINGS_SECTIONS: ReadonlySet<string> = new Set(['weknoracloud'])

/** 解析引擎名（与 internal/infrastructure/docparser/engines.go 的常量一致）。 */
export const HIDDEN_PARSER_ENGINES: ReadonlySet<string> = new Set(['weknoracloud'])

export function isHiddenSettingsSection(section: string): boolean {
  return HIDDEN_SETTINGS_SECTIONS.has(section)
}

export function isHiddenParserEngine(engineName: string): boolean {
  return HIDDEN_PARSER_ENGINES.has(String(engineName || ''))
}
