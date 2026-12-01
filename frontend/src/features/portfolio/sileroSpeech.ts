import { env, InferenceSession, Tensor } from 'onnxruntime-web/wasm';
import wasmModuleURL from '../../../node_modules/onnxruntime-web/dist/ort-wasm-simd-threaded.mjs?url';
import wasmURL from '../../../node_modules/onnxruntime-web/dist/ort-wasm-simd-threaded.wasm?url';
import { sileroRate, sileroWindow } from './voiceEndpoint';

const contextSize = 64;
const stateShape = [2, 1, 128];
let sessionPromise: Promise<InferenceSession> | undefined;

export async function createSileroSpeech() {
  env.wasm.numThreads = 1;
  env.wasm.wasmPaths = { mjs: wasmModuleURL, wasm: wasmURL };
  sessionPromise ??= InferenceSession.create('/voice/silero-vad-16k.onnx', {
    executionProviders: ['wasm'],
  }).catch(error => {
    sessionPromise = undefined;
    throw error;
  });
  const session = await sessionPromise;
  // The model is shared. A new listening turn starts with fresh context and recurrent state.
  const input = new Float32Array(contextSize + sileroWindow);
  const sampleRate = new Tensor('int64', [BigInt(sileroRate)], []);
  let state = new Float32Array(256);

  return async (frame: Float32Array) => {
    input.set(frame, contextSize);
    const result = await session.run({
      input: new Tensor('float32', input, [1, input.length]),
      state: new Tensor('float32', state, stateShape),
      sr: sampleRate,
    });
    state = new Float32Array(result.stateN.data as Float32Array);
    input.set(frame.subarray(sileroWindow - contextSize), 0);
    return Number(result.output.data[0]);
  };
}
