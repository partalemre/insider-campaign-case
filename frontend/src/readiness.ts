// What the page knows about the server. "checking" means no answer has
// arrived yet, and in that state the page must not claim anything.
export type Readiness = 'checking' | 'ready' | 'starting' | 'database-unreachable' | 'no-answer'

// One text per state. A state without a text does not compile. A state in
// which the marketer can do nothing says what happens next: the page asks
// again by itself.
const AGAIN = ' Birkaç saniyede bir yeniden deneniyor; cevap gelince sayfa kendiliğinden devam eder.'
export const readinessText: Record<Readiness, string> = {
  checking: 'Sunucu kontrol ediliyor…',
  ready: 'Sunucu ve database hazır.',
  starting: 'Sunucu hazırlanıyor…',
  'database-unreachable': 'Sunucu çalışıyor ama database’e ulaşamıyor.' + AGAIN,
  'no-answer': 'Sunucudan cevap alınamıyor.' + AGAIN,
}

// How long the page waits for one answer, and how long it waits before it
// asks again.
export const ANSWER_TIMEOUT_MS = 3000
export const ASK_AGAIN_AFTER_MS = 3000

// Asks /readyz once. Only a 200 means ready. A 503 is the server's own "not
// yet": "starting" when it says it is still preparing its database, and for
// anything else it says, or nothing, the database is unreachable. Everything
// else, a failed request included, is "no answer". `heard` is told which
// build of the page the server has; null when the answer does not say.
export async function askReadiness(
  fetcher: typeof fetch = fetch,
  heard: (build: string | null) => void = () => {},
): Promise<Readiness> {
  try {
    const response = await fetcher('/readyz', {
      cache: 'no-store',
      signal: AbortSignal.timeout(ANSWER_TIMEOUT_MS),
    })
    heard(response.headers.get('X-Page-Build'))
    if (response.status === 200) return 'ready'
    if (response.status === 503) {
      const said: { status?: unknown } | null = await response.json().catch(() => null)
      return said?.status === 'starting' ? 'starting' : 'database-unreachable'
    }
    return 'no-answer'
  } catch {
    return 'no-answer'
  }
}
