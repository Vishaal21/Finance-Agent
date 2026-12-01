export interface AccountView {
  enabled: boolean;
  email?: string;
  username?: string;
  saved?: boolean;
  error?: string;
}

type AccountAction = 'status' | 'register' | 'sign-in' | 'sign-out' | 'broker-setup';

export async function accountRequest(
  action: AccountAction,
  method = 'GET',
  body: Record<string, string> = {},
  signal?: AbortSignal,
): Promise<AccountView> {
  const response = await fetch('/api/account/' + action, {
    method,
    cache: 'no-store',
    signal,
    ...(method !== 'GET' && {
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  });
  const view: AccountView = await response.json();
  if (typeof view.enabled !== 'boolean' || (!response.ok && typeof view.error !== 'string')) {
    throw new Error('Unexpected account response');
  }
  if (action === 'broker-setup' && !view.error && typeof view.saved !== 'boolean') {
    throw new Error('Missing broker setup status');
  }
  return view;
}
