// Estado da rede do Modo vendedor (LX-00a): `navigator.onLine` sozinho mente (Wi-Fi sem internet, sinal fraco), então
// uma busca que falha por rede também derruba o estado para «sem sinal»; ele volta pelo evento `online`, por uma busca que dá certo
// ou pela sonda (a cada 10 s enquanto estiver «sem sinal»). Os três estados do ícone do topo (prévia, §7) saem daqui:
//   sincronizado (ponto verde) · sincronizando (ícone girando) · sem sinal (ponto âmbar).
import { ApiError } from "@nitrous/api-client";
import { criarArmazem, useArmazem } from "../store-externo.ts";
import { chamarPublico, clientePublico } from "../publico.ts";
import { ServidorIndisponivel } from "../renovar-sessao.ts";

export type EstadoRede = {
  online: boolean;
  sincronizando: boolean;
  /** Instante (ISO) do último catálogo que subiu inteiro para o aparelho; nulo se nunca. */
  ultimaSync: string | null;
};

const SONDA_MS = 10_000;
let falhou = false;
const armazem = criarArmazem<EstadoRede>(
  { online: typeof navigator === "undefined" ? true : navigator.onLine, sincronizando: false, ultimaSync: null },
  { igual: (a, b) => a.online === b.online && a.sincronizando === b.sincronizando && a.ultimaSync === b.ultimaSync },
);
let timerSonda: ReturnType<typeof setTimeout> | undefined;

const mudar = (p: Partial<EstadoRede>) => armazem.mesclar(p);

const recalcular = () => mudar({ online: !falhou && (typeof navigator === "undefined" || navigator.onLine) });

const MSG_FETCH = /fetch|network|load failed|conexão|connection/i;

/**
 * Queda de rede com certeza (ROB-22): o fetch que nem chegou ao servidor (TypeError com a mensagem do navegador), a renovação de sessão
 * sem servidor, o prazo estourado ou o navegador sem rede. Um TypeError do próprio código («x is undefined») e o cancelamento
 * (AbortError, CancelledError do react-query) não contam. Quem mostra «Sem conexão» ao usuário usa este.
 */
export function ehQuedaDeRede(e: unknown): boolean {
  if (e instanceof ApiError) return false;
  if (e instanceof ServidorIndisponivel) return true; // ROB-06: a renovação da sessão não chegou ao servidor (rede, 5xx ou 429): é «sem sinal», não sessão recusada
  if (typeof navigator !== "undefined" && !navigator.onLine) return true;
  if (e instanceof Error && e.name === "TimeoutError") return true; // S-07: a renovação da sessão desiste em 10 s
  return e instanceof TypeError && MSG_FETCH.test(e.message);
}

/** Erro de rede (fetch que nem chegou ao servidor), e não uma resposta de erro da API. Mais largo que `ehQuedaDeRede`: o Modo vendedor também trata TypeError e AbortError como «sem sinal» (abre com os dados do aparelho). */
export function ehErroDeRede(e: unknown): boolean {
  if (ehQuedaDeRede(e)) return true;
  if (e instanceof ApiError) return false;
  // com internet ruim `navigator.onLine` fica verdadeiro, e um fetch abortado pelo prazo também é «sem sinal» no campo
  return e instanceof TypeError || (e instanceof Error && e.name === "AbortError");
}

/** ROB-102: o texto do «Atualizar catálogo» do topo do Modo vendedor quando a sincronização não passou (único lugar, para a fila cheia e o caminho comum). */
export const msgFalhaAtualizar = (e: unknown) => (ehErroDeRede(e) ? "Sem sinal: usando o catálogo guardado no aparelho." : "Não foi possível atualizar o catálogo.");

async function sonda() {
  timerSonda = undefined;
  try {
    // /sw.js nunca é guardado em cache pelo service worker e responde em qualquer servidor da web
    const r = await fetch("/sw.js", { method: "HEAD", cache: "no-store" });
    if (r.ok || r.status < 500) return marcarOk();
  } catch {
    // melhor-esforço: continua sem sinal
  }
  if (falhou) timerSonda = setTimeout(sonda, SONDA_MS);
}

/** Uma busca falhou por rede: passa a «sem sinal» e começa a sondar a volta. */
export function marcarFalha() {
  falhou = true;
  recalcular();
  timerSonda ??= setTimeout(sonda, SONDA_MS);
}

let conferindo: Promise<void> | undefined;

/**
 * campo-54: UM recurso falhou por rede. Isso sozinho não derruba o estado: com só o catálogo falhando, cair e voltar a cada outra
 * busca que dava certo fazia o app girar sem parar e o «Enviar» não responder. Pergunta à API; só sem resposta passa a «sem sinal».
 */
export function falhouUmRecurso(): Promise<void> {
  if (falhou || (typeof navigator !== "undefined" && !navigator.onLine)) {
    marcarFalha();
    return Promise.resolve();
  }
  // qualquer rota pública barata serve: interessa só se a API responde
  conferindo ??= chamarPublico(clientePublico.GET("/publico/observabilidade", { cache: "no-store", signal: AbortSignal.timeout(5_000) }))
    .then(
      () => undefined,
      // uma resposta de erro da API também é resposta: há sinal
      (e) => void (ehErroDeRede(e) && marcarFalha()),
    )
    .finally(() => (conferindo = undefined));
  return conferindo;
}

/** Uma busca deu certo: tem sinal. */
export function marcarOk() {
  falhou = false;
  if (timerSonda) clearTimeout(timerSonda);
  timerSonda = undefined;
  recalcular();
}

export const marcarSincronizando = (sincronizando: boolean) => mudar({ sincronizando });
export const marcarUltimaSync = (ultimaSync: string | null) => mudar({ ultimaSync });
export const lerRede = armazem.obter;

/** Escuta a volta do sinal; devolve quem desliga. O motor usa para sincronizar sozinho. */
export function aoVoltarOnline(fn: () => void) {
  const f = () => {
    marcarOk();
    fn();
  };
  window.addEventListener("online", f);
  return () => window.removeEventListener("online", f);
}

if (typeof window !== "undefined") {
  window.addEventListener("offline", recalcular);
  window.addEventListener("online", recalcular);
}

/** Escuta a volta do sinal por qualquer caminho (o evento do navegador, uma busca que deu certo ou a sonda): o motor sobe a fila quando o estado passa a «com sinal». */
export function aoFicarOnline(fn: () => void) {
  let antes = armazem.obter().online;
  return armazem.assinar(() => {
    const agora = armazem.obter().online;
    if (agora && !antes) fn();
    antes = agora;
  });
}

/** Hook do ícone do topo e da faixa de aviso. */
export const useRede = () => useArmazem(armazem);
