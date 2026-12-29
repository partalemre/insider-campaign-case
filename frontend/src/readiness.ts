// What the page knows about the server. "checking" means no answer has
// arrived yet, and in that state the page must not claim anything.
export type Readiness = 'checking' | 'ready' | 'database-unreachable' | 'no-answer'

// One text per state. A state without a text does not compile.
export const readinessText: Record<Readiness, string> = {
  checking: 'Sunucu kontrol ediliyor…',
  ready: 'Sunucu ve database hazır.',
  'database-unreachable': 'Sunucu çalışıyor ama database’e ulaşamıyor.',
  'no-answer': 'Sunucudan cevap alınamıyor.',
}

// How long the page waits for one answer, and how long it waits before it
// asks again.
export const ANSWER_TIMEOUT_MS = 3000
export const ASK_AGAIN_AFTER_MS = 3000

// Asks /readyz once. Only a 200 means ready. Only a 503 means the server
// itself said it cannot reach the database. Everything else, a failed
// request included, is "no answer".
export async function askReadiness(fetcher: typeof fetch = fetch): Promise<Readiness> {
  try {
    const response = await fetcher('/readyz', {
      cache: 'no-store',
      signal: AbortSignal.timeout(ANSWER_TIMEOUT_MS),
    })
    if (response.status === 200) return 'ready'
    if (response.status === 503) return 'database-unreachable'
    return 'no-answer'
  } catch {
    return 'no-answer'
  }
}
