import type { ResearchResult } from '../../api/research';

const sourceStatus: Record<ResearchResult['sources'][number]['status'], string> = {
  checked: 'Checked',
  unavailable: 'Unavailable',
  reference: 'Reference',
  not_configured: 'Unavailable',
};

const publicationTime = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata', dateStyle: 'medium', timeStyle: 'short',
});

export function ResearchReply({ result, hasAnswer }: { result: ResearchResult; hasAnswer: boolean }) {
  const dates = result.fromDate === result.toDate ? result.toDate : `${result.fromDate} to ${result.toDate}`;
  const first = result.evidence[0];
  const status = result.sources.some(source => source.status === 'checked') || result.demo
    ? `I couldn’t find a dated update for ${result.symbol} in the sources I checked for that period.`
    : `I couldn’t check recent publications for ${result.symbol}.`;
  const sources = first ? result.evidence : result.sources;
  return <>
    {!hasAnswer && <p>{first ? `${first.source} reported “${first.title}”` : status}</p>}
    {sources.length > 0 && <details className="reply-sources">
      <summary>Sources</summary>
      <small>{result.demo ? 'Fictional example' : result.symbol} · {dates}</small>
      {first ? <ul>{result.evidence.map((item, index) => <li key={item.url ?? index}>
        {item.url ? <a href={item.url} target="_blank" rel="noreferrer">{item.title}</a> : item.title}
        <small>{item.source} · <time dateTime={item.publishedAt ?? item.publishedDate}>
          {item.publishedAt ? publicationTime.format(new Date(item.publishedAt)) : item.publishedDate}
        </time>{item.dateEstimated && ' · Estimated date'}</small>
      </li>)}</ul> : <ul>{result.sources.map(source => <li key={source.name}>
        {source.status === 'reference' || source.status === 'checked'
          ? <a href={source.url} target="_blank" rel="noreferrer">{source.name}</a> : source.name}
        <small>{sourceStatus[source.status]}</small>
      </li>)}</ul>}
    </details>}
  </>;
}
