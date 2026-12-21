// Regra `ambiente` do corredor de roteiros (TEST-79): as URLs do ambiente dos E2E (`E2E_API_URL`, `E2E_MAILPIT_URL`, `E2E_DEV_URL`) e o fator dos limites de tempo
// (`E2E_TEMPO_FATOR`, TEST-88) são lidos num lugar só, e2e/tests/helpers/ambiente.ts (`API_BASE`, `MAILPIT_URL`, `DEV_URL`, `usarServidorDeDesenvolvimento(test)`, `TEMPO_FATOR`); o endereço absoluto da API que também vale sem a variável
// é o `apiUrl(request)` de e2e/tests/api-url.ts. Eram 97 leituras de `E2E_API_URL` em 95 arquivos (cada um com o seu `const base = … ?? ""`, e três com outro padrão),
// 15 de `E2E_DEV_URL` em 8 specs e 5 de `E2E_MAILPIT_URL`, cada um com o seu endereço padrão.
// Reprova, fora dos donos, `process.env.E2E_API_URL`, `E2E_MAILPIT_URL`, `E2E_DEV_URL` e `E2E_TEMPO_FATOR` (ponto, colchetes ou desestruturação; comentário não conta; uma vez por linha).
// `E2E_WEB_URL` (lida só pelo `playwright.config.ts`) e as variáveis de um spec só (`E2E_PWA_URL`, `E2E_ML_URL`…) ficam fora da regra.
// Exceção: `// roteiro:ambiente:ok motivo` na linha ou na de cima, para o spec que **testa** a própria leitura da variável.
import { tira } from "../varredor.mjs";

export const nome = "ambiente";
export const liberacao = /\/\/\s*roteiro:ambiente:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/ambiente.ts", "e2e/tests/api-url.ts", "e2e/playwright.config.ts"];
export const orientacao = "Importe `API_BASE`, `MAILPIT_URL`, `DEV_URL`, `usarServidorDeDesenvolvimento(test)` ou `TEMPO_FATOR` de ./helpers/ambiente (os limites de tempo vêm de `TEMPO` em ./helpers/tempos); para o endereço absoluto da API (OAuth, MCP, webhook), `await apiUrl(request)` de ./api-url.";

const VARIAVEL = "E2E_(?:API_URL|MAILPIT_URL|DEV_URL|TEMPO_FATOR)";
const LEITURA = new RegExp(`\\bprocess\\.env(?:\\.|\\s*\\[\\s*["'\`])${VARIAVEL}\\b|\\{[^}]*\\b${VARIAVEL}\\b[^}]*\\}\\s*=\\s*process\\.env\\b`);

/** Achados: a leitura solta de uma das 4 variáveis do ambiente (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (LEITURA.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
