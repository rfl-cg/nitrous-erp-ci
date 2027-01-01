// ROB-06: o que fazer com a resposta da renovação da sessão (POST /auth/refresh). Sem dependências (não puxa openapi-fetch): o ERP e o
// console do dono importam pelo caminho do arquivo (`@nitrous/api-client/src/renovar-sessao.ts`), e o teste de unidade carrega sozinho.
import { lerRetryAfter } from "./retry-after.ts";

/** O servidor não respondeu a renovação (5xx, 429, rede caída ou prazo esgotado): a sessão NÃO acabou, só não deu para renovar agora. */
export class ServidorIndisponivel extends Error {
  /** Segundos de espera sugeridos (`Retry-After`, no máximo `ESPERA_MAX_S`). */
  esperaS: number;
  /** A falha foi de rede (fetch que lançou ou prazo esgotado), e não uma resposta do servidor. */
  rede: boolean;
  constructor(esperaS: number, rede: boolean) {
    super("Servidor indisponível no momento. Sua sessão continua válida: tente novamente em instantes.");
    this.name = "ServidorIndisponivel";
    this.esperaS = esperaS;
    this.rede = rede;
  }
}

export const ESPERA_MAX_S = 10;
export const ESPERA_PADRAO_S = 2;

export type DecisaoRenovacao = "ok" | "indisponivel" | "encerrar";

/** 2xx renova; 429, 502, 503 e 504 são «servidor indisponível» (mantém a sessão e tenta de novo); o resto (401, 403, demais 4xx e um 500 qualquer) encerra, como sempre. */
export function decidirRenovacao(status: number): DecisaoRenovacao {
  if (status >= 200 && status < 300) return "ok";
  if (status === 429 || status === 502 || status === 503 || status === 504) return "indisponivel";
  return "encerrar";
}

/**
 * ROB-88: o corpo do 2xx da renovação. Um proxy, um portal de rede (hotel, aeroporto) ou um balanceador pode responder `200 text/html`, e um JSON pode vir
 * sem `access_token`: nos dois casos a renovação NÃO deu certo, mas a sessão também não acabou. Devolve o `access_token` (string não vazia) ou lança
 * `ServidorIndisponivel` (com o `Retry-After`), que quem chama já trata sem tocar na sessão: o token anterior fica.
 */
export async function lerTokenRenovado(res: Pick<Response, "json" | "headers">): Promise<string> {
  const corpo: unknown = await res.json().catch(() => null);
  const token = corpo !== null && typeof corpo === "object" ? (corpo as { access_token?: unknown }).access_token : undefined;
  if (typeof token === "string" && token !== "") return token;
  throw new ServidorIndisponivel(esperaDe(res.headers.get("Retry-After")), false);
}

/** `Retry-After` da renovação, limitado a 0..10 s; ausente ou ilegível vale 2 s. */
export function esperaDe(retryAfter: string | null | undefined, agora = Date.now()): number {
  return lerRetryAfter(retryAfter, { padrao: ESPERA_PADRAO_S, max: ESPERA_MAX_S }, agora);
}

/**
 * Vale esperar e tentar de novo? Não quando o aparelho sabe que está sem rede (`navigator.onLine === false`): a segunda tentativa falharia igual e a espera
 * (2 s) atrasaria toda carga de página do modo vendedor sem sinal (VC-08). Servidor que respondeu 5xx/429, ou rede que só parece de pé, continuam esperando.
 */
export const valeTentarDeNovo = (e: Pick<ServidorIndisponivel, "rede">, onLine: boolean): boolean => !(e.rede && !onLine);

export const ESFRIAMENTO_MS = 5_000;

/**
 * Depois de um ciclo que falhou (duas tentativas), uma nova renovação em até `ms` repete o mesmo erro sem ir ao servidor: 401s em
 * sequência e as novas tentativas do react-query não martelam o `/auth/refresh`. Uma renovação que dá certo (ou `limpar`) zera.
 */
export function criarEsfriamento(ms = ESFRIAMENTO_MS, agora: () => number = Date.now) {
  let erro: ServidorIndisponivel | null = null;
  let ate = 0;
  return {
    registrar(e: ServidorIndisponivel) {
      erro = e;
      ate = agora() + ms;
    },
    ativo(): ServidorIndisponivel | null {
      if (erro && agora() < ate) return erro;
      erro = null;
      return null;
    },
    limpar() {
      erro = null;
    },
  };
}
