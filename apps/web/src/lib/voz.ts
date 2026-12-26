// CO-01: camada de voz da Conversa que opera o ERP, atrás de três interfaces pequenas para que o modo ligação (CO-05: conversa contínua
// de mãos livres, com barge-in e fala por frase) troque as peças sem reescrever a conversa:
//  - Reconhecedor: fala → texto (hoje: Web Speech API do navegador, ou o áudio enviado ao servidor; amanhã: STT pago em streaming);
//  - Sintetizador: texto → fala (hoje: speechSynthesis; amanhã: TTS pago, frase a frase);
//  - Transporte: como o texto/áudio chega ao servidor (hoje: POST /ia/pedido-vivo/comando e /ia/transcrever; amanhã: stream).
// O áudio nunca é guardado: o gravador do servidor só junta os pedaços na memória e os descarta depois do envio.

export type CallbacksReconhecedor = {
  aoParcial?: (texto: string) => void;
  aoFinal: (texto: string) => void;
  aoErro: (motivo: "permissao" | "sem-fala" | "rede" | "outro", erro?: unknown) => void;
  aoFim: () => void;
};

export interface Reconhecedor {
  readonly tipo: "navegador" | "servidor";
  iniciar(cb: CallbacksReconhecedor): Promise<void> | void;
  /** Encerra a gravação e entrega o texto (o do navegador já vem pronto; o do servidor sobe o áudio agora). */
  parar(): void;
  /** Descarta sem entregar nada. */
  cancelar(): void;
}

export interface Sintetizador {
  readonly suportado: boolean;
  falar(texto: string): void;
  parar(): void;
}

export interface Transporte {
  transcrever(audio: Blob, duracaoMs: number): Promise<string>;
}

type SR = {
  lang: string; interimResults: boolean; continuous: boolean; maxAlternatives: number;
  onresult: ((e: { resultIndex: number; results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }> }) => void) | null;
  onerror: ((e: { error: string }) => void) | null; onend: (() => void) | null;
  start(): void; stop(): void; abort(): void;
};
type SRCtor = new () => SR;

/** Áudio mais curto que isto o servidor recusa (minAudioMs em api/internal/conversa/transcrever.go). */
export const AUDIO_MINIMO_MS = 300;

const ctorNavegador = (): SRCtor | null => {
  const w = window as unknown as { SpeechRecognition?: SRCtor; webkitSpeechRecognition?: SRCtor };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
};

export const temReconhecimentoNoNavegador = () => typeof window !== "undefined" && ctorNavegador() !== null;
export const podeGravarAudio = () => typeof navigator !== "undefined" && !!navigator.mediaDevices?.getUserMedia && typeof MediaRecorder !== "undefined";

export function reconhecedorNavegador(): Reconhecedor | null {
  const C = ctorNavegador();
  if (!C) return null;
  let rec: SR | null = null;
  let final = "";
  let descartar = false;
  return {
    tipo: "navegador",
    iniciar(cb) {
      final = "";
      descartar = false;
      rec = new C();
      rec.lang = "pt-BR";
      rec.interimResults = true;
      rec.continuous = false;
      rec.maxAlternatives = 1;
      rec.onresult = (e) => {
        let parcial = "";
        for (let i = e.resultIndex; i < e.results.length; i++) {
          const r = e.results[i]!;
          if (r.isFinal) final += r[0]!.transcript;
          else parcial += r[0]!.transcript;
        }
        if (parcial) cb.aoParcial?.((final + parcial).trim());
      };
      rec.onerror = (e) => {
        if (descartar) return;
        cb.aoErro(e.error === "not-allowed" || e.error === "service-not-allowed" ? "permissao" : e.error === "no-speech" ? "sem-fala" : e.error === "network" ? "rede" : "outro");
      };
      rec.onend = () => {
        if (!descartar && final.trim()) cb.aoFinal(final.trim());
        cb.aoFim();
      };
      rec.start();
    },
    parar() { rec?.stop(); },
    cancelar() { descartar = true; rec?.abort(); },
  };
}

/** Grava com o MediaRecorder e, ao parar, envia o áudio ao servidor (aparelho sem reconhecimento de voz). */
export function reconhecedorServidor(t: Transporte): Reconhecedor | null {
  if (!podeGravarAudio()) return null;
  let rec: MediaRecorder | null = null;
  let fluxo: MediaStream | null = null;
  let pedacos: Blob[] = [];
  let inicio = 0;
  let descartar = false;
  let cbs: CallbacksReconhecedor | null = null;
  const soltar = () => { fluxo?.getTracks().forEach((x) => x.stop()); fluxo = null; };
  return {
    tipo: "servidor",
    async iniciar(cb) {
      cbs = cb;
      descartar = false;
      pedacos = [];
      rec = null;
      try {
        fluxo = await navigator.mediaDevices.getUserMedia({ audio: true });
      } catch {
        cb.aoErro("permissao");
        cb.aoFim();
        return;
      }
      // desistiu enquanto o navegador pedia a permissão: o microfone não fica aberto
      if (descartar) { soltar(); cb.aoFim(); return; }
      rec = new MediaRecorder(fluxo);
      rec.ondataavailable = (e) => { if (e.data.size > 0) pedacos.push(e.data); };
      rec.onstop = async () => {
        soltar();
        const ms = Date.now() - inicio;
        const audio = new Blob(pedacos, { type: rec?.mimeType || "audio/webm" });
        pedacos = [];
        if (descartar) return cbs?.aoFim();
        if (ms < AUDIO_MINIMO_MS) { // toque curto demais: o servidor recusaria (422), e isso não é falta de internet
          cbs?.aoErro("sem-fala");
          return cbs?.aoFim();
        }
        try {
          const texto = (await t.transcrever(audio, ms)).trim();
          if (texto) cbs?.aoFinal(texto); else cbs?.aoErro("sem-fala");
        } catch (e) {
          cbs?.aoErro("rede", e);
        }
        cbs?.aoFim();
      };
      inicio = Date.now();
      rec.start();
    },
    parar() { if (!rec) descartar = true; else if (rec.state !== "inactive") rec.stop(); },
    cancelar() { descartar = true; if (rec && rec.state !== "inactive") rec.stop(); else soltar(); },
  };
}

export function sintetizadorNavegador(): Sintetizador {
  const ok = typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance !== "undefined";
  return {
    suportado: ok,
    falar(texto) {
      if (!ok || !texto.trim()) return;
      window.speechSynthesis.cancel();
      const u = new SpeechSynthesisUtterance(texto);
      u.lang = "pt-BR";
      window.speechSynthesis.speak(u);
    },
    parar() { if (ok) window.speechSynthesis.cancel(); },
  };
}
