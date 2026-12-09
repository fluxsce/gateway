import { createApi } from '@/api/request'
import { moduleApiPrefix } from '@/api/requestPath'
import type { JsonDataObj } from '@/types/api'

const api = createApi(moduleApiPrefix('hub0024'))

export interface AsyncForwardQuery {
  status?: string
  traceId?: string
  gatewayInstanceId?: string
  pageIndex?: number
  pageSize?: number
}

/** 分页查询异步转发任务。 */
export const queryAsyncForwards = (params: AsyncForwardQuery): Promise<JsonDataObj> => {
  return api.post('/query', params)
}

/** 读取一条任务。正文只含字节数。 */
export const getAsyncForward = (forwardId: string): Promise<JsonDataObj> => {
  return api.post('/get', { forwardId })
}

/** 各状态数量和本进程工作线程数。 */
export const getAsyncForwardSummary = (): Promise<JsonDataObj> => {
  return api.post('/summary', {})
}
