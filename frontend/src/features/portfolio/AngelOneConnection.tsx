import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { angelOneRequest, type ConnectionView, type Login } from '../../api/angelOne';
import { changeScreen } from '../../app/changeScreen';
import { Screen } from '../../components/Screen';
import { AppPage } from '../../components/AppPage';
import { EquityRows, Holdings, QuoteTime } from './Holdings';

const messages: Record<string, string> = {
  setup_required: 'Set up Angel One on the local server to connect.',
  login_failed: 'Angel One rejected the login. Check your client code, PIN, and current authenticator code.',
  session_expired: 'Your Angel One session ended. Connect again with a fresh authenticator code.',
  invalid_holdings: 'Angel One returned holdings that could not be checked.',
  broker_error: 'The Angel One request failed. Try again.',
  saved_setup_incomplete: 'Broker network settings are missing or invalid on the backend. Check the local IP, public IP, and MAC address in backend/.env.',
  saved_setup_missing: 'Save your Angel One setup before connecting.',
  saved_setup_unavailable: 'The saved Angel One setup could not be read.',
};

export function AngelOneConnection({ savedSetup = false, onSignInRequired, actions, accountError, accountBusy = false, profileOpen, setProfileOpen }: {
  savedSetup?: boolean;
  onSignInRequired?: () => void;
  actions?: ReactNode;
  accountError?: string;
  accountBusy?: boolean;
  profileOpen: boolean;
  setProfileOpen: (open: boolean) => void;
}) {
  const [view, setView] = useState<ConnectionView>();
  const [pending, setPending] = useState(true);
  const [error, setError] = useState('');
  const [signInRequired, setSignInRequired] = useState(false);
  const [statusAttempt, setStatusAttempt] = useState(0);

  useEffect(() => {
    const abort = new AbortController();
    void angelOneRequest('status', undefined, abort.signal).then(result => {
      setView(result);
      setError(messages[result.error ?? ''] ?? '');
    }).catch((failure: unknown) => {
      if (!abort.signal.aborted) {
        if (failure instanceof Error && failure.message === 'sign_in_required') setSignInRequired(true);
        else setError('The local server could not be reached.');
      }
    }).finally(() => {
      if (!abort.signal.aborted) setPending(false);
    });
    return () => abort.abort();
  }, [statusAttempt]);

  useEffect(() => {
    if (signInRequired) onSignInRequired?.();
  }, [signInRequired, onSignInRequired]);

  async function run(action: 'connect' | 'refresh' | 'disconnect', login?: Login) {
    setPending(true);
    setError('');
    if (action === 'connect') {
      setView(previous => previous && { ...previous, snapshot: null, stale: false });
    }
    try {
      const result = await angelOneRequest(action, login);
      if (result.connected !== view?.connected) {
        await changeScreen(result.connected ? 'forward' : 'back', () => {
          setProfileOpen(false);
          setView(result);
        });
      } else {
        setView(result);
      }
      if (result.error) setError(action === 'disconnect' && !result.connected && result.error === 'broker_error'
        ? 'Disconnected here. Angel One did not confirm sign-out.'
        : messages[result.error] ?? 'The Angel One request failed.');
    } catch (failure) {
      if (failure instanceof Error && failure.message === 'sign_in_required') {
        setSignInRequired(true);
        return;
      }
      setError('The local server could not confirm the request. Try again.');
      setView(previous => previous?.snapshot ? { ...previous, stale: true } : previous);
    } finally {
      setPending(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    event.currentTarget.reset();
    void run('connect', {
      clientcode: String(data.get('clientCode') ?? ''),
      password: String(data.get('pin') ?? ''),
      totp: String(data.get('totp') ?? ''),
    });
  }

  const alert = (error || accountError) && <p className="message error" role="alert">{error || accountError}</p>;
  const profileButton = <button className="secondary-button" type="button" disabled={pending || accountBusy}
    onClick={() => void changeScreen(profileOpen ? 'back' : 'forward', () => setProfileOpen(!profileOpen))}>
    {profileOpen ? (view?.connected ? 'Back to holdings' : 'Back to verification') : 'Profile'}
  </button>;

  if (profileOpen) return <AppPage headerAction={profileButton}>
    <section className="profile-page onboarding-main" aria-labelledby="profile-title">
      <h1 id="profile-title">Profile</h1>
      <p className="screen-intro" role="status">{view?.connected ? 'Angel One is connected.' : view ? 'Angel One is disconnected.' : pending ? 'Checking Angel One connection…' : 'Angel One connection status unavailable.'}</p>
      {alert}
      <fieldset className="profile-actions" disabled={pending || accountBusy} aria-label="Profile actions">
        {view?.connected && <button className="secondary-button" type="button" onClick={() => void run('disconnect')}>Disconnect</button>}
        {actions}
      </fieldset>
    </section>
  </AppPage>;

  const refreshLabel = pending ? 'Refreshing holdings' : view?.snapshot ? 'Refresh holdings' : 'Retry holdings';
  if (view?.connected) return <AppPage headerAction={profileButton}><Holdings snapshot={view.snapshot} stale={view.stale} saveConversations={savedSetup}
    onSignInRequired={onSignInRequired}
    refresh={<button className="refresh-holdings secondary-button" type="button" aria-label={refreshLabel} title={refreshLabel}
      aria-busy={pending} disabled={pending} onClick={() => void run('refresh')}>
      <svg viewBox="0 0 24 24" width="21" height="21" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
        <path d="M20 4v6h-6M20 10a8 8 0 1 0 .1 4" />
      </svg>
    </button>}>
    {alert}
  </Holdings></AppPage>;

  return <AppPage headerAction={profileButton}><Screen stage="connect" title={view?.stale ? 'Reconnect Angel One' : 'Connect Angel One'}>
    <p className="screen-intro" role="status">{pending ? 'Checking Angel One connection…' : 'Verify your Angel One session to see your holdings.'}</p>
    {alert}
    {(!view || view.error === 'saved_setup_unavailable') && !pending && <button type="button" onClick={() => {
      setPending(true);
      setStatusAttempt(attempt => attempt + 1);
    }}>Retry connection check</button>}
    {view && !view.configured && <p className="message note">Live connection requires SmartAPI setup on the local server. See the project README.</p>}
    {view?.configured && <form className="broker-form" onSubmit={submit} autoComplete="off">
      {!savedSetup && <label>Angel One client code<input name="clientCode" required maxLength={64} /></label>}
      <label>Broker PIN<input name="pin" type="password" inputMode="numeric" required maxLength={32} /></label>
      <label>Authenticator code<input name="totp" type="password" inputMode="numeric" required pattern="[0-9]{6}" maxLength={6} aria-describedby="code-help" /></label>
      <small id="code-help">Enter the current six-digit code from your authenticator app.</small>
      <button disabled={pending}>{view.stale ? 'Reconnect' : 'Connect Angel One'}</button>
      {view.stale && <button className="secondary-button" type="button" disabled={pending} onClick={() => void run('disconnect')}>Clear snapshot</button>}
    </form>}
    {view?.snapshot && <details className="stale-details">
      <summary>View stale holdings</summary>
      <p className="coverage">Live Angel One · Last captured <QuoteTime stamp={view.snapshot.CapturedAt} /></p>
      <EquityRows snapshot={view.snapshot} />
    </details>}
  </Screen></AppPage>;
}
