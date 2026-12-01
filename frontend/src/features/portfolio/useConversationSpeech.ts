import { useCallback, useLayoutEffect, useRef, useState } from 'react';
import { transcribeRecording } from '../../api/transcription';
import { createSpeechClassifier } from './speechClassifier';
import { speechInput } from './speechInput';
import { voiceEndpoint } from './voiceEndpoint';

export const questionLimit = 500;
const captureLimit = 20000;
const voiceCaptureLimit = 40000;
const recordingByteLimit = 8 << 20;
const quietWaveform = Array<number>(27).fill(0);
type TranscriptHandler = (transcript: string) => void;

function recordingWav(blocks: Int16Array[], rate: number, gain: number, { start, end }: { start: number; end: number }) {
  const size = (end - start) * 2;
  const header = new DataView(new ArrayBuffer(44));
  header.setUint32(0, 0x52494646); // RIFF
  header.setUint32(4, 36 + size, true);
  header.setUint32(8, 0x57415645); // WAVE
  header.setUint32(12, 0x666d7420); // fmt
  header.setUint32(16, 16, true);
  header.setUint16(20, 1, true); // PCM
  header.setUint16(22, 1, true); // Mono
  header.setUint32(24, rate, true);
  header.setUint32(28, rate * 2, true);
  header.setUint16(32, 2, true);
  header.setUint16(34, 16, true);
  header.setUint32(36, 0x64617461); // data
  header.setUint32(40, size, true);
  const pcm = new DataView(new ArrayBuffer(size));
  let offset = 0;
  let position = 0;
  for (const block of blocks) {
    const from = Math.max(0, start - position);
    const to = Math.min(block.length, end - position);
    for (let i = from; i < to; i++) {
      pcm.setInt16(offset, Math.max(-32768, Math.min(32767, Math.round(block[i] * gain))), true);
      offset += 2;
    }
    position += block.length;
    if (position >= end) break;
  }
  return new Blob([header, pcm], { type: 'audio/wav' });
}

export function useConversationSpeech(setHint: (hint: string) => void) {
  const [activity, setActivity] = useState<'opening' | 'recording' | 'transcribing' | 'preparing' | 'playing' | null>(null);
  const [waveform, setWaveform] = useState(quietWaveform);
  const [heardSpeech, setHeardSpeech] = useState(false);
  const [pausing, setPausing] = useState(false);
  const [manualVoice, setManualVoice] = useState(false);
  const active = useRef<(() => void) | null>(null);
  const finishRecording = useRef<((onTranscript?: TranscriptHandler, manual?: boolean) => void) | null>(null);

  const cancel = useCallback(() => {
    const abort = active.current;
    active.current = null;
    finishRecording.current = null;
    abort?.();
    return Boolean(abort);
  }, []);

  useLayoutEffect(() => () => { cancel(); }, [cancel]);

  const stop = useCallback(() => {
    const wasActive = cancel();
    setActivity(null);
    setWaveform(quietWaveform);
    setHeardSpeech(false);
    setPausing(false);
    setManualVoice(false);
    return wasActive;
  }, [cancel]);

  async function record(onTranscript: TranscriptHandler, voice?: {
    context: AudioContext;
    notice?: string;
    onEmpty: (notice: string) => void;
    onFailure: () => void;
  }) {
    stop();
    if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia || typeof AudioWorkletNode !== 'function') {
      setHint('Recording requires a supported browser on HTTPS or localhost. You can type your question.');
      voice?.onFailure();
      return;
    }

    const request = new AbortController();
    let stream: MediaStream | undefined;
    let context: AudioContext | undefined;
    let source: MediaStreamAudioSourceNode | undefined;
    let capture: AudioWorkletNode | undefined;
    let limitTimer: number | undefined;
    let flushTimer: number | undefined;
    let classifier: Awaited<ReturnType<typeof createSpeechClassifier>> | undefined;
    let recordingEnded = false;
    let completed = onTranscript;

    function stopMicrophone() {
      for (const track of stream?.getTracks() ?? []) {
        track.removeEventListener('ended', onTrackEnded);
        track.stop();
      }
      stream = undefined;
    }
    function releaseCapture() {
      recordingEnded = true;
      stopMicrophone();
      classifier?.dispose();
      classifier = undefined;
      window.clearTimeout(limitTimer);
      window.clearTimeout(flushTimer);
      capture?.port.close();
      capture?.disconnect();
      source?.disconnect();
      capture = undefined;
      source = undefined;
      if (!voice && context && context.state !== 'closed') void context.close().catch(() => {});
      context = undefined;
    }
    function abort() {
      request.abort();
      releaseCapture();
      document.removeEventListener('visibilitychange', onVisibilityChange);
      window.removeEventListener('blur', onBlur);
      window.removeEventListener('pagehide', interrupt);
    }
    function finish(hint: string, transcript?: string) {
      if (active.current !== abort) return;
      stop();
      setHint(hint);
      if (transcript) completed(transcript);
      else voice?.onFailure();
    }
    function emptyTurn(notice: string) {
      if (active.current !== abort) return;
      if (voice) {
        stop();
        voice.onEmpty(notice);
      } else finish(notice);
    }
    function interrupt() {
      finish('Recording canceled when you left the tab.');
    }
    function onVisibilityChange() {
      if (document.hidden) interrupt();
    }
    function onBlur() {
      // The microphone permission prompt can take focus during setup.
      if (finishRecording.current) interrupt();
    }
    function onTrackEnded() {
      finish('Microphone access ended. Try again or type your question.');
    }
    active.current = abort;
    document.addEventListener('visibilitychange', onVisibilityChange);
    window.addEventListener('blur', onBlur);
    window.addEventListener('pagehide', interrupt);
    setActivity('opening');
    setHint('Waiting for microphone access…');

    try {
      context = voice?.context ?? new AudioContext();
      let scoreSpeech: ((frame: Float32Array) => Promise<number>) | undefined;
      const prepareDetector = voice
        ? import('./sileroSpeech').then(({ createSileroSpeech }) => createSileroSpeech())
          .then(score => { scoreSpeech = score; }).catch(() => {})
        : createSpeechClassifier(context.sampleRate).then(value => {
          if (recordingEnded) value.dispose();
          else classifier = value;
        }).catch(() => {});
      await Promise.all([context.resume(), context.audioWorklet.addModule('/speech-capture.js'), prepareDetector]);
      if (request.signal.aborted) return;
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: !voice },
      });
      if (request.signal.aborted || !context) {
        stopMicrophone();
        return;
      }
      if (document.hidden || !document.hasFocus()) {
        interrupt();
        return;
      }
      const track = stream.getAudioTracks()[0];
      if (!track) throw new Error('No microphone track');
      track.addEventListener('ended', onTrackEnded);
      source = context.createMediaStreamSource(stream);
      capture = new AudioWorkletNode(context, 'speech-capture', { channelCount: 1, channelCountMode: 'explicit' });
      source.connect(capture).connect(context.destination);
      const rate = context.sampleRate;
      const blocks: Int16Array[] = [];
      const input = speechInput(rate);
      const endpoint = voice ? voiceEndpoint(rate) : undefined;
      const pendingFrames: Float32Array[] = [];
      let scoring = false;
      let speechDetected = false;
      let pauseDetected = false;
      let manualSubmission = false;

      function useManualVoice() {
        scoreSpeech = undefined;
        pendingFrames.length = 0;
        setPausing(false);
        setManualVoice(true);
      }

      async function scoreFrames() {
        const score = scoreSpeech;
        if (!endpoint || !score || scoring) return;
        scoring = true;
        try {
          while (finishRecording.current && !recordingEnded && pendingFrames.length) {
            const probability = await score(pendingFrames.shift()!);
            if (scoreSpeech !== score || !finishRecording.current || recordingEnded) return;
            endpoint.score(probability);
            if (!speechDetected && endpoint.heard) {
              speechDetected = true;
              setHeardSpeech(true);
            }
            if (pauseDetected !== endpoint.pausing) {
              pauseDetected = endpoint.pausing;
              setPausing(pauseDetected);
            }
            if (endpoint.ready) done();
          }
        } catch {
          if (!recordingEnded && finishRecording.current) useManualVoice();
        } finally {
          scoring = false;
          if (!finishRecording.current || recordingEnded) pendingFrames.length = 0;
        }
      }

      async function finalize() {
        if (recordingEnded || request.signal.aborted) return;
        releaseCapture();
        pendingFrames.length = 0;
        const heard = endpoint ? endpoint.heard || (manualSubmission && input.heard) : input.heard;
        if (!heard) {
          emptyTurn('No speech detected. Speak when ready.');
          return;
        }
        try {
          const bounds = endpoint
            ? { start: endpoint.heard ? endpoint.clipStart : 0, end: Math.round(input.elapsed * rate) }
            : input.clip;
          const wav = recordingWav(blocks, rate, input.heard ? input.gain : 1, bounds);
          const transcript = await transcribeRecording(wav, request.signal);
          if (request.signal.aborted) return;
          const filler = /^(?:\s*(?:um+|uh+|so|basically|well)[,.!?]*)+$/i;
          if (!transcript || filler.test(transcript)) emptyTurn('I couldn’t make out a question. Please try again.');
          else if (transcript.length > questionLimit) emptyTurn('The question was too long. Try asking a shorter one.');
          else finish('', transcript);
        } catch (error) {
          if (!request.signal.aborted) finish(error instanceof Error && error.message && !(error instanceof TypeError)
            ? error.message : 'Could not transcribe the recording. Try again or type your question.');
        }
      }
      capture.port.onmessage = (event: MessageEvent<Int16Array | 'finished'>) => {
        if (event.data === 'finished') {
          void finalize();
          return;
        }
        blocks.push(event.data);
        input.push(event.data, classifier?.isVoice);
        if (!voice && !speechDetected && input.heard) {
          speechDetected = true;
          setHeardSpeech(true);
        }
        if (finishRecording.current && blocks.length % 3 === 0) {
          const level = Math.min(1, Math.sqrt(input.level / 4500));
          setWaveform(values => [...values.slice(1), level]);
        }
        if (endpoint && scoreSpeech && finishRecording.current) {
          pendingFrames.push(...endpoint.frames(event.data));
          // If the runtime cannot keep pace, let the user finish the recording manually.
          if (pendingFrames.length > 32) useManualVoice();
          else if (pendingFrames.length) void scoreFrames();
        }
      };
      capture.onprocessorerror = () => finish('Recording failed. Try again or type your question.');
      const done = (onDone?: TranscriptHandler, manual = false) => {
        if (!finishRecording.current) return;
        finishRecording.current = null;
        completed = onDone ?? onTranscript;
        manualSubmission = manual;
        setActivity('transcribing');
        setHint('Transcribing…');
        capture?.port.postMessage('finish');
        flushTimer = window.setTimeout(() => void finalize(), 250);
      };
      finishRecording.current = done;
      const limit = voice ? Math.min(voiceCaptureLimit, Math.floor((recordingByteLimit - 44) * 500 / rate) - 250) : captureLimit;
      limitTimer = window.setTimeout(done, limit);
      setActivity('recording');
      if (voice && !scoreSpeech) useManualVoice();
      setHint(voice?.notice ?? (voice ? 'Listening for speech…' : 'Recording'));
    } catch (error) {
      if (request.signal.aborted) return;
      const denied = error instanceof DOMException && error.name === 'NotAllowedError';
      finish(denied ? 'Microphone permission was denied. You can type your question.' :
        'Could not record audio. Try again or type your question.');
    }
  }

  async function playAnswer(answer: string, voice?: { context: AudioContext; onEnd: () => void; onFailure: () => void }) {
    stop();
    if (typeof AudioContext !== 'function') {
      setHint('Playback is unavailable here. You can read the answer above.');
      voice?.onFailure();
      return;
    }
    const request = new AbortController();
    let player: AudioContext;
    try {
      player = voice?.context ?? new AudioContext();
    } catch {
      setHint('Could not start playback. You can read the answer above.');
      voice?.onFailure();
      return;
    }
    let source: AudioBufferSourceNode | undefined;
    let started = false;
    let timer: number | undefined;
    const abort = () => {
      window.clearTimeout(timer);
      request.abort();
      if (source) {
        source.onended = null;
        if (started) source.stop();
        source.disconnect();
      }
      if (!voice) void player.close().catch(() => {});
    };
    active.current = abort;
    setActivity('preparing');
    setHint('Preparing audio…');
    const failed = () => {
      if (active.current !== abort) return;
      stop();
      setHint('Piper playback failed. Tap Listen to latest answer to retry.');
      voice?.onFailure();
    };
    try {
      timer = window.setTimeout(failed, 16000);
      const [response] = await Promise.all([fetch('/api/voice/local-speech', {
        method: 'POST', body: JSON.stringify({ text: answer }), signal: request.signal, cache: 'no-store',
        headers: { 'Content-Type': 'application/json' },
      }), player.resume()]);
      if (!response.ok) {
        failed();
        return;
      }
      const audio = await player.decodeAudioData(await response.arrayBuffer());
      if (request.signal.aborted) return;
      if (!audio.getChannelData(0).some(value => Math.abs(value) > .001)) {
        failed();
        return;
      }
      source = player.createBufferSource();
      source.buffer = audio;
      source.connect(player.destination);
      source.onended = () => {
        if (active.current !== abort) return;
        stop();
        setHint('');
        voice?.onEnd();
      };
      source.start();
      started = true;
      window.clearTimeout(timer);
      timer = window.setTimeout(failed, (audio.duration + 3) * 1000);
      setActivity('playing');
      setHint('Playing the answer…');
    } catch {
      failed();
    }
  }

  return {
    activity, waveform, heardSpeech, pausing, manualVoice, record, stop, playAnswer,
    done: (onTranscript?: TranscriptHandler) => finishRecording.current?.(onTranscript, true),
  };
}
