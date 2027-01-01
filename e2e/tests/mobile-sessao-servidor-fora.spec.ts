import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresaNova } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { respostaProblema, falharEmOrdem } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

// ROB-06: servidor fora do ar (503/rede) na renovação da sessão não leva ao login; 401 continua levando.
// ROB-88: o mesmo para o refresh que responde 2xx sem JSON (portal de rede, proxy) ou sem access_token.
// Roda no computador e nos perfis de toque; o comportamento não depende do perfil (usa só isMobile/hasTouch).

/** O access token «vence»: a primeira chamada de dados volta 401 e o cliente renova a sessão. */
async function vencerToken(p: Page) {
  let feito = false;
  await p.route("**/v1/**", async (route) => {
    const url = route.request().url();
    if (!feito && !url.includes("/v1/auth/") && route.request().method() === "GET" && new URL(url).pathname === "/v1/funcionarios") {
      feito = true;
      return route.fulfill(respostaProblema(401, "Não autorizado", { type: null, detail: null }));
    }
    return route.fallback();
  });
}

const irPara = (p: Page, caminho: string) =>
  p.evaluate((c) => {
    history.pushState({}, "", c);
    window.dispatchEvent(new PopStateEvent("popstate"));
  }, caminho);

test("sessão: refresh com 503 e depois 200 mantém o usuário logado e a ação conclui", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresaNova(p, "Servidor Fora", "servfora");

  const refresh = await falharEmOrdem(p, "**/v1/auth/refresh", [{ status: 503, title: "Indisponível", type: null, detail: null, headers: { "Retry-After": "1" } }], "POST", { seguir: "fallback" });
  const tentativas = refresh.chamadas;
  await vencerToken(p);
  await irPara(p, "/cadastros/funcionarios");

  await expect.poll(() => tentativas(), { timeout: 15_000 }).toBeGreaterThanOrEqual(2); // repetiu depois da espera
  await expect(p.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(p).not.toHaveURL(/\/login/);
  await expect(p).toHaveURL(/\/cadastros\/funcionarios/);
  await ctx.close();
});

test("sessão: servidor fora por mais tempo avisa na tela, não vai ao login, e volta a funcionar", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresaNova(p, "Servidor Fora Longo", "servfora");

  let fora = true;
  let tentativas = 0;
  await p.route("**/v1/auth/refresh", (route) => {
    if (!fora) return route.fallback();
    tentativas++;
    return route.abort("failed");
  });
  await vencerToken(p);
  await irPara(p, "/cadastros/funcionarios");
  await expect.poll(() => tentativas, { timeout: 15_000 }).toBeGreaterThanOrEqual(2); // as duas tentativas (espera padrão de 2 s) se esgotam
  await expect(p).not.toHaveURL(/\/login/);

  fora = false; // o servidor volta: o cookie de refresh continuava válido
  await p.reload();
  await expect(p).not.toHaveURL(/\/login/);
  await expect(p.getByRole("heading", { level: 1 })).toBeVisible();
  await ctx.close();
});

test("sessão: refresh com 401 continua levando ao login", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresaNova(p, "Sessao Recusada", "servfora");

  await p.route("**/v1/auth/refresh", (route) => route.fulfill(respostaProblema(401, "Sessão expirada", { type: null, detail: null })));
  await vencerToken(p);
  await irPara(p, "/cadastros/funcionarios");
  await expect(p).toHaveURL(/\/login/, { timeout: 15_000 });
  await ctx.close();
});

/** ROB-88: o refresh responde 200 com um corpo que não é um token (HTML de portal de rede, JSON vazio, token vazio): é «servidor indisponível», não sessão acabada. */
const CORPOS_SEM_TOKEN = [
  { nome: "HTML de portal de rede", contentType: "text/html", body: "<html><body>Entre na rede do hotel</body></html>" },
  { nome: "JSON sem access_token", contentType: "application/json", body: "{}" },
  { nome: "access_token vazio", contentType: "application/json", body: '{"access_token":""}' },
];

for (const c of CORPOS_SEM_TOKEN) {
  test(`sessão: refresh com 200 e ${c.nome} não leva ao login e volta a funcionar`, async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxo);
    const ctx = await contextoDoPerfil(browser, info);
    const p = await ctx.newPage();
    await cadastrarEmpresaNova(p, "Refresh Sem Token", "servfora");

    let ruim = true;
    let tentativas = 0;
    await p.route("**/v1/auth/refresh", (route) => {
      if (!ruim) return route.fallback();
      tentativas++;
      return route.fulfill({ status: 200, headers: { "Retry-After": "1" }, contentType: c.contentType, body: c.body });
    });
    await vencerToken(p);
    await irPara(p, "/cadastros/funcionarios");
    await expect.poll(() => tentativas, { timeout: 15_000 }).toBeGreaterThanOrEqual(2); // repetiu depois da espera, como no 503
    await expect(p).not.toHaveURL(/\/login/);

    ruim = false; // o cookie de refresh continuava válido: a sessão nunca foi encerrada
    await p.reload();
    await expect(p).not.toHaveURL(/\/login/);
    await expect(p.getByRole("heading", { level: 1 })).toBeVisible();
    await ctx.close();
  });
}
