const minimumLevel = 16;

export function speechInput(rate: number) {
  let noiseLevel = minimumLevel;
  let candidateSamples = 0;
  let candidateStart = 0;
  let gapSamples = 0;
  let heardSamples = 0;
  let firstSpeech: number | undefined;
  let lastSpeech = 0;
  let count = 0;
  let speechLevel = 0;
  let peakSpeechLevel = 0;
  let steadyLevel = 0;
  let steadySamples = 0;
  let level = 0;

  return {
    push(block: Int16Array, classify?: (block: Int16Array, gain: number) => boolean) {
      let sum = 0;
      let energy = 0;
      for (const sample of block) {
        sum += sample;
        energy += sample * sample;
      }
      const mean = sum / block.length;
      level = Math.sqrt(Math.max(0, energy / block.length - mean ** 2));
      if (Math.abs(level - steadyLevel) <= Math.max(12, steadyLevel * .2)) {
        steadySamples += block.length;
        steadyLevel += (level - steadyLevel) * .12;
      } else {
        steadyLevel = level;
        steadySamples = block.length;
      }
      // Hold detector gain near the speech level so a pause does not amplify the room noise.
      const detectorGain = Math.max(1, Math.min(16, 1800 / (speechLevel || level)));
      const isVoice = classify?.(block, detectorGain) ?? true;
      const steadyBackground = Boolean(classify) && steadySamples >= rate * .32 &&
        steadyLevel <= Math.max(noiseLevel * 3, peakSpeechLevel * .25);
      if (count === 0 && (!classify || !isVoice)) noiseLevel = Math.max(minimumLevel, Math.min(60, level));
      count += block.length;

      const aboveNoise = level >= Math.max(minimumLevel * 1.5, noiseLevel * (classify ? 1.35 : 1.8));
      if (aboveNoise && isVoice && !steadyBackground) {
        if (!candidateSamples) candidateStart = count - block.length;
        gapSamples = 0;
        candidateSamples += block.length;
        speechLevel = speechLevel ? speechLevel * .9 + Math.min(level, speechLevel * 3) * .1 : level;
        if (candidateSamples >= rate * .045) {
          firstSpeech ??= candidateStart;
          peakSpeechLevel = Math.max(peakSpeechLevel, speechLevel);
          heardSamples += candidateSamples;
          candidateSamples = 0;
          lastSpeech = count;
        }
      } else {
        gapSamples += block.length;
        if (gapSamples > rate * .06) {
          candidateSamples = 0;
          if (firstSpeech === undefined) speechLevel = 0;
        }
        // Follow quiet room noise slowly without learning the user's voice as noise.
        if (!isVoice || !classify || steadyBackground) {
          noiseLevel = Math.max(minimumLevel, noiseLevel * .97 + Math.min(noiseLevel * 1.6, level) * .03);
        }
      }
    },
    get heard() { return heardSamples >= rate * .10; },
    get level() { return level; },
    get audibleSamples() { return heardSamples; },
    get elapsed() { return count / rate; },
    get quietFor() { return (count - lastSpeech) / rate; },
    get gain() { return Math.max(1, Math.min(16, 1800 / (speechLevel || 1))); },
    get clip() {
      return {
        start: Math.max(0, (firstSpeech ?? 0) - Math.round(rate * .65)),
        end: Math.min(count, lastSpeech + Math.round(rate * 1.15)),
      };
    },
  };
}
