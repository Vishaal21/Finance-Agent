export interface ResearchResult {
  symbol: string;
  fromDate: string;
  toDate: string;
  demo: boolean;
  evidence: Array<{
    source: string;
    kind: string;
    title: string;
    publishedDate: string;
    publishedAt?: string;
    dateEstimated?: boolean;
    url?: string;
  }>;
  sources: Array<{
    name: string;
    url: string;
    status: 'checked' | 'unavailable' | 'reference' | 'not_configured';
  }>;
}

export async function fetchResearch(symbol: string, date: string | undefined, demo: boolean, signal: AbortSignal): Promise<ResearchResult> {
  const query = new URLSearchParams({ symbol });
  if (date) query.set('date', date);
  if (demo) query.set('example', '1');
  const unavailable = 'Stock research is unavailable. Send the question again to retry.';
  const response = await fetch('/api/research?' + query, { signal, cache: 'no-store' }).catch(() => {
    throw new Error(unavailable);
  });
  const result = await response.json().catch(() => null);
  if (response.status === 400) throw new Error('Use a valid stock ticker and a date in YYYY-MM-DD format.');
  if (!response.ok || !Array.isArray(result?.evidence) || !Array.isArray(result?.sources) || result.demo !== demo) {
    throw new Error(unavailable);
  }
  return result;
}
