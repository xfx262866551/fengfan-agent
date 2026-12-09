import type { Router } from 'vue-router'
import type { Composer } from 'vue-i18n'
import { openNewUserGuide } from '@/config/contextualGuides'
import { useAssistantStore } from '@/stores/assistant'
import { useSettingsStore } from '@/stores/settings'
import { consoleFeatureCards } from '@/config/officeConsoleCatalog'
import { useAuthStore } from '@/stores/auth'
import { getCommandKeywords } from '@/i18n/assistantSmallCopy'

/**
 * A single command that can be searched and invoked from the palette.
 * Kept intentionally minimal — commands are "just do something now", not
 * entities with detail pages.
 */
export interface CmdkCommand {
  id: string
  /** Localized display label. */
  label: string
  /** TDesign icon name, or "assistant" for the shared assistant icon. */
  icon: string
  /** Extra tokens used purely for fuzzy matching (aliases, synonyms). */
  keywords?: string[]
  /** Executed on primary action. Should close the palette itself if needed. */
  run: () => void
}

export interface CommandContext {
  router: Router
  t: Composer['t']
  /** Closes the palette; typically wires to commandPaletteStore.closePalette. */
  close: () => void
  /** Active UI locale for keyword resolution (e.g. `locale.value`). */
  locale?: string
}

function assistantName(t: Composer['t']): string {
  return useAssistantStore().displayName || t('assistant.title')
}

/**
 * Build the flat command list. Commands are intentionally static — dynamic
 * entities (KBs / agents / sessions) live in their own result groups.
 */
export function buildCommands(ctx: CommandContext): CmdkCommand[] {
  const { router, t, close, locale } = ctx

  /** Merge hardcoded English aliases with locale-resolved keywords (deduplicated). */
  function kw(id: string, base: string[]): string[] {
    const localized = getCommandKeywords(id, locale)
    const set = new Set([...base, ...localized])
    return [...set].filter(Boolean)
  }

  return [
    {
      id: 'open-assistant',
      label: t('commandPalette.quick.assistant', { name: assistantName(t) }),
      icon: 'assistant',
      keywords: kw('open-assistant', ['assistant', 'help', 'weknora', 'kora', useAssistantStore().displayName].filter(Boolean) as string[]),
      run: () => {
        close()
        useAssistantStore().open()
      },
    },
    {
      id: 'new-chat',
      label: t('commandPalette.quick.newChat'),
      icon: 'chat-add',
      keywords: kw('new-chat', ['new', 'chat', 'conversation']),
      run: () => {
        close()
        // 当前已在新对话页时重复点击命令不会触发路由守卫。
        if (router.currentRoute.value.name === 'globalCreatChat') useSettingsStore().clearChatReferences()
        router.push('/platform/creatChat')
      },
    },
    {
      id: 'open-kb-list',
      label: t('commandPalette.quick.knowledgeBases'),
      icon: 'folder',
      keywords: kw('open-kb-list', ['kb', 'knowledge', 'base']),
      run: () => {
        close()
        router.push('/platform/knowledge-bases')
      },
    },
    {
      id: 'open-agents',
      label: t('commandPalette.quick.agents'),
      icon: 'user-circle',
      keywords: kw('open-agents', ['agent', 'bot']),
      run: () => {
        close()
        router.push('/platform/agents')
      },
    },
    {
      id: 'open-organizations',
      label: t('commandPalette.quick.organizations'),
      icon: 'usergroup',
      keywords: kw('open-organizations', ['org', 'organization', 'team', 'space']),
      run: () => {
        close()
        router.push('/platform/organizations')
      },
    },
    {
      id: 'open-settings',
      label: t('commandPalette.quick.settings'),
      icon: 'setting',
      keywords: kw('open-settings', ['settings', 'preferences', 'config']),
      run: () => {
        close()
        router.push('/platform/settings')
      },
    },
    {
      id: 'open-product-tour',
      label: t('commandPalette.quick.productTour'),
      icon: 'help-circle',
      keywords: kw('open-product-tour', ['guide', 'tour', 'onboarding', 'help']),
      run: () => {
        close()
        openNewUserGuide()
      },
    },
    // 任务193/A104（D4）：「返回办公室」与「展开个人控制台」。
    {
      id: 'open-office',
      label: t('commandPalette.quick.office'),
      icon: 'home',
      keywords: kw('open-office', ['office', 'home', 'headquarters']),
      run: () => {
        close()
        router.push('/platform/office')
      },
    },
    {
      id: 'open-console',
      label: t('commandPalette.quick.console'),
      icon: 'user-circle',
      keywords: kw('open-console', ['console', 'me', 'todo']),
      run: () => {
        close()
        // 控制台由办公室页承载：先回办公室再展开（避免在别的页面弹空壳）。
        router.push({ path: '/platform/office', query: { console: '1' } })
      },
    },
    // 13 项业务入口：直接由控制台卡片目录生成，保证「⌘K 覆盖全部入口」
    // 不会随卡片增删漏掉。无权限的卡片不在命令里出现（与菜单一致）。
    ...consoleFeatureCards
      .filter((card) => card.isAllowed(commandIdentity()))
      .map((card) => ({
        id: `open-feature-${card.key}`,
        label: t(card.labelKey) === card.labelKey ? card.fallbackLabel : t(card.labelKey),
        icon: card.icon,
        keywords: [card.key, card.path, card.fallbackLabel],
        run: () => {
          close()
          router.push(`/platform/${card.path}`)
        },
      })),
  ]
}

/**
 * 命令面板需要的身份快照（任务193/A104）。
 *
 * 与 PersonalConsoleOverlay 用同一份 `ConsoleIdentity` 判定，避免「控制台灰调
 * 但 ⌘K 还能跳过去」这种两套口径。无 auth store 时（极早期）按最小权限处理。
 */
function commandIdentity() {
  // auth store 在 platform 壳层内一定已建立（命令面板只在那里出现）；
  // 万一未建立，pinia 会抛错由上层错误边界处理，而不是静默降级成"全无权限"
  // ——后者会让用户以为入口消失了却没有任何提示。
  const auth = useAuthStore()
  return {
    isCompanyAdmin: auth.isCompanyAdmin,
    isDepartmentAdmin: auth.isDepartmentAdmin,
    hasRole: (role: string) => auth.hasRole(role as 'viewer' | 'contributor' | 'admin' | 'owner'),
  }
}

/**
 * Filter commands by a free-text query. Matches on label OR any keyword,
 * case-insensitive. Empty query returns the full list unchanged so it can
 * double as a "default" empty-state listing.
 */
export function filterCommands(commands: CmdkCommand[], query: string): CmdkCommand[] {
  const q = (query || '').trim().toLowerCase()
  if (!q) return commands
  return commands.filter((cmd) => {
    if (cmd.label.toLowerCase().includes(q)) return true
    if (cmd.keywords) {
      for (const kw of cmd.keywords) {
        if (kw.toLowerCase().includes(q)) return true
      }
    }
    return false
  })
}
