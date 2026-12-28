// CO-05: peças de voz do modo ligação atrás de interfaces pequenas, para a fase 2 (STT/TTS pagos em fluxo contínuo) trocar o
// provedor SEM mexer na tela nem na máquina de estados:
//  - Escuta: microfone aberto → eventos de fala (início, parcial, final). Fase 1: Web Speech do navegador (continua sozinho) ou
//    gravação com detecção de voz por energia + POST /ia/transcrever. Fase 2: um WebSocket de streaming.
//  - Fala: texto → voz, uma frase por vez. Fase 1: speechSynthesis do aparelho. Fase 2: TTS pago em fluxo.
// O áudio nunca é guardado: no modo servidor cada trecho vive só na memória até o envio e é descartado em seguida.
import { ponteiroGrosso } from "../../../lib/midia";
import { podeGravarAudio, temReconhecimentoNoNavegador, type Transporte } from "../../../lib/voz";

export type FalhaEscuta = "permissao" | "rede" | "outro";

export type CallbacksEscuta = {
  /** A pessoa começou a falar (detecção de voz). */
  aoFala: () => void;
  aoParcial: (texto: string) => void;
  aoFinal: (texto: string) => void;
  aoErro: (motivo: FalhaEscuta) => void;
  /** Nível do microfone de 0 a 1, quando o provedor mede (o do navegador não mede: o orb pulsa a cada parcial). */
  aoNivel?: (n: number) => void;
};

export interface Escuta {
  readonly tipo: "navegador" | "servidor";
  iniciar(cb: CallbacksEscuta): Promise<void>;
  parar(): void;
}

export interface Fala {
  readonly suportado: boolean;
  /** Fala uma frase; `aoFim` roda quando acaba, é cortada ou falha (uma vez só). */
  falar(frase: string, aoFim: () => void): void;
  parar(): void;
}

export type EscolhaVoz = "auto" | "f" | "m";
export type Provedor = { escuta: Escuta; fala: Fala };

type SR = {
  lang: string; interimResults: boolean; continuous: boolean; maxAlternatives: number;
  onresult: ((e: { resultIndex: number; results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }> }) => void) | null;
  onerror: ((e: { error: string }) => void) | null; onend: (() => void) | null; onspeechstart: (() => void) | null;
  start(): void; stop(): void; abort(): void;
};
type SRCtor = new () => SR;
const ctorNavegador = (): SRCtor | null => {
  const w = window as unknown as { SpeechRecognition?: SRCtor; webkitSpeechRecognition?: SRCtor };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
};

/** Reconhecimento do navegador mantido aberto: cada fala termina sozinha e o reconhecedor reabre logo em seguida. */
export function escutaNavegador(): Escuta | null {
  const C = ctorNavegador();
  if (!C) return null;
  let rec: SR | null = null;
  let ativo = false;
  let cbs: CallbacksEscuta | null = null;
  let falando = false;
  const abrir = () => {
    if (!ativo || !cbs) return;
    const c = cbs;
    const r = new C();
    rec = r;
    r.lang = "pt-BR";
    r.interimResults = true;
    r.continuous = false;
    r.maxAlternatives = 1;
    falando = false;
    const inicio = () => { if (!falando) { falando = true; c.aoFala(); } };
    r.onspeechstart = inicio;
    r.onresult = (e) => {
      for (let i = e.resultIndex; i < e.results.length; i++) {
        const x = e.results[i]!;
        const t = x[0]!.transcript;
        if (!t.trim()) continue;
        inicio();
        if (x.isFinal) { falando = false; c.aoFinal(t.trim()); } else { c.aoParcial(t.trim()); c.aoNivel?.(0.55); }
      }
    };
    r.onerror = (e) => {
      if (e.error === "not-allowed" || e.error === "service-not-allowed") { ativo = false; c.aoErro("permissao"); }
      else if (e.error === "network") { ativo = false; c.aoErro("rede"); }
      else if (e.error === "audio-capture") { ativo = false; c.aoErro("outro"); }
      // «no-speech» e «aborted» são normais: o onend reabre
    };
    r.onend = () => { if (ativo) setTimeout(abrir, 200); };
    try { r.start(); } catch { setTimeout(abrir, 400); }
  };
  return {
    tipo: "navegador",
    async iniciar(cb) { cbs = cb; ativo = true; abrir(); },
    parar() { ativo = false; try { rec?.abort(); } catch { /* melhor-esforço: já parado */ } rec = null; cbs = null; },
  };
}

const LIMIAR = 0.045; // energia RMS (0–1) acima da qual há voz
const SILENCIO_MS = 900;
const MIN_FALA_MS = 350;
const MAX_TRECHO_MS = 20_000;
const DESCARTE_SEM_FALA_MS = 8_000;

/** Aparelho sem reconhecimento de voz: detecta a fala pela energia do microfone e manda cada trecho ao servidor, que devolve o texto. */
export function escutaServidor(t: Transporte): Escuta | null {
  if (!podeGravarAudio() || typeof AudioContext === "undefined") return null;
  let fluxo: MediaStream | null = null;
  let ctx: AudioContext | null = null;
  let timer = 0;
  let rec: MediaRecorder | null = null;
  let pedacos: Blob[] = [];
  let ativo = false;
  let geracao = 0; // cada parar() invalida um iniciar() ainda esperando a permissão do microfone
  const self: Escuta = {
    tipo: "servidor",
    async iniciar(cb) {
      self.parar();
      const minha = geracao;
      let novo: MediaStream;
      try {
        novo = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } });
      } catch {
        if (minha === geracao) cb.aoErro("permissao");
        return;
      }
      if (minha !== geracao) { novo.getTracks().forEach((x) => x.stop()); return; } // desligou (ou mutou) durante o pedido: não deixa o microfone aberto
      fluxo = novo;
      ativo = true;
      ctx = new AudioContext();
      const an = ctx.createAnalyser();
      an.fftSize = 1024;
      ctx.createMediaStreamSource(novo).connect(an);
      const buf = new Float32Array(an.fftSize);
      let teveFala = false;
      let ultimaVoz = 0;
      let inicioFala = 0;
      let inicioTrecho = Date.now();

      const novoTrecho = () => {
        if (!ativo || !fluxo) return;
        pedacos = [];
        teveFala = false;
        inicioTrecho = Date.now();
        const r = new MediaRecorder(fluxo);
        rec = r;
        r.ondataavailable = (e) => { if (e.data.size > 0) pedacos.push(e.data); };
        const dur = () => Date.now() - inicioFala;
        r.onstop = async () => {
          const manda = teveFala && dur() >= MIN_FALA_MS && pedacos.length > 0;
          const audio = new Blob(pedacos, { type: r.mimeType || "audio/webm" });
          const ms = Date.now() - inicioTrecho;
          pedacos = []; // o áudio só existe na memória, até aqui
          novoTrecho();
          if (!manda) return;
          try {
            const texto = (await t.transcrever(audio, ms)).trim();
            if (texto) cb.aoFinal(texto);
          } catch { cb.aoErro("rede"); }
        };
        r.start();
      };
      novoTrecho();

      timer = window.setInterval(() => {
        an.getFloatTimeDomainData(buf);
        let s = 0;
        for (const v of buf) s += v * v;
        const nivel = Math.sqrt(s / buf.length);
        cb.aoNivel?.(Math.min(1, nivel * 8));
        const agora = Date.now();
        if (nivel > LIMIAR) {
          ultimaVoz = agora;
          if (!teveFala) { teveFala = true; inicioFala = agora; cb.aoFala(); }
        }
        const fim = teveFala && agora - ultimaVoz > SILENCIO_MS;
        const longo = agora - inicioTrecho > MAX_TRECHO_MS;
        const mudo = !teveFala && agora - inicioTrecho > DESCARTE_SEM_FALA_MS;
        if ((fim || longo || mudo) && rec && rec.state === "recording") rec.stop();
      }, 60);
    },
    parar() {
      geracao++;
      ativo = false;
      clearInterval(timer);
      try { if (rec && rec.state !== "inactive") rec.stop(); } catch { /* melhor-esforço: já parado */ }
      pedacos = [];
      fluxo?.getTracks().forEach((x) => x.stop());
      fluxo = null;
      void ctx?.close().catch(() => undefined); // melhor-esforço: o áudio já parou; se o fechamento do contexto falhar, o navegador o libera sozinho
      ctx = null;
      rec = null;
    },
  };
  return self;
}

const MULHER = /luciana|francisca|maria|fernanda|vit[oó]ria|camila|helo[ií]sa|joana|google portugu[eê]s|female|feminin/i;
const HOMEM = /felipe|daniel|antonio|ant[oô]nio|ricardo|jorge|male|masculin/i;

export const vozesPt = (): SpeechSynthesisVoice[] => {
  if (typeof window === "undefined" || !("speechSynthesis" in window)) return [];
  const todas = window.speechSynthesis.getVoices();
  const br = todas.filter((v) => /^pt[-_]BR/i.test(v.lang));
  return br.length ? br : todas.filter((v) => /^pt/i.test(v.lang));
};

export function escolherVoz(escolha: EscolhaVoz): SpeechSynthesisVoice | null {
  const lista = vozesPt();
  if (!lista.length) return null;
  const preferida = (re: RegExp) => lista.find((v) => re.test(v.name));
  if (escolha === "f") return preferida(MULHER) ?? lista[0]!;
  if (escolha === "m") return preferida(HOMEM) ?? lista.find((v) => !MULHER.test(v.name)) ?? lista[0]!;
  return lista.find((v) => v.localService) ?? lista[0]!;
}

export function falaNavegador(escolha: () => EscolhaVoz): Fala {
  const ok = typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance !== "undefined";
  let atual: SpeechSynthesisUtterance | null = null;
  let cancela: () => void = () => {};
  return {
    suportado: ok,
    falar(frase, aoFim) {
      if (!ok || !frase.trim()) return aoFim();
      let feito = false;
      let guarda = 0;
      const fim = () => { if (feito) return; feito = true; clearTimeout(guarda); if (atual === u) atual = null; aoFim(); };
      const u = new SpeechSynthesisUtterance(frase);
      u.lang = "pt-BR";
      const v = escolherVoz(escolha());
      if (v) u.voice = v;
      // com a fala de fato começada o navegador avisa o fim: troca o guarda curto por um mais folgado, medido a partir do início
      u.onstart = () => { clearTimeout(guarda); guarda = window.setTimeout(fim, 6000 + frase.length * 150); };
      u.onend = fim;
      u.onerror = fim;
      cancela = fim;
      atual = u;
      // o navegador às vezes não avisa o fim: sem isto a ligação ficaria «falando» para sempre
      guarda = window.setTimeout(fim, 4000 + frase.length * 110);
      window.speechSynthesis.speak(u);
    },
    parar() {
      if (!ok) return;
      const c = cancela;
      atual = null;
      window.speechSynthesis.cancel();
      c();
    },
  };
}

export const FRASE_AMOSTRA = "Olá. É assim que o assistente responde: de forma curta e clara.";

/** Fase 1: tudo no aparelho. Sem reconhecimento no navegador, cai para o servidor (se estiver ligado); sem os dois, devolve null (modo texto). */
export function provedorDoAparelho(transporte: Transporte, servidorLigado: boolean, escolha: () => EscolhaVoz): Provedor | null {
  const escuta = escutaNavegador() ?? (servidorLigado ? escutaServidor(transporte) : null);
  if (!escuta) return null;
  return { escuta, fala: falaNavegador(escolha) };
}

export const aparelhoReconheceVoz = () => temReconhecimentoNoNavegador();
export const aparelhoGrava = () => podeGravarAudio() && typeof AudioContext !== "undefined";

export type Rota = { tipo: "vol" | "bt" | "phone"; rotulo: string };

/** O áudio sai pelo dispositivo padrão do navegador (fone, Bluetooth ou alto-falante); aqui só se mostra qual é. */
export async function rotaDeAudio(): Promise<Rota> {
  const toque = ponteiroGrosso();
  try {
    const lista = (await navigator.mediaDevices?.enumerateDevices?.()) ?? [];
    const nomes = lista.filter((d) => d.kind === "audiooutput" || d.kind === "audioinput").map((d) => d.label).join(" ");
    if (/bluetooth|airpods|buds|headset|fone|headphone|hands-?free/i.test(nomes)) return { tipo: "bt", rotulo: "Fone / Bluetooth" };
  } catch { /* melhor-esforço: sem permissão ou sem a API */ }
  return toque ? { tipo: "phone", rotulo: "Aparelho" } : { tipo: "vol", rotulo: "Alto-falante" };
}
