// The backend validates decimal strings before returning them.
export type Decimal = `${number}`;

interface Holding {
  Quantity: string;
  AverageCost: Decimal | null;
  HoldingsLTP?: Decimal | null;
  ReportedPnL?: Decimal | null;
  ReportedPnLPercent?: Decimal | null;
  Instrument: { ID: string; Symbol: string; Exchange: string };
}

interface Quote {
  InstrumentID: string;
  Price: Decimal | null;
  ObservedAt: string | null;
}

export interface ValueTotal {
  Amount: Decimal | null;
  Partial: boolean;
}

interface PositionValue {
  InvestedCost: Decimal | null;
  CurrentValue: Decimal | null;
}

export interface Snapshot {
  Origin: 'live' | 'demo';
  CapturedAt: string;
  HoldingsComplete: boolean;
  ReportedTotalPnL?: Decimal | null;
  ReportedTotalPnLPercent?: Decimal | null;
  Holdings: Holding[];
  Quotes: Quote[];
  Valuation?: {
    Positions: Record<string, PositionValue>;
    InvestedCost: ValueTotal;
    CurrentValue: ValueTotal;
  };
}

export interface ConnectionView {
  configured: boolean;
  connected: boolean;
  snapshot: Snapshot | null;
  stale: boolean;
  error?: string;
}

export interface Login {
  clientcode: string;
  password: string;
  totp: string;
}

export async function angelOneRequest(
  action: 'status' | 'connect' | 'refresh' | 'disconnect',
  login?: Login,
  signal?: AbortSignal,
): Promise<ConnectionView> {
  const response = await fetch('/api/angel-one/' + action, {
    cache: 'no-store',
    signal,
    ...(action !== 'status' && {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(login ?? {}),
    }),
  });
  const view: ConnectionView = await response.json();
  if (view.error === 'sign_in_required') throw new Error('sign_in_required');
  if (typeof view.configured !== 'boolean' || typeof view.connected !== 'boolean' ||
      (!response.ok && typeof view.error !== 'string')) {
    throw new Error('Unexpected connection response');
  }
  return view;
}
