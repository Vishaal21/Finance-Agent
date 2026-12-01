import { useEffect, useState } from 'react';
import { getHealth } from '../api/health';

export function ConnectionStatus() {
  const [status, setStatus] = useState<'checking' | 'ready' | 'unavailable'>('checking');
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let pending: AbortController | undefined;
    let retry: number | undefined;

    async function check() {
      if (document.hidden || pending) return;
      window.clearTimeout(retry);
      const request = new AbortController();
      pending = request;
      const timeout = window.setTimeout(() => request.abort(), 5000);
      let ready = false;
      try {
        await getHealth(request.signal);
        ready = true;
      } catch {
        // A stopped or restarting Go process is checked again automatically.
      } finally {
        window.clearTimeout(timeout);
      }
      if (pending !== request) return;
      pending = undefined;
      setStatus(ready ? 'ready' : 'unavailable');
      retry = window.setTimeout(check, ready ? 10000 : 3000);
    }

    setStatus('checking');
    void check();
    document.addEventListener('visibilitychange', check);
    window.addEventListener('online', check);
    return () => {
      document.removeEventListener('visibilitychange', check);
      window.removeEventListener('online', check);
      window.clearTimeout(retry);
      const request = pending;
      pending = undefined;
      request?.abort();
    };
  }, [attempt]);
  return <section className="connection" aria-label="Local server status">
    <p role="status">{status === 'checking' ? 'Checking server connection…' : status === 'ready' ? 'Server connected' : 'Server unavailable'}</p>
    <button className="text-button" onClick={() => setAttempt(value => value + 1)} disabled={status === 'checking'}>Check again</button>
  </section>;
}
