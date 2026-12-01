import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Decimal, Snapshot, ValueTotal } from '../../api/angelOne';
import { PortfolioConversation } from './PortfolioConversation';

const formatTime = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  dateStyle: 'medium',
  timeStyle: 'short',
});
const currency = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR' });
const signedCurrency = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', signDisplay: 'exceptZero' });
// SmartAPI already expresses this value in percentage points.
const changePercent = new Intl.NumberFormat('en-IN', {
  style: 'unit', unit: 'percent', maximumFractionDigits: 2, signDisplay: 'exceptZero',
});

export function QuoteTime({ stamp }: { stamp: string }) {
  return <time dateTime={stamp}>{formatTime.format(new Date(stamp))}</time>;
}

function holdingRows(snapshot: Snapshot | null) {
  const holdings = snapshot?.Holdings ?? [];
  const quotes = new Map(snapshot?.Quotes.map(quote => [quote.InstrumentID, quote]));
  return holdings.map(holding => ({ ...holding, quote: quotes.get(holding.Instrument.ID) }));
}

function pnlColor(display: string) {
  if (display.startsWith('+')) return 'pnl-gain';
  if (display.startsWith('-')) return 'pnl-loss';
}

function StockCard({ holding }: { holding: ReturnType<typeof holdingRows>[number] }) {
  const { Instrument, Quantity, AverageCost, HoldingsLTP, ReportedPnL, ReportedPnLPercent, quote } = holding;
  const price = quote?.Price ?? HoldingsLTP;
  const zeroBuyPrice = AverageCost != null && /^0+(\.0+)?$/.test(AverageCost);
  const pnl = ReportedPnL != null ? signedCurrency.format(ReportedPnL) : 'Unavailable';
  const change = zeroBuyPrice ? 'N/A at zero cost'
    : ReportedPnLPercent != null ? changePercent.format(ReportedPnLPercent) : 'change unavailable';

  return <li className="stock-card">
    <span className="stock-name"><strong>{Instrument.Symbol}</strong><small>{Instrument.Exchange} · {Quantity} shares</small></span>
    <div className="stock-pnl">
      <small>Unrealized P/L</small>
      <strong><span className={pnlColor(pnl)}>{pnl}</span>{' '}
        <span className={pnlColor(change)}>({change})</span></strong>
    </div>
    <dl className="holding-metrics">
      <div><dt aria-label="Average buy price">Avg:</dt><dd>{AverageCost != null ? currency.format(AverageCost) : 'Unavailable'}</dd></div>
      <div><dt>LTP:</dt><dd>{price != null ? currency.format(price) : 'Unavailable'}</dd></div>
    </dl>
    {!quote?.ObservedAt && <small className="holding-note">Last-trade time unavailable</small>}
    {quote?.Price == null && HoldingsLTP != null && <small className="holding-note">LTP from holdings. Market quote unavailable.</small>}
  </li>;
}

function StockCards({ holdings }: { holdings: ReturnType<typeof holdingRows> }) {
  const track = useRef<HTMLUListElement>(null);
  const [edges, setEdges] = useState({ start: true, end: true });
  useEffect(() => {
    const list = track.current;
    if (!list) return;
    function measure() {
      if (list) setEdges({ start: list.scrollLeft <= 1, end: list.scrollLeft + list.clientWidth >= list.scrollWidth - 1 });
    }
    const resize = new ResizeObserver(measure);
    resize.observe(list);
    list.addEventListener('scroll', measure, { passive: true });
    measure();
    return () => { resize.disconnect(); list.removeEventListener('scroll', measure); };
  }, [holdings.length]);

  function scrollCard(direction: number) {
    const list = track.current;
    if (list && list.children.length > 1) {
      const step = list.children[1].getBoundingClientRect().left - list.children[0].getBoundingClientRect().left;
      list.scrollBy({ left: direction * step });
    }
  }
  return <>
    <ul className="holding-list" aria-label="Stock cards" ref={track} tabIndex={0}>
      {holdings.map(holding => <StockCard key={holding.Instrument.ID} holding={holding} />)}
    </ul>
    {!(edges.start && edges.end) && <div className="card-navigation">
      <button className="secondary-button" aria-label="Previous stock" disabled={edges.start} onClick={() => scrollCard(-1)}>←</button>
      <button className="secondary-button" aria-label="Next stock" disabled={edges.end} onClick={() => scrollCard(1)}>→</button>
    </div>}
  </>;
}

export function EquityRows({ snapshot, refresh }: {
  snapshot: Snapshot | null;
  refresh?: ReactNode;
}) {
  const holdings = holdingRows(snapshot);
  return <section className="holdings-card">
    <div className="section-heading">
      <h2>Equity holdings</h2>
      <div className="holdings-tools">
        {snapshot && <span className="position-count">{holdings.length} {holdings.length === 1 ? 'position' : 'positions'}</span>}
        {refresh}
      </div>
    </div>
    {snapshot ? <>
      {!snapshot.HoldingsComplete && holdings.length > 0 && <p className="message note">The broker returned a partial holdings list.</p>}
      {holdings.length ? <>
        <p className="holdings-basis">{snapshot.Origin === 'demo' ? 'Example' : 'Broker-reported'} P/L covers all shares held. The percentage is the change from average buy price.</p>
        <StockCards holdings={holdings} />
      </> : <p className="empty-state">{snapshot.HoldingsComplete ? 'No equity holdings.' : 'No verified equity holdings were returned.'}</p>}
      <details className="trade-times">
        <summary>Snapshot details</summary>
        <dl>
          <div><dt>Source</dt><dd>{snapshot.Origin === 'demo' ? 'Fictional example' : 'Angel One'}</dd></div>
          <div><dt>Captured</dt><dd><QuoteTime stamp={snapshot.CapturedAt} /></dd></div>
        </dl>
      </details>
    </> : <p className="empty-state">Holdings are unavailable. Retry to fetch the latest snapshot.</p>}
  </section>;
}

function displayMoney(value?: Decimal | null) {
  return value == null ? 'Unavailable' : currency.format(value);
}

function TotalValue({ label, value }: { label: string; value?: ValueTotal }) {
  return <div>
    <dt>{label}</dt>
    <dd>{displayMoney(value?.Amount)}</dd>
    {value?.Partial && <dd className="partial-value">Partial total</dd>}
  </div>;
}

function PositionValues({ snapshot }: { snapshot: Snapshot }) {
  return <section className="position-values" aria-labelledby="position-values-heading">
    <h2 id="position-values-heading">Value by stock</h2>
    <ul>
      {snapshot.Holdings.map(({ Instrument }) => {
        const value = snapshot.Valuation?.Positions[Instrument.ID];
        return <li key={Instrument.ID}>
          <strong>{Instrument.Symbol}</strong>
          <dl>
            <div><dt>Invested</dt><dd>{displayMoney(value?.InvestedCost)}</dd></div>
            <div><dt>Current value</dt><dd>{displayMoney(value?.CurrentValue)}</dd></div>
          </dl>
        </li>;
      })}
    </ul>
  </section>;
}

export function Holdings({ snapshot, stale = false, refresh, children, saveConversations = false, onSignInRequired }: {
  snapshot: Snapshot | null;
  stale?: boolean;
  refresh?: ReactNode;
  children?: ReactNode;
  saveConversations?: boolean;
  onSignInRequired?: () => void;
}) {
  const demo = snapshot?.Origin === 'demo';
  const empty = snapshot?.HoldingsComplete && snapshot.Holdings.length === 0;
  const total = empty ? '0' : snapshot?.HoldingsComplete ? snapshot.ReportedTotalPnL : null;
  const percent = !empty && snapshot?.HoldingsComplete ? snapshot.ReportedTotalPnLPercent : null;
  const amount = total != null ? signedCurrency.format(total) : 'Unavailable';
  const change = percent != null ? changePercent.format(percent) : empty ? 'N/A' : '% unavailable';
  return <div className="holdings">
    <div className="portfolio-overview">
      <div className="portfolio-total">
        {demo && <p className="eyebrow">Example portfolio · Fictional stocks</p>}
        {stale && <p className="message note" role="status">Stale holdings · Showing the last successful update</p>}
        <h1 id="holdings-title">Total unrealized P/L</h1>
        <p className="total-figures"><strong className={pnlColor(amount)}>{amount}</strong>{' '}
          <span className={pnlColor(change)}>({change})</span></p>
      </div>
      {snapshot && <dl className="portfolio-values">
        <TotalValue label="Total invested" value={snapshot.Valuation?.InvestedCost} />
        <TotalValue label="Current value" value={snapshot.Valuation?.CurrentValue} />
      </dl>}
    </div>
    <div className="dashboard-body">
      <div className="dashboard-main">
        {children}
        <div className="holdings-content">
          <EquityRows snapshot={snapshot} refresh={refresh} />
          {snapshot && snapshot.Holdings.length > 0 && <PositionValues snapshot={snapshot} />}
        </div>
      </div>
      <PortfolioConversation persist={saveConversations} exampleHoldings={demo ? snapshot.Holdings : undefined}
        onSignInRequired={onSignInRequired}
        snapshotRevision={`${snapshot?.CapturedAt ?? ''}/${stale}`} />
    </div>
  </div>;
}
