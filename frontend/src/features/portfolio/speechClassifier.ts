import vadURL from '@echogarden/fvad-wasm/fvad.wasm?url';

let modulePromise: ReturnType<typeof import('@echogarden/fvad-wasm').default> | undefined;

export async function createSpeechClassifier(rate: number) {
  modulePromise ??= import('@echogarden/fvad-wasm')
    .then(({ default: load }) => load({ locateFile: () => vadURL }))
    .catch(error => {
      modulePromise = undefined;
      throw error;
    });
  const wasm = await modulePromise;
  const samples = 320;
  const detector = wasm._fvad_new();
  const pointer = wasm._malloc(samples * 2);
  function dispose() {
    if (detector) wasm._fvad_free(detector);
    if (pointer) wasm._free(pointer);
  }
  if (!detector || !pointer || wasm._fvad_set_sample_rate(detector, 16000) || wasm._fvad_set_mode(detector, 2)) {
    dispose();
    throw new Error('Voice detection could not start');
  }
  const inputSize = Math.round(rate * .02);
  return {
    isVoice(block: Int16Array, gain: number) {
      if (block.length !== inputSize) return false;
      const offset = pointer >> 1;
      for (let i = 0; i < samples; i++) {
        const start = Math.floor(i * inputSize / samples);
        const end = Math.max(start + 1, Math.floor((i + 1) * inputSize / samples));
        let sum = 0;
        for (let j = start; j < end; j++) sum += block[j];
        wasm.HEAP16[offset + i] = Math.max(-32768, Math.min(32767, sum * gain / (end - start)));
      }
      return wasm._fvad_process(detector, pointer, samples) === 1;
    },
    dispose,
  };
}
