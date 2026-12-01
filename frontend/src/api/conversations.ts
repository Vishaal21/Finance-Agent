import type { ResearchResult } from './research';

export interface ConversationTurn {
  question: string;
  createdAt?: string;
  answer?: string;
  research?: ResearchResult;
  reply?: QuestionReply;
}

interface QuestionReply {
  voice_response?: string;
  answer?: string;
  research?: ResearchResult;
  snapshot?: { origin: string; capturedAt: string; stale: boolean };
  sources?: { title: string; url: string }[];
  stockSymbol?: string;
  awaitingHorizon?: boolean;
  awaitingStock?: boolean;
  suggestedStock?: string;
  newsConfirmation?: StockNewsConfirmation;
}

interface StockNewsConfirmation {
  symbol: string;
  date?: string;
}

export interface SavedConversation {
  id: string;
  title: string;
  updatedAt: string;
}

const endpoint = '/api/account/conversations';

export class ConversationSignInRequired extends Error {}

async function read<T>(path: string, signal: AbortSignal): Promise<T> {
  const response = await fetch(path, { signal, cache: 'no-store' });
  if (response.status === 401) throw new ConversationSignInRequired();
  if (!response.ok) throw new Error('Conversation history is unavailable.');
  return response.json() as Promise<T>;
}

export function listConversations(signal: AbortSignal) {
  return read<SavedConversation[]>(endpoint, signal);
}

export function loadConversation(id: string, signal: AbortSignal) {
  return read<ConversationTurn[]>(`${endpoint}/${encodeURIComponent(id)}`, signal);
}

export async function askPortfolioQuestion(question: string, context: { previousSymbol?: string; awaitingHorizon?: boolean; awaitingStock?: boolean; suggestedStock?: string; newsConfirmation?: StockNewsConfirmation; voice?: boolean }, example: boolean,
  savedTurn: { threadID: string; turnID: string } | null, signal: AbortSignal): Promise<ConversationTurn> {
  const createdAt = new Date().toISOString();
  const path = savedTurn ? `${endpoint}/${savedTurn.threadID}/turns/${savedTurn.turnID}` : '/api/questions';
  const response = await fetch(path, {
    method: 'POST',
    signal,
    cache: 'no-store',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ question, ...context, example }),
  });
  if (savedTurn && response.status === 401) throw new ConversationSignInRequired();
  if (!response.ok) throw new Error('Could not answer this question. Send it again to retry.');
  return savedTurn ? await response.json() as ConversationTurn : { question, createdAt, reply: await response.json() as QuestionReply };
}
