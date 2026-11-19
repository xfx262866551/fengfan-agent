import { ref } from 'vue'
import { defineStore } from 'pinia'
import { getEvalStatus } from '@/api/eval'

/**
 * 评测中台可用性探测（任务93/A72⑥）。
 *
 * 后端开关 `enterprise.eval_console` 关闭时，/api/v1/eval/* 一律 404。
 * 前端据此决定设置页是否出现「评测」入口——**不能**把开关值下发给前端
 * （那等于告诉未授权者这里有东西），所以用一次 404 探测代替。
 *
 * 探测结果缓存在内存里：设置页在一次会话里反复开关不重复请求。
 * 失败（网络错误）按「不可用」处理——宁可少显示一个入口，
 * 也不要让用户点进去看到一个满屏报错的页面。
 */
export const useEvalCapabilityStore = defineStore('evalCapability', () => {
  const available = ref(false)
  const probed = ref(false)
  let inflight: Promise<boolean> | null = null

  const ensureProbed = async (): Promise<boolean> => {
    if (probed.value) return available.value
    if (inflight) return inflight
    inflight = (async () => {
      try {
        await getEvalStatus()
        available.value = true
      } catch (error: any) {
        // 404 = 开关关闭；其它错误也按不可用处理（见文件头说明）。
        available.value = false
      } finally {
        probed.value = true
        inflight = null
      }
      return available.value
    })()
    return inflight
  }

  const reset = () => {
    available.value = false
    probed.value = false
    inflight = null
  }

  return { available, probed, ensureProbed, reset }
})
