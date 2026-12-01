import { useCallback, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import type { Snapshot } from '../../api/angelOne';
import { askPortfolioQuestion, ConversationSignInRequired, listConversations, loadConversation, type ConversationTurn as Turn } from '../../api/conversations';
import { ResearchReply } from './ResearchReply';
import { questionLimit, useConversationSpeech } from './useConversationSpeech';

const sampleQuestion = 'Which stocks are in this example?';
const secondQuestion = 'What does the snapshot time mean?';
const secondAnswer = 'It shows when the holdings and quotes were fetched. Each quote also has its own exchange last-trade time.';
const performanceQuestion = 'How is my portfolio performing?';
const staleAnswerWarning = 'Based on older holdings data.';
const turnTime = new Intl.DateTimeFormat('en-IN', { timeZone: 'Asia/Kolkata', hour: 'numeric', minute: 'numeric' });

function spokenAnswer(turn?: Turn) {
  const text = (turn?.reply?.voice_response || turn?.reply?.answer || turn?.answer)?.trim();
  // Older saved replies can lack a dedicated spoken answer.
  const answer = text && (Array.from(text).length <= 280 ? text : 'I’ve put the details in chat.');
  return answer && turn?.reply?.snapshot?.stale ? `${staleAnswerWarning} ${answer}` : answer;
}

interface Thread {
  id: string;
  title: string;
  date: string;
  turns: Turn[];
}

function Mic() {
  return <span className="mic-icon" aria-hidden="true"><i /></span>;
}

function MicWaveform({ levels }: { levels: number[] }) {
  return <div className="dictation-waveform" aria-hidden="true">
    {levels.map((level, index) => <i key={index} style={{ transform: `scaleY(${0.1 + level * 0.9})` }} />)}
  </div>;
}

function QuestionBubble({ text, stamp }: { text: string; stamp?: string }) {
  return <p className="question">
    <span className="question-meta"><strong>You</strong>{stamp && <time dateTime={stamp}>{turnTime.format(new Date(stamp))}</time>}</span>
    {text}
  </p>;
}

function ConversationTurns({ turns }: { turns: Turn[] }) {
  return turns.map((turn, index) => {
    const answer = turn.reply?.answer ?? turn.answer;
    const summary = turn.reply?.voice_response;
    const hasDetails = Boolean(answer && summary && answer.replace(/\s+/g, ' ').trim() !== summary);
    const paragraphs = answer?.split('\n\n').map((paragraph, index) => <p className="answer-paragraph" key={index}>{paragraph}</p>);
    const research = turn.reply?.research ?? turn.research;
    const snapshot = turn.reply?.snapshot;
    return <div className="turn" key={index}>
      <QuestionBubble text={turn.question} stamp={turn.createdAt} />
      {(answer || research) && <div className="answer"><strong>Portfolio Lens</strong>
        {hasDetails ? <>
          <p className="answer-paragraph">{summary}</p>
          <details className="answer-details">
            <summary>Read full answer</summary>
            {paragraphs}
          </details>
        </> : paragraphs}
        {snapshot?.stale && <small className="conversation-info">{staleAnswerWarning}</small>}
        {turn.reply?.sources?.map(source => <p key={source.url}><a href={source.url} target="_blank" rel="noreferrer">{source.title}</a></p>)}
        {research && <ResearchReply result={research} hasAnswer={Boolean(answer)} />}
      </div>}
    </div>;
  });
}

export function PortfolioConversation({ exampleHoldings, snapshotRevision, persist = false, onSignInRequired }: {
  persist?: boolean;
  exampleHoldings?: Snapshot['Holdings'];
  snapshotRevision: string;
  onSignInRequired?: () => void;
}) {
  const demo = exampleHoldings !== undefined;
  const sampleAnswer = exampleHoldings?.length
    ? exampleHoldings.map(({ Instrument, Quantity }) => `${Instrument.Symbol}: ${Quantity} shares.`).join(' ')
    : 'The example has no equity holdings.';
  const heading = useRef<HTMLHeadingElement>(null);
  const askButton = useRef<HTMLButtonElement>(null);
  const holdingsScroll = useRef(0);
  const field = useRef<HTMLInputElement>(null);
  const dictateButton = useRef<HTMLButtonElement>(null);
  const cancelRecordingButton = useRef<HTMLButtonElement>(null);
  const voiceButton = useRef<HTMLButtonElement>(null);
  const endVoiceButton = useRef<HTMLButtonElement>(null);
  const voiceContext = useRef<AudioContext>(null);
  const submitVoice = useRef<(question: string) => Promise<Turn | undefined>>(null);
  const messages = useRef<HTMLDivElement>(null);
  const questionRequest = useRef<AbortController>(null);
  const nextId = useRef(3);
  const pendingSave = useRef<{ threadID: string; turnID: string; question: string } | null>(null);
  const historyRequest = useRef<AbortController>(null);
  const [storedHistory, setStoredHistory] = useState<Array<Omit<Thread, 'turns'>>>([]);
  const [historyError, setHistoryError] = useState('');
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyAttempt, setHistoryAttempt] = useState(0);
  const [threads, setThreads] = useState<Thread[]>(() => demo ? [
    { id: '1', title: sampleQuestion, date: '27 Nov 2026', turns: [{ question: sampleQuestion, answer: sampleAnswer }] },
    { id: '2', title: secondQuestion, date: '26 Nov 2026', turns: [{ question: secondQuestion, answer: secondAnswer }] },
  ] : []);
  const [current, setCurrent] = useState<string>();
  const [viewedThread, setViewedThread] = useState<Thread>();
  const [mode, setMode] = useState<'closed' | 'thread' | 'history' | 'transcript'>('closed');
  const [draft, setDraft] = useState('');
  const [hint, setHint] = useState('');
  const [voiceActive, setVoiceActive] = useState(false);
  const speech = useConversationSpeech(setHint);
  const capturing = speech.activity === 'opening' || speech.activity === 'recording' || speech.activity === 'transcribing';
  const stopSpeech = speech.stop;
  const [pendingQuestion, setPendingQuestion] = useState<{ text: string; stamp: string }>();
  const questionPending = Boolean(pendingQuestion);
  const appTurn = questionPending || speech.activity === 'transcribing' || speech.activity === 'preparing' || speech.activity === 'playing';
  const voiceStatus = questionPending ? 'Checking your question…' : speech.activity === 'recording'
    ? (speech.manualVoice ? 'Automatic pause detection unavailable. Use Send now after speaking.'
      : speech.pausing ? 'Pause detected. Sending soon…' : speech.heardSpeech ? 'Speech detected. Pause to send.' : hint || 'Listening for speech…')
    : speech.activity === 'playing' ? 'Speaking. Mic off.' : hint || 'Getting ready…';
  const thread = threads.find(item => item.id === current);
  const lastTurn = thread?.turns.at(-1);
  const latestAnswer = spokenAnswer(lastTurn);
  const isHistory = mode === 'history';
  const historyListScroll = useRef(0);
  const historyList = useRef<HTMLDivElement>(null);
  const prompts = demo ? [performanceQuestion, 'Show my sector exposure', 'How much have I invested?', sampleQuestion, 'News for ARBOR']
    : [performanceQuestion, 'Show my stock exposure', 'How much have I invested?', "What's my portfolio worth?"];

  useEffect(() => () => {
    questionRequest.current?.abort();
    historyRequest.current?.abort();
  }, []);

  const closeVoiceContext = useCallback(() => {
    const context = voiceContext.current;
    voiceContext.current = null;
    if (context) void context.close().catch(() => {});
  }, []);

  useLayoutEffect(() => closeVoiceContext, [closeVoiceContext]);

  const endVoice = useCallback(() => {
    stopSpeech();
    closeVoiceContext();
    setVoiceActive(false);
  }, [closeVoiceContext, stopSpeech]);

  useEffect(() => {
    if (!voiceActive) return;
    function leave() {
      endVoice();
      setHint('Voice ended when you left the tab.');
    }
    function onVisibilityChange() {
      if (document.hidden) leave();
    }
    document.addEventListener('visibilitychange', onVisibilityChange);
    window.addEventListener('pagehide', leave);
    endVoiceButton.current?.focus({ preventScroll: true });
    return () => {
      document.removeEventListener('visibilitychange', onVisibilityChange);
      window.removeEventListener('pagehide', leave);
    };
  }, [voiceActive, endVoice]);

  useLayoutEffect(() => {
    if (voiceContext.current) {
      endVoice();
      setHint('Holdings changed. Start voice again.');
    } else if (stopSpeech()) setHint('Holdings changed.');
    pendingSave.current = null;
    const request = questionRequest.current;
    if (!request) return;
    request.abort();
    questionRequest.current = null;
    setPendingQuestion(undefined);
    setHint('Holdings changed. Send the question again.');
  }, [snapshotRevision, stopSpeech, endVoice]);

  useEffect(() => {
    if (!persist || !isHistory) return;
    const request = new AbortController();
    setHistoryError('');
    setHistoryLoading(true);
    void listConversations(request.signal).then(items => {
      if (!request.signal.aborted) setStoredHistory(items.map(({ id, title, updatedAt }) => ({
        id, title, date: new Date(updatedAt).toLocaleString('en-IN', {
          timeZone: 'Asia/Kolkata', day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: 'numeric',
        }),
      })));
    }).catch((error: unknown) => {
      if (request.signal.aborted) return;
      if (error instanceof ConversationSignInRequired && onSignInRequired) onSignInRequired();
      else setHistoryError('Could not load conversation history.');
    }).finally(() => {
      if (!request.signal.aborted) setHistoryLoading(false);
    });
    return () => { request.abort(); historyRequest.current?.abort(); };
  }, [persist, isHistory, historyAttempt, onSignInRequired]);

  useEffect(() => {
    if (!voiceActive && mode !== 'closed' && !(isHistory && viewedThread)) heading.current?.focus({ preventScroll: true });
  }, [mode, isHistory, viewedThread, voiceActive]);

  useEffect(() => {
    if (capturing && !voiceActive) cancelRecordingButton.current?.focus({ preventScroll: true });
  }, [capturing, voiceActive]);

  useLayoutEffect(() => {
    window.scrollTo({ top: mode === 'closed' ? holdingsScroll.current : 0, behavior: 'instant' });
    if (mode === 'history' && viewedThread) {
      if (historyList.current) {
        historyList.current.scrollTop = historyListScroll.current;
        historyList.current.querySelector<HTMLButtonElement>(`[data-thread-id="${viewedThread.id}"]`)?.focus({ preventScroll: true });
      }
    }
  }, [mode, viewedThread]);

  useEffect(() => {
    if (mode === 'thread' && messages.current) {
      messages.current.scrollTop = thread || questionPending ? messages.current.scrollHeight : 0;
    }
  }, [mode, thread, questionPending]);

  function open(target: 'thread' | 'history') {
    holdingsScroll.current = window.scrollY;
    setMode(target);
  }

  function close() {
    cancelQuestion();
    setViewedThread(undefined);
    setMode('closed');
    requestAnimationFrame(() => askButton.current?.focus({ preventScroll: true }));
  }

  function newConversation() {
    cancelQuestion();
    setCurrent(undefined);
    pendingSave.current = null;
    setViewedThread(undefined);
    setDraft('');
    setHint('');
    setMode('thread');
  }

  function cancelQuestion() {
    endVoice();
    questionRequest.current?.abort();
    questionRequest.current = null;
    setPendingQuestion(undefined);
    setHint('');
  }

  async function openTranscript(item: Omit<Thread, 'turns'>) {
    historyListScroll.current = historyList.current?.scrollTop ?? 0;
    if (!persist) {
      setViewedThread(threads.find(thread => thread.id === item.id));
      setMode('transcript');
      return;
    }
    historyRequest.current?.abort();
    const request = new AbortController();
    historyRequest.current = request;
    setHistoryError('');
    try {
      const turns = await loadConversation(item.id, request.signal);
      if (request.signal.aborted) return;
      setViewedThread({ ...item, turns });
      setMode('transcript');
    } catch (error) {
      if (request.signal.aborted) return;
      if (error instanceof ConversationSignInRequired && onSignInRequired) onSignInRequired();
      else setHistoryError('Could not open this conversation. Select it again to retry.');
    }
  }

  function continueConversation(item: Thread) {
    if (current !== item.id) {
      setDraft('');
      pendingSave.current = null;
    }
    setThreads(previous => [item, ...previous.filter(thread => thread.id !== item.id)]);
    setCurrent(item.id);
    setViewedThread(undefined);
    setMode('thread');
  }

  async function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (capturing || voiceActive) return;
    await sendQuestion(draft.trim());
  }

  async function sendQuestion(question: string, fromVoice = false) {
    if (!question || questionRequest.current) return;
    speech.stop();
    const request = new AbortController();
    questionRequest.current = request;
    setPendingQuestion({ text: question, stamp: new Date().toISOString() });
    setHint('');
    let turn: Turn;
    let id = current;
    try {
      const previousSymbol = lastTurn?.reply?.stockSymbol ?? (lastTurn?.reply?.research ?? lastTurn?.research)?.symbol;
      const previous = pendingSave.current;
      const save = persist ? (previous?.question === question && (!id || id === previous.threadID) ? previous : {
        threadID: id ?? previous?.threadID ?? crypto.randomUUID(), turnID: crypto.randomUUID(), question,
      }) : null;
      pendingSave.current = save;
      turn = await askPortfolioQuestion(question, {
        previousSymbol,
        voice: fromVoice,
        awaitingHorizon: lastTurn?.reply?.awaitingHorizon,
        awaitingStock: lastTurn?.reply?.awaitingStock,
        suggestedStock: lastTurn?.reply?.suggestedStock,
        newsConfirmation: lastTurn?.reply?.newsConfirmation,
      }, demo, save, request.signal);
      if (request.signal.aborted) return;
      id = save?.threadID ?? id;
      pendingSave.current = null;
    } catch (error) {
      if (request.signal.aborted) return;
      if (fromVoice) setDraft(existing => existing.trim() ? existing : question);
      if (error instanceof ConversationSignInRequired && onSignInRequired) onSignInRequired();
      else setHint(error instanceof Error ? error.message : 'Could not send this message.');
      return;
    } finally {
      if (questionRequest.current === request) {
        questionRequest.current = null;
        setPendingQuestion(undefined);
      }
    }
    if (thread) {
      setThreads(previous => [{ ...thread, date: 'This visit', turns: [...thread.turns, turn] }, ...previous.filter(item => item.id !== thread.id)]);
    } else {
      const threadID = id ?? String(nextId.current++);
      setThreads(previous => [{ id: threadID, title: question, date: 'This visit', turns: [turn] }, ...previous]);
      setCurrent(threadID);
    }
    if (!fromVoice) setDraft('');
    setHint('');
    return turn;
  }

  useLayoutEffect(() => {
    submitVoice.current = question => sendQuestion(question, true);
  });

  function listenForVoice(context: AudioContext, notice?: string) {
    if (voiceContext.current !== context) return;
    if (document.hidden || !document.hasFocus()) {
      endVoice();
      setHint('Voice ended when you left the tab.');
      return;
    }
    const onFailure = () => {
      if (voiceContext.current === context) endVoice();
    };
    void speech.record(async question => {
      if (voiceContext.current !== context) return;
      const turn = await submitVoice.current?.(question);
      if (voiceContext.current !== context) return;
      if (!turn) {
        endVoice();
        return;
      }
      const answer = spokenAnswer(turn);
      if (!answer) {
        listenForVoice(context);
        return;
      }
      void speech.playAnswer(answer, { context, onEnd: () => listenForVoice(context), onFailure });
    }, { context, notice, onFailure, onEmpty: message => listenForVoice(context, message) });
  }

  function startVoice(fresh = false) {
    if (capturing || questionRequest.current || voiceContext.current) return;
    if (fresh) {
      holdingsScroll.current = window.scrollY;
      newConversation();
    }
    try {
      const context = new AudioContext();
      voiceContext.current = context;
      setVoiceActive(true);
      listenForVoice(context);
    } catch {
      endVoice();
      setHint('Voice is unavailable in this browser. You can type your question.');
    }
  }

  function returnToChat() {
    endVoice();
    setHint('');
    requestAnimationFrame(() => voiceButton.current?.focus({ preventScroll: true }));
  }

  function acceptDictation(transcript: string, submit = false) {
    const question = [draft.trim(), transcript].filter(Boolean).join(' ');
    if (question.length > questionLimit) {
      setHint('The combined question is too long. Shorten your draft and try again.');
      requestAnimationFrame(() => field.current?.focus({ preventScroll: true }));
      return;
    }
    setDraft(question);
    if (submit) void sendQuestion(question);
    else requestAnimationFrame(() => field.current?.focus({ preventScroll: true }));
  }

  function startDictation() {
    if (capturing || questionRequest.current) return;
    if (mode === 'closed') open('thread');
    void speech.record(acceptDictation);
  }

  function cancelDictation() {
    stopSpeech();
    setHint('');
    requestAnimationFrame(() => dictateButton.current?.focus({ preventScroll: true }));
  }

  if (mode === 'transcript' && viewedThread) return <section className="conversation-transcript" aria-labelledby="conversation-title" onKeyDown={event => {
    if (event.key === 'Escape') setMode('history');
  }}>
    <div className="conversation-nav">
      <button className="secondary-button" type="button" onClick={() => setMode('history')}>← Back to history</button>
      <button type="button" onClick={() => continueConversation(viewedThread)}>Continue conversation</button>
    </div>
    <h1 id="conversation-title" ref={heading} tabIndex={-1}>{viewedThread.title}</h1>
    <small>{viewedThread.date}</small>
    <div className="conversation-scroll turn-list" tabIndex={0} role="region" aria-label="Conversation transcript">
      <ConversationTurns turns={viewedThread.turns} />
    </div>
  </section>;

  return <div className="conversation-dock">
    <div className="ask-bar" hidden={mode !== 'closed'}>
      <button ref={askButton} className="ask-entry" type="button" onClick={() => open('thread')}>{thread ? 'Continue conversation' : 'Ask about my portfolio'}</button>
      <button className="icon-button" type="button" onClick={startDictation} aria-label="Dictate a question"><Mic /></button>
      <button className="secondary-button voice-mode-entry" type="button" onClick={() => startVoice(true)} aria-label="Start a new voice conversation">Voice</button>
      <button className="text-button history-entry" type="button" onClick={() => open('history')}>History</button>
    </div>
    {mode !== 'closed' && <section className={isHistory ? 'conversation conversation-history' : 'conversation'} aria-labelledby="conversation-title" onKeyDown={event => {
      if (event.key !== 'Escape') return;
      if (voiceActive) returnToChat();
      else if (capturing) cancelDictation();
      else close();
    }}>
      <div className="conversation-top">
        <h1 id="conversation-title" ref={heading} tabIndex={-1}>{isHistory ? 'Conversation history' : 'Portfolio conversation'}</h1>
        <button className="text-button" type="button" onClick={close}>Back to holdings</button>
      </div>
      <div className="conversation-nav">
        <button className="secondary-button" type="button" onClick={() => {
          newConversation();
          heading.current?.focus({ preventScroll: true });
        }}>New conversation</button>
        <button className="text-button" type="button" onClick={() => {
          cancelQuestion();
          setViewedThread(undefined);
          setMode(isHistory ? 'thread' : 'history');
        }}>{isHistory ? 'Current conversation' : 'History'}</button>
      </div>
      {isHistory ? <div ref={historyList} className="conversation-scroll" tabIndex={0} role="region" aria-label="Past conversations">
        {historyError && <p className="message error" role="alert">{historyError} <button className="text-button" type="button" onClick={() => setHistoryAttempt(attempt => attempt + 1)}>Retry</button></p>}
        {historyLoading && <p role="status">Loading conversations…</p>}
        {(persist ? storedHistory : threads).length === 0 && !historyError && !historyLoading && <p className="conversation-info">{persist ? 'No saved conversations.' : 'No conversations this visit.'}</p>}
        <ul className="thread-list">{(persist ? storedHistory : threads).map(item => <li key={item.id}>
          <button type="button" data-thread-id={item.id} onClick={() => void openTranscript(item)}>
            <strong>{item.title}</strong><small>{item.date}</small>
          </button>
        </li>)}</ul>
      </div> : <>
        <div ref={messages} className="conversation-scroll turn-list" tabIndex={0} role="log" aria-label="Conversation messages">
          {(demo || !thread) && <div className="prompt-list">{prompts.map(question =>
            <button key={question} type="button" className="secondary-button" disabled={questionPending || capturing || voiceActive} onClick={() => {
              speech.stop();
              setDraft(question);
              setHint('');
              field.current?.focus({ preventScroll: true });
            }}>{question}</button>
          )}</div>}
          {thread && <ConversationTurns turns={thread.turns} />}
          {pendingQuestion && <QuestionBubble text={pendingQuestion.text} stamp={pendingQuestion.stamp} />}
          {questionPending && <div className="answer-pending" role="status">
            Checking your question
            <span className="answer-pending-dots" aria-hidden="true"><i /><i /><i /></span>
          </div>}
        </div>
        <form className="conversation-form" onSubmit={send}>
          {voiceActive ? <div className="voice-mode" data-phase={speech.activity ?? 'waiting'}>
            <span className="voice-mode-mic"><Mic /></span>
            <div className="voice-mode-state">
              <strong>{appTurn ? 'App’s turn' : 'Your turn'}</strong>
              <small role="status">{voiceStatus}</small>
              {speech.activity === 'recording' && <MicWaveform levels={speech.waveform} />}
            </div>
            {speech.activity === 'recording' && <button type="button" className="text-button voice-send-turn" onClick={() => speech.done()}>Send now</button>}
            <button ref={endVoiceButton} type="button" className="secondary-button" onClick={returnToChat}>End voice</button>
          </div> : capturing ? <div className="composer dictation-composer">
            <button ref={cancelRecordingButton} type="button" className="icon-button dictation-neutral" aria-label="Cancel recording" title="Cancel recording" onClick={cancelDictation}>
              <span className="dictation-cancel" aria-hidden="true" />
            </button>
            <div className="dictation-meter">
              {speech.activity === 'recording' ? <>
                <span className="dictation-status" role="status">Recording</span>
                <MicWaveform levels={speech.waveform} />
              </> : <span className="dictation-status" role="status">{hint}</span>}
            </div>
            <button type="button" className="icon-button dictation-neutral" disabled={speech.activity !== 'recording'} aria-label="Stop recording and edit" title="Stop recording and edit" onClick={() => speech.done()}>
              <span className="dictation-stop" aria-hidden="true" />
            </button>
            <button type="button" className="icon-button" disabled={speech.activity !== 'recording'} aria-label="Send recording" title="Send recording" onClick={() => speech.done(transcript => acceptDictation(transcript, true))}>
              <span className="dictation-send" aria-hidden="true">↑</span>
            </button>
          </div> : <div className="composer">
            <input aria-label="Your question" placeholder="Type a question" ref={field} value={draft} onChange={event => setDraft(event.target.value)}
              readOnly={questionPending} maxLength={questionLimit} />
            <button ref={dictateButton} type="button" className="icon-button" disabled={questionPending} aria-label="Dictate a question" title="Dictate a question" onClick={startDictation}><Mic /></button>
            <button ref={voiceButton} type="button" className="secondary-button voice-mode-entry" disabled={questionPending} aria-label="Start voice mode" onClick={() => startVoice()}>Voice</button>
            <button type="submit" disabled={!draft.trim() || questionPending}>Send</button>
          </div>}
          {!voiceActive && !capturing && latestAnswer && <div className="conversation-voice">
            {speech.activity ? <button type="button" className="text-button" onClick={() => {
              stopSpeech();
              setHint('');
            }}>Stop playback</button> : <button type="button" className="text-button" disabled={questionPending} onClick={() => void speech.playAnswer(latestAnswer)}>
              Listen to latest answer
            </button>}
          </div>}
          {!voiceActive && !capturing && hint && <small role="status">{hint}</small>}
        </form>
      </>}
    </section>}
  </div>;
}
