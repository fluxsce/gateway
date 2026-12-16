/**
 * useAppMessage 提供接近 Naive `useMessage` 的调用面，底层走 niuma-ui `useRsToast`。
 */
import { useRsToast, type RsToastInput, type RsToastPosition } from '@/ui'

type MessageContent =
  | string
  | number
  | {
      content?: string | number
      title?: string
      description?: string
      duration?: number
      position?: RsToastPosition | 'top' | 'bottom'
      type?: string
    }

const TOAST_TEXT_MAX = 220

/** 去掉 HubError 源码位置，并限制长度，避免 toast 撑破视口 */
function sanitizeToastText(text: string): string {
  let s = String(text || '')
    .replace(/\s*\(at\s+[^)]+\)/gi, '')
    .replace(/\r?\n+/g, ' ')
    .replace(/\s{2,}/g, ' ')
    .trim()
  if (s.length > TOAST_TEXT_MAX) {
    s = `${s.slice(0, TOAST_TEXT_MAX - 1)}…`
  }
  return s
}

function mapPosition(position?: string): RsToastPosition | undefined {
  if (!position) return undefined
  if (position === 'top') return 'top-center'
  if (position === 'bottom') return 'bottom-center'
  return position as RsToastPosition
}

function toToastInput(content: MessageContent): RsToastInput {
  if (typeof content === 'string' || typeof content === 'number') {
    return sanitizeToastText(String(content))
  }
  const title = content.title ?? content.content
  if (title === undefined || title === null) return ''
  return {
    title: sanitizeToastText(String(title)),
    description: content.description
      ? sanitizeToastText(String(content.description))
      : undefined,
    duration: content.duration,
    position: mapPosition(content.position),
  }
}

export function useAppMessage() {
  const toast = useRsToast()

  return {
    success: (content: MessageContent) => toast.success(toToastInput(content)),
    error: (content: MessageContent) => toast.error(toToastInput(content)),
    info: (content: MessageContent) => toast.info(toToastInput(content)),
    warning: (content: MessageContent) => toast.warning(toToastInput(content)),
    loading: (content: MessageContent) => toast.info(toToastInput(content)),
    destroyAll: () => toast.dismiss(),
  }
}
