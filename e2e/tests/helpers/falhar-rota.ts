import type { Page, Route } from "@playwright/test";

/** Uma resposta simulada que o `route.fulfill` aceita (status, cabeçalhos e corpo de um problema RFC 9457). */
export type RespostaProblema = { status: number; contentType: string; body: string; headers?: Record<string, string> };

/**
 * TEST-78: a resposta de erro da API (RFC 9457, `application/problem+json`) escrita num lugar só, para `route.fulfill`.
 * O corpo padrão é `{ type: "about:blank", title, status, detail: "Falha simulada" }`; `opcoes` ajusta o que o caso precisa
 * (`null` tira o campo: `type`, `title` e `detail`; `errors` acrescenta a lista de campos do 422; `headers` vai na resposta, como o `Retry-After` do 503).
 * Só o `helpers/falhar-rota.ts` escreve o tipo de conteúdo: a regra `problema-json` do corredor reprova o literal nos specs.
 */
export const respostaProblema = (
  status = 500,
  title: string | null = "Internal Server Error",
  opcoes: { type?: string | null; detail?: string | null; errors?: unknown; headers?: Record<string, string> } = {},
): RespostaProblema => {
  const { type = "about:blank", detail = "Falha simulada", errors, headers } = opcoes;
  const corpo = {
    ...(type === null ? {} : { type }),
    ...(title === null ? {} : { title }),
    status,
    ...(detail === null ? {} : { detail }),
    ...(errors === undefined ? {} : { errors }),
  };
  return { status, contentType: "application/problem+json", ...(headers ? { headers } : {}), body: JSON.stringify(corpo) };
};

/** O que a N-ésima chamada recebe: o status (problema padrão), um problema com título e cabeçalhos, a API de verdade (`"real"`) ou a rede caída (`"rede"`). */
export type RespostaEmOrdem = number | { status: number; title?: string | null; detail?: string | null; type?: string | null; headers?: Record<string, string> } | "real" | "rede";

/**
 * TEST-78: a N-ésima chamada de `caminho` (do método `metodo`) recebe a N-ésima resposta de `respostas`; esgotada a lista, segue para a API de verdade.
 * Chamadas de outro método seguem sem contar. Devolve `chamadas()` (quantas do método chegaram) e `parar()`.
 * É o modelo único de «as primeiras falham» (`falharLista`), «o 1.º é 401, o 2.º é real, o 3.º é 500» (QUAL-39) e «o refresh responde 503 só uma vez» (ROB-06).
 * `contar: "fallback"` devolve a chamada com `route.fallback()` (outra rota registrada antes ainda a vê); o padrão é `route.continue()`.
 */
export async function falharEmOrdem(
  page: Page,
  caminho: RegExp | string,
  respostas: RespostaEmOrdem[],
  metodo: "GET" | "POST" | "DELETE" = "GET", // ROB-86: «DELETE» serve às ações de excluir/revogar que a tela agora avisa quando falham
  opcoes: { seguir?: "continue" | "fallback" } = {},
) {
  let n = 0;
  const seguir = (route: Route) => (opcoes.seguir === "fallback" ? route.fallback() : route.continue());
  await page.route(caminho, async (route) => {
    if (route.request().method() !== metodo) return seguir(route);
    const r = respostas[n++];
    if (r === undefined || r === "real") return seguir(route);
    if (r === "rede") return route.abort("internetdisconnected");
    if (typeof r === "number") return route.fulfill(respostaProblema(r));
    const { status, title, ...resto } = r;
    return route.fulfill(respostaProblema(status, title === undefined ? "Internal Server Error" : title, resto));
  });
  return { chamadas: () => n, parar: () => page.unroute(caminho) };
}

/**
 * Faz as `n` primeiras chamadas GET de `caminho` falharem; as seguintes seguem para a API de verdade (ROB-20, TD-ERRO-LISTAS).
 * `modo`: "500" responde um problema RFC 9457 com 500; "rede" aborta como internet caída (o fetch nem chega ao servidor).
 * `metodo`: o método que falha (padrão GET; «POST» serve a leitura que a API faz por POST, como abrir a empresa no portal do contador, UX-44).
 * Atalho de `falharEmOrdem` com `n` respostas iguais; `falhas()` é o mesmo contador de antes (só conta as que falharam).
 */
export async function falharLista(page: Page, caminho: RegExp, n: number, modo: "500" | "rede" = "500", metodo: "GET" | "POST" = "GET") {
  const rota = await falharEmOrdem(page, caminho, Array<RespostaEmOrdem>(n).fill(modo === "rede" ? "rede" : 500), metodo);
  return { falhas: () => Math.min(rota.chamadas(), n), parar: rota.parar };
}

/**
 * ROB-48: a primeira chamada POST de `caminho` (pathname exato, ex.: "/v1/entregas") chega ao servidor, que grava, e a resposta se
 * perde na volta (`route.fetch` + `route.abort`): para a tela, a rede caiu. As seguintes seguem para a API de verdade.
 * Devolve as `Idempotency-Key` de cada POST, na ordem, para conferir que o segundo toque repete a chave.
 * `soAceita`: perde a primeira resposta de sucesso (o que o servidor recusou antes, como o pedido de motivo, chega à tela).
 */
export async function perderPrimeiraResposta(page: Page, caminho: string, { soAceita = false } = {}) {
  const chaves: string[] = [];
  let perdida = false;
  await page.route((url) => url.pathname === caminho, async (route) => {
    const req = route.request();
    if (req.method() !== "POST") return route.fallback();
    chaves.push((await req.headerValue("Idempotency-Key")) ?? "");
    if (perdida) return route.continue();
    perdida = !soAceita; // marcado antes de esperar o servidor: um segundo toque no meio do caminho não se perde também
    const resposta = await route.fetch(); // o servidor recebeu e criou
    if (soAceita && !resposta.ok()) return route.fulfill({ response: resposta });
    perdida = true;
    return route.abort("failed"); // a resposta não volta
  });
  return chaves;
}
