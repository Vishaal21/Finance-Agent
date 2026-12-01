export async function transcribeRecording(wav: Blob, signal: AbortSignal) {
  const response = await fetch('/api/voice/transcribe', {
    method: 'POST', body: wav, signal, cache: 'no-store',
    headers: { 'Content-Type': 'audio/wav' },
  });
  if (!response.ok) {
    const message = response.headers.get('Content-Type')?.startsWith('text/plain') ? (await response.text()).trim() : '';
    throw new Error(message || 'Could not transcribe the recording. Try again or type your question.');
  }
  const result = await response.json() as { text: string };
  return result.text.trim();
}
