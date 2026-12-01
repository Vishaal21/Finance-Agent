import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';

// The project supports Node 20, which cannot import the TypeScript source.
async function loadSource(file) {
  const source = readFileSync(new URL('../src/features/portfolio/' + file, import.meta.url), 'utf8');
  const { outputText } = ts.transpileModule(source, { compilerOptions: {
    module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022,
  } });
  return import('data:text/javascript;base64,' + Buffer.from(outputText).toString('base64'));
}
const { speechInput } = await loadSource('speechInput.ts');
const { voiceEndpoint } = await loadSource('voiceEndpoint.ts');

function microphone(rate) {
  const detector = speechInput(rate);
  const chunkSize = Math.round(rate * .02);
  let seed = 6234;

  return {
    detector,
    feed(chunks, signal = () => 0, noise = 0, classify) {
      for (let chunk = 0; chunk < chunks; chunk++) {
        detector.push(Int16Array.from({ length: chunkSize }, (_, index) => {
          seed = seed * 16807 % 2147483647;
          return signal(index) + (seed / 2147483647 * 2 - 1) * noise;
        }), classify);
      }
    },
  };
}

for (const rate of [16000, 44100, 48000]) {
  test(`quiet speech survives a short pause at ${rate} Hz`, () => {
    const { detector, feed } = microphone(rate);
    feed(20, undefined, 19);
    feed(1, index => 14000 * Math.sin(index));
    feed(13, undefined, 19);
    assert.equal(detector.heard, false);

    feed(12, index => 60 * Math.sin(index * .06), 19);
    assert.equal(detector.heard, true);
    assert.ok(detector.gain > 6);
    feed(43, undefined, 19);
    assert.ok(detector.quietFor < 1.55);

    feed(10, index => 95 * Math.sin(index * .06), 19);
    assert.ok(detector.quietFor < .11);
    feed(80, undefined, 19);
    assert.ok(detector.quietFor >= 1.55);
    assert.equal(detector.clip.start, Math.round(rate * .02 * 34) - Math.round(rate * .65));
    assert.ok(detector.clip.end < detector.elapsed * rate);
    assert.ok(detector.clip.end - detector.clip.start > rate * 2);
  });
}

test('voice-checked quiet syllables survive room noise, brief gaps, and a loud impulse', () => {
  const { detector, feed } = microphone(48000);
  feed(45, undefined, 85, () => false);
  const syllable = index => 83 * Math.sin(index * .06);
  for (let i = 0; i < 6; i++) {
    feed(1, syllable, 85, () => true);
    feed(2, undefined, 85, () => false);
  }
  assert.equal(detector.heard, true);
  feed(1, index => 14000 * Math.sin(index * .06), 85, () => true);
  assert.ok(detector.gain >= 12);
  assert.ok(detector.clip.start <= 48000 * .25);
});

test('silence, steady background noise, and a DC offset do not qualify as a turn', () => {
  for (const [offset, noise] of [[0, 0], [0, 68], [701, 0]]) {
    const { detector, feed } = microphone(48000);
    feed(400, () => offset, noise);
    assert.equal(detector.heard, false);
    assert.equal(detector.elapsed, 8);
  }
});

test('isolated background spikes do not keep a spoken turn open', () => {
  const { detector, feed } = microphone(48000);
  feed(45, index => 100 * Math.sin(index * .06), 18, () => true);
  assert.equal(detector.heard, true);
  const spoken = detector.audibleSamples;
  for (let i = 0; i < 5; i++) {
    feed(19, undefined, 25, () => false);
    feed(1, index => 300 * Math.sin(index), 25, () => true);
  }
  assert.equal(detector.audibleSamples, spoken);
  assert.ok(detector.quietFor >= 1.8);
});

test('Silero recognizes softer speech in a turn and ends it after 56 quiet windows', () => {
  const detector = voiceEndpoint(48000);
  for (let i = 0; i < 64; i++) detector.score(.35);
  assert.equal(detector.heard, false);
  assert.equal(detector.ready, false);
  detector.score(.6);
  for (let i = 0; i < 32; i++) detector.score(.349);
  assert.equal(detector.pausing, true);
  assert.equal(detector.ready, false);
  detector.score(.35);
  assert.equal(detector.pausing, false);
  for (let i = 0; i < 55; i++) detector.score(.05);
  assert.equal(detector.ready, false);
  detector.score(.05);
  assert.equal(detector.ready, true);
  assert.equal(detector.clipStart, Math.floor((64 * .032 - 1.25) * 48000));

  const nextTurn = voiceEndpoint(48000);
  nextTurn.score(.02);
  assert.equal(nextTurn.heard, false);
  assert.equal(nextTurn.ready, false);
});

for (const rate of [8000, 16000, 44100, 48000]) {
  test(`Silero receives normalized 32 ms windows from irregular ${rate} Hz chunks`, () => {
    const audio = Int16Array.from({ length: rate * .16 }, (_, i) => i < rate * .08 ? 16384 : -8192);
    const detector = voiceEndpoint(rate);
    const split = [];
    for (let i = 0; i < audio.length; i += 137) {
      split.push(...detector.frames(audio.subarray(i, i + 137)));
    }
    const whole = voiceEndpoint(rate).frames(audio);

    assert.equal(split.length, 5);
    assert.ok(split.every(frame => frame.length === 512));
    assert.deepEqual(split, whole);
    assert.ok(split[0].every(sample => sample === .5));
    assert.ok(split[4].every(sample => sample === -.25));
  });
}
