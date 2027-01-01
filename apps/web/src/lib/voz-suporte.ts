// O que o aparelho sabe fazer com voz. Fica à parte de `lib/voz.ts` para o microfone dos campos de busca perguntar sem baixar os reconhecedores.

export const ctorNavegador = (): unknown => {
  const w = window as unknown as { SpeechRecognition?: unknown; webkitSpeechRecognition?: unknown };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
};

export const temReconhecimentoNoNavegador = () => typeof window !== "undefined" && ctorNavegador() !== null;
export const podeGravarAudio = () => typeof navigator !== "undefined" && !!navigator.mediaDevices?.getUserMedia && typeof MediaRecorder !== "undefined";
