import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { accountRequest, type AccountView } from '../../api/account';
import { AngelOneConnection } from './AngelOneConnection';
import { changeScreen } from '../../app/changeScreen';
import { Screen } from '../../components/Screen';
import { AppPage } from '../../components/AppPage';

const messages: Record<string, string> = {
  invalid_sign_in: 'Check your Portfolio Lens username or email and password.',
  invalid_input: 'Check the fields and try again. Use at least 12 characters for your Portfolio Lens password.',
  account_exists: 'This email already has a Portfolio Lens record. Try signing in.',
  storage_unavailable: 'Postgres is unavailable. Try again.',
  saved_setup_unavailable: 'The server could not read your saved setup. Check that the backend uses the original encryption key, then retry.',
};

export function AccountConnection() {
  const [account, setAccount] = useState<AccountView>();
  const [busy, setBusy] = useState(true);
  const [editing, setEditing] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const [register, setRegister] = useState(false);
  const [showLocalConnection, setShowLocalConnection] = useState(false);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const abort = new AbortController();
    async function load() {
      try {
        const status = await accountRequest('status', 'GET', {}, abort.signal);
        if (abort.signal.aborted) return;
        if (status.email && !status.error) {
          let setup: AccountView;
          try {
            setup = await accountRequest('broker-setup', 'GET', {}, abort.signal);
          } catch (failure) {
            if (!abort.signal.aborted) setAccount({ ...status, saved: undefined });
            throw failure;
          }
          if (!abort.signal.aborted) {
            setAccount({ ...status, saved: undefined });
            applySetup(setup);
          }
        } else {
          setAccount(status);
        }
      } catch {
        if (!abort.signal.aborted) setError('The local server could not be reached.');
      } finally {
        if (!abort.signal.aborted) setBusy(false);
      }
    }
    void load();
    return () => abort.abort();
  }, [attempt]);

  const lostSession = useCallback(() => {
    setProfileOpen(false);
    setAccount({ enabled: true, saved: false });
    setEditing(false);
    setError('Sign in to Portfolio Lens again to continue.');
  }, []);

  function applySetup(result: AccountView) {
    if (result.error === 'sign_in_required') {
      lostSession();
    } else if (result.error) {
      setError(messages[result.error] ?? 'The broker setup request failed.');
    } else {
      setAccount(result);
      setEditing(false);
    }
  }

  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const email = String(data.get('email') ?? '');
    const password = String(data.get('password') ?? '');
    form.reset();
    setBusy(true);
    setError('');
    try {
      const result = await accountRequest(register ? 'register' : 'sign-in', 'POST', { email, password });
      if (result.error) {
        setError(messages[result.error] ?? 'Sign-in failed.');
      } else {
        // Resolve saved setup before presenting the next screen.
        let setup: AccountView;
        try {
          setup = await accountRequest('broker-setup');
        } catch {
          setAccount({ ...result, saved: undefined });
          setError('Could not load your saved broker setup. Retry the lookup.');
          return;
        }
        await changeScreen('forward', () => {
          setAccount({ ...result, saved: undefined });
          applySetup(setup);
        });
      }
    } catch {
      setError('Could not confirm sign-in. Retry or reload the page.');
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    setBusy(true);
    setError('');
    try {
      const result = await accountRequest('sign-out', 'POST');
      await changeScreen('back', () => {
        setProfileOpen(false);
        setAccount(result);
        setEditing(false);
        setRegister(false);
      });
    } catch {
      setError('Could not confirm sign-out. Try again.');
    } finally {
      setBusy(false);
    }
  }

  async function updateSetup(method: 'POST' | 'DELETE', data: Record<string, string> = {}) {
    setBusy(true);
    setError('');
    try {
      const result = await accountRequest('broker-setup', method, data);
      if (!result.error && method === 'POST') {
        await changeScreen('forward', () => {
          setProfileOpen(false);
          applySetup(result);
        });
      } else {
        applySetup(result);
      }
    } catch {
      setError('Could not confirm the broker setup change. Try again.');
    } finally {
      setBusy(false);
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    form.reset();
    void updateSetup('POST', {
      clientCode: String(data.get('clientCode') ?? ''),
      apiKey: String(data.get('apiKey') ?? ''),
    });
  }

  function retryStatus() {
    setBusy(true);
    setError('');
    setAttempt(value => value + 1);
  }

  const signedIn = Boolean(account?.email);
  const actions = signedIn && <button className="text-button" type="button" disabled={busy} onClick={() => void signOut()}>Sign out</button>;

  if (signedIn && account?.saved === undefined) return <AppPage>
    <Screen stage="setup" title="Check saved broker setup" actions={actions}>
      {error && <p className="message error" role="alert">{error}</p>}
      <button type="button" disabled={busy} onClick={retryStatus}>{busy ? 'Checking saved setup…' : 'Retry saved setup'}</button>
    </Screen>
  </AppPage>;

  if (account?.email && account.saved && !editing) return <AngelOneConnection
    savedSetup onSignInRequired={lostSession} accountError={error} accountBusy={busy}
    profileOpen={profileOpen} setProfileOpen={setProfileOpen}
    actions={<><button className="secondary-button" type="button" disabled={busy} onClick={() => void changeScreen('forward', () => { setError(''); setEditing(true); })}>Manage broker setup</button>{actions}</>}
  />;

  if (account?.enabled === false && showLocalConnection) return <AngelOneConnection
    profileOpen={profileOpen} setProfileOpen={setProfileOpen}
    actions={<button className="text-button" type="button" onClick={() => void changeScreen('back', () => { setProfileOpen(false); setShowLocalConnection(false); })}>Back to sign-in</button>}
  />;

  return <AppPage><Screen stage={signedIn ? 'setup' : 'account'}
    title={signedIn ? 'Set up Angel One' : register ? 'Create your account' : 'Sign in'}
    actions={editing ? undefined : actions}>
    {error && <p className="message error" role="alert">{error}</p>}
    {!account && (busy ? <p role="status">Checking account…</p> : <button type="button" onClick={retryStatus}>Retry account check</button>)}
    {account?.enabled === false && <>
      <p className="screen-intro" role="status">Sign-in is unavailable. Start the backend with Postgres configured, then check again.</p>
      <div className="broker-actions">
        <button type="button" disabled={busy} onClick={retryStatus}>Check sign-in again</button>
        <button className="secondary-button" type="button" onClick={() => void changeScreen('forward', () => setShowLocalConnection(true))}>Use local broker connection</button>
      </div>
    </>}
    {account?.enabled && !account.email && <>
      <p className="screen-intro">{register ? 'Create a Portfolio Lens account to save your broker setup.' : 'Use your Portfolio Lens account to continue.'}</p>
      <form key={String(register)} className="broker-form" onSubmit={signIn}>
        <label>{register ? 'Email' : 'Username or email'}<input name="email" type={register ? 'email' : 'text'} autoComplete="username" autoCapitalize="none" required maxLength={254} /></label>
        <label>Password<input name="password" type="password" autoComplete={register ? 'new-password' : 'current-password'} required minLength={12} maxLength={72} aria-describedby={register ? 'password-hint' : undefined} /></label>
        {register && <small id="password-hint">Use at least 12 characters.</small>}
        <button disabled={busy}>{busy ? 'Please wait…' : register ? 'Create account' : 'Sign in'}</button>
      </form>
      <button className="text-button account-switch" disabled={busy} type="button" onClick={() => void changeScreen(register ? 'back' : 'forward', () => { setRegister(!register); setError(''); })}>
        {register ? 'Use an existing account' : 'Create an account'}
      </button>
    </>}
    {account?.email && <>
      <p className="screen-intro">Enter the client code and key from your Angel One SmartAPI setup.</p>
      <form className="broker-form" onSubmit={save} autoComplete="off">
        <label>Angel One client code<input name="clientCode" autoCapitalize="characters" spellCheck={false} required maxLength={64} /></label>
        <label>SmartAPI key<input name="apiKey" type="password" spellCheck={false} required maxLength={512} /></label>
        <p className="message note">Your client code and key are stored encrypted.</p>
        <button disabled={busy}>{busy ? 'Please wait…' : 'Save broker setup'}</button>
      </form>
      {editing && <div className="screen-actions">
        <button className="text-button" type="button" disabled={busy} onClick={() => void changeScreen('back', () => { setEditing(false); setError(''); })}>Back to profile</button>
        <button className="text-button danger" type="button" disabled={busy} onClick={() => void updateSetup('DELETE')}>Forget saved setup</button>
      </div>}
    </>}
  </Screen></AppPage>;
}
