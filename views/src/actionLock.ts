import { ref, type Ref } from 'vue'

export interface ActionLock {
  locked: Ref<boolean>
  run<T>(action: () => Promise<T> | T): Promise<T | undefined>
}

export interface ActionLockOptions {
  // 两次触发至少间隔多少毫秒（从上次开始算）；不填只防重入，不管很快完成之后的连点。
  minIntervalMs?: number
}

// 动作锁：同一件事还在进行时，后到的调用直接跳过（返回 undefined），避免连点、连续按回车重复触发。
// locked 是响应式的，可以绑到按钮的 :disabled 上；不需要置灰的轻操作也可以只用 run 挡重入。
export function useActionLock(options: ActionLockOptions = {}): ActionLock {
  const locked = ref(false)
  const minIntervalMs = Math.max(0, options.minIntervalMs ?? 0)
  let lastStarted = -Infinity
  async function run<T>(action: () => Promise<T> | T): Promise<T | undefined> {
    const now = Date.now()
    if (locked.value) return undefined
    if (minIntervalMs > 0 && now - lastStarted < minIntervalMs) {
      // 被挡下的连点也顺延冷却，免得一直点就隔一次触发一次。
      lastStarted = now
      return undefined
    }
    locked.value = true
    lastStarted = now
    try {
      return await action()
    } finally {
      locked.value = false
    }
  }
  return { locked, run }
}

export interface ActionLockGroup {
  run<T>(key: string, action: () => Promise<T> | T): Promise<T | undefined>
}

// 一组动作按 key 各自防重入和防短时间重复触发：不同 key 互不影响，适合一张页面里很多小按钮各管一件事。
export function useActionLockGroup(minIntervalMs = 0): ActionLockGroup {
  const running = new Set<string>()
  const lastStarted = new Map<string, number>()
  async function run<T>(key: string, action: () => Promise<T> | T): Promise<T | undefined> {
    const now = Date.now()
    const last = lastStarted.get(key)
    if (running.has(key)) return undefined
    if (minIntervalMs > 0 && last !== undefined && now - last < minIntervalMs) {
      // 被挡下的连点也顺延冷却，免得一直点就隔一次触发一次。
      lastStarted.set(key, now)
      return undefined
    }
    running.add(key)
    lastStarted.set(key, now)
    try {
      return await action()
    } finally {
      running.delete(key)
    }
  }
  return { run }
}
