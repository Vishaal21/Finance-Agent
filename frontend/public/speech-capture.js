class SpeechCapture extends AudioWorkletProcessor {
  constructor() {
    super();
    this.samples = new Int16Array(Math.round(sampleRate * .02));
    this.size = 0;
    this.port.onmessage = () => {
      this.flush();
      this.port.postMessage('finished');
      this.finished = true;
    };
  }

  flush() {
    if (!this.size) return;
    const samples = this.samples.slice(0, this.size);
    this.port.postMessage(samples, [samples.buffer]);
    this.size = 0;
  }

  process(inputs) {
    if (this.finished) return false;
    for (const sample of inputs[0]?.[0] ?? []) {
      this.samples[this.size++] = Math.round(Math.max(-1, Math.min(1, sample)) * 32767);
      if (this.size === this.samples.length) this.flush();
    }
    return true;
  }
}

registerProcessor('speech-capture', SpeechCapture);
