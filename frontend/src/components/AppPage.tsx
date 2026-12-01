import type { ReactNode } from 'react';
import { Brand } from './Screen';

export function AppPage({ children, example = false, headerAction }: {
  children: ReactNode;
  example?: boolean;
  headerAction?: ReactNode;
}) {
  return <>
    <header className="app-header">
      <Brand />
      <nav aria-label="Portfolio navigation">
        <a className="header-link" href={example ? '#' : '#example'}>{example ? 'Back to account' : 'Explore example'}</a>
        {headerAction}
      </nav>
    </header>
    <main className="app-main" id="main-content">{children}</main>
  </>;
}
