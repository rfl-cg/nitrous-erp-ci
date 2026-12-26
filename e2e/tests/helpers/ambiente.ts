import type { test as teste } from "@playwright/test";

// TEST-79: o ambiente dos E2E (as URLs que a CI e cada agente passam por variável) lido num lugar só.
// Só este arquivo, o `api-url.ts` e o `playwright.config.ts` leem `process.env.E2E_API_URL`, `E2E_MAILPIT_URL`, `E2E_DEV_URL` e `E2E_TEMPO_FATOR`;
// a regra `ambiente` do corredor (scripts/lib/roteiros/ambiente.mjs) reprova a leitura solta nos specs.

/**
 * A API lida direto, sem o proxy `/v1` da web: `E2E_API_URL`, ou vazio (as chamadas relativas passam pelo proxy da web).
 * Para o endereço absoluto que também funciona sem a variável (OAuth, MCP, webhooks), use `apiUrl(request)` de `../api-url`.
 */
export const API_BASE = process.env.E2E_API_URL ?? "";

/** O Mailpit da pilha (`E2E_MAILPIT_URL`); o padrão é o do `docker compose` de desenvolvimento. */
export const MAILPIT_URL = process.env.E2E_MAILPIT_URL ?? "http://localhost:8025";

/** O Vite de desenvolvimento (`E2E_DEV_URL`), só para os specs que importam `/src/...`; indefinido quando a pilha só tem o build. */
export const DEV_URL = process.env.E2E_DEV_URL;

/**
 * O fator que multiplica todos os limites de tempo dos testes (`E2E_TEMPO_FATOR`, TEST-88): 1 (padrão) deixa cada limite como está escrito em `./tempos`;
 * 2 dobra todos, para a máquina lenta (a CI local roda sob carga). Valor que não for um número maior que zero derruba a execução, em vez de ser ignorado.
 */
export const TEMPO_FATOR = fatorDeTempo(process.env.E2E_TEMPO_FATOR);

function fatorDeTempo(bruto: string | undefined): number {
  if (bruto === undefined || bruto.trim() === "") return 1;
  const n = Number(bruto);
  if (!Number.isFinite(n) || n <= 0) throw new Error(`E2E_TEMPO_FATOR inválido: «${bruto}» (use um número maior que zero, ex.: 1.5)`);
  return n;
}

/** Com `E2E_DEV_URL` definida, o spec (ou o `describe` onde é chamada) abre o Vite de desenvolvimento; sem ela, não muda nada. */
export function usarServidorDeDesenvolvimento(t: Pick<typeof teste, "use">): void {
  if (DEV_URL) t.use({ baseURL: DEV_URL });
}
