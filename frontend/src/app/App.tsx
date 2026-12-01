import { useEffect, useState } from 'react';
import { ConnectionStatus } from '../components/ConnectionStatus';
import { changeScreen } from './changeScreen';
import { AppPage } from '../components/AppPage';
import { AccountConnection } from '../features/portfolio/AccountConnection';
import { ExamplePortfolio } from '../features/portfolio/ExamplePortfolio';

export function App() {
  const [example, setExample] = useState(window.location.hash === '#example');
  useEffect(() => {
    let destination = window.location.hash;
    const update = () => {
      const hash = window.location.hash;
      const next = hash === '#example';
      const changed = next !== (destination === '#example');
      destination = hash;
      if (changed) void changeScreen(next ? 'forward' : 'back', () => setExample(next));
    };
    window.addEventListener('hashchange', update);
    return () => window.removeEventListener('hashchange', update);
  }, []);

  return <div className="app-shell">
    {example ? <AppPage example><ExamplePortfolio /></AppPage> : <AccountConnection />}
    <footer className="app-footer">Portfolio Lens {!example && <ConnectionStatus />}</footer>
  </div>;
}
