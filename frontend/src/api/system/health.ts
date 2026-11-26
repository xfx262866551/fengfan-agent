import { get, post } from '@/utils/request'

export type HealthComponentStatus = 'healthy' | 'degraded' | 'down' | 'unconfigured'

export interface HealthComponentItem {
  key: string
  name: string
  status: HealthComponentStatus
  latency_ms: number
  message?: string
  checked_at: string
  details?: Record<string, any>
}

export interface HealthOverviewData {
  overall_status: HealthComponentStatus
  checked_at: string
  components: HealthComponentItem[]
}

export async function getHealthOverview(): Promise<{ success: boolean; data: HealthOverviewData }> {
  return (await get('/api/v1/system/health-overview')) as unknown as {
    success: boolean
    data: HealthOverviewData
  }
}

export async function probeHealthOverview(): Promise<{ success: boolean; data: HealthOverviewData }> {
  return (await post('/api/v1/system/health-overview/probe', {})) as unknown as {
    success: boolean
    data: HealthOverviewData
  }
}
