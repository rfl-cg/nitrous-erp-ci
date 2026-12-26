// Espera do reenvio de código (WhatsApp/e-mail) a partir da recusa 429 da API. Sem dependências de tela, para o teste de unidade carregar sozinho.
import { ehStatus } from "./erro.ts";

const ESPERA_MAX_S = 600;
const ESPERA_SEM_CABECALHO_S = 60;

/** Espera pedida pelo servidor (Retry-After) numa recusa 429, em segundos (até 10 min; 60 s se o cabeçalho faltar); 0 se não houver. */
export function esperaDe(e: unknown): number {
  if (ehStatus(e, 429)) return Math.min(ESPERA_MAX_S, e.retryAfterS ?? ESPERA_SEM_CABECALHO_S);
  return 0;
}
