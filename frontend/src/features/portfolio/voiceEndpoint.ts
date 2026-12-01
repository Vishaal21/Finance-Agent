export const sileroRate = 16000;
export const sileroWindow = 512;
const startSpeechScore = .6;
const continueSpeechScore = .35;
const pauseNoticeWindows = 28;
const endOfTurnWindows = 56;

export function voiceEndpoint(inputRate: number) {
  const frame = new Float32Array(sileroWindow);
  let size = 0;
  let weight = 0;
  let sum = 0;
  let scoredSamples = 0;
  let quietWindows = 0;
  let firstSpeech: number | undefined;

  return {
    frames(block: Int16Array) {
      const ready: Float32Array[] = [];
      for (const sample of block) {
        // Weighted averaging keeps window timing exact even at fractional ratios (44.1 kHz).
        let remaining = sileroRate;
        while (remaining > 0) {
          const used = Math.min(remaining, inputRate - weight);
          sum += sample * used;
          weight += used;
          remaining -= used;
          if (weight !== inputRate) continue;
          frame[size++] = sum / (inputRate * 32768);
          weight = 0;
          sum = 0;
          if (size === sileroWindow) {
            ready.push(frame.slice());
            size = 0;
          }
        }
      }
      return ready;
    },
    score(probability: number) {
      // A clear onset starts the turn. Quieter words can then keep it open.
      const threshold = firstSpeech === undefined ? startSpeechScore : continueSpeechScore;
      if (probability >= threshold) {
        firstSpeech ??= scoredSamples;
        quietWindows = 0;
      } else if (firstSpeech !== undefined) quietWindows++;
      scoredSamples += sileroWindow;
    },
    get heard() { return firstSpeech !== undefined; },
    get pausing() { return quietWindows >= pauseNoticeWindows; },
    get ready() { return quietWindows >= endOfTurnWindows; },
    get clipStart() {
      return Math.max(0, Math.floor(((firstSpeech ?? 0) / sileroRate - 1.25) * inputRate));
    },
  };
}
