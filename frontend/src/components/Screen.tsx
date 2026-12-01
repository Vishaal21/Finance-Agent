import type { ReactNode } from 'react';

const screenCopy = {
  account: { label: 'Your account', headline: 'See your portfolio clearly.', detail: 'See what you hold, when prices were last updated, and what information is missing.' },
  setup: { label: 'Broker credentials', headline: 'Link your Angel One account.', detail: 'Save your client code and SmartAPI key once. You’ll use your broker PIN and a fresh code to connect.' },
  connect: { label: 'Broker verification', headline: 'Open your holdings.', detail: 'Use the current six-digit code from your authenticator app to start an Angel One session.' },
};

export function Brand() {
  return <span className="brand"><span className="brand-mark" aria-hidden="true"><i /><i /><i /></span>Portfolio Lens</span>;
}

export function EquityOrbit() {
  return <div className="equity-orbit" aria-hidden="true">
    <div className="orbit-track"><i /></div>
    <div className="rupee-disc">₹</div>
  </div>;
}

export function Screen({ stage, title, children, actions }: {
  stage: keyof typeof screenCopy;
  title: string;
  children: ReactNode;
  actions?: ReactNode;
}) {
  const copy = screenCopy[stage];

  return <section key={stage} className="onboarding" aria-labelledby="screen-title">
    <div className="onboarding-art">
      <EquityOrbit />
      <div className="art-copy">
        <p className="eyebrow">Indian equity portfolios</p>
        <p className="art-title">{copy.headline}</p>
        <p className="art-detail">{copy.detail}</p>
      </div>

    </div>
    <div className="setup-workspace">
      <ol className="step-strip" aria-label="Portfolio setup steps">
        {([['account', 'Account'], ['setup', 'Credentials'], ['connect', 'Verify']] as const).map(([key, label]) =>
          <li key={key} aria-current={stage === key ? 'step' : undefined}>{label}</li>)}
      </ol>
      <div key={title} className="onboarding-main">
      <div className="screen-label"><span aria-hidden="true" />{copy.label}</div>
      <h1 id="screen-title">{title}</h1>
      {children}
      {actions && <div className="screen-actions">{actions}</div>}
      </div>
    </div>
  </section>;
}
