import exampleData from '../../../../backend/internal/portfolio/example.json';
import type { Snapshot } from '../../api/angelOne';
import { Holdings } from './Holdings';

const exampleSnapshot = exampleData as Snapshot;

export function ExamplePortfolio() {
  return <Holdings snapshot={exampleSnapshot} />;
}
