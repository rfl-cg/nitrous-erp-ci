import { expect, test, type Page } from "@playwright/test";
import { conferirAlturaDeToque, medirLayout, aplicarTema } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { usarServidorDeDesenvolvimento, DEV_URL } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// UX-31: endereço que não existe mostra «Página não encontrada» dentro da casca, com saída (início e voltar).
// Roda no computador e em todos os perfis de toque; o perfil vem da janela e do toque (isMobile), não do nome do projeto.

const run = Date.now().toString(36);
const TITULO = "Página não encontrada";

// vai a um endereço sem recarregar a página (como um clique em link antigo), mantendo o índice do histórico do roteador para o «Voltar» ter para onde ir
async function irParaEndereco(page: Page, caminho: string) {
  await page.evaluate((c) => {
    const estado = (history.state ?? {}) as { __TSR_index?: number };
    history.pushState({ ...estado, __TSR_index: (estado.__TSR_index ?? 0) + 1, key: `ux31-${Date.now()}` }, "", c);
    window.dispatchEvent(new PopStateEvent("popstate"));
  }, caminho);
}

test("endereço inexistente: tela dentro da casca, início, voltar e sem rolagem lateral", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque, celular } = perfil(info);
  const email = emailUnico("rota.inexistente", info);
  await cadastrarEmpresa(page, `Rota Inexistente ${info.project.name} ${run}`, email, { nome: "Admin Rota" });
  const clicar = async (alvo: ReturnType<typeof page.getByRole>) => (toque ? alvo.tap() : alvo.click());

  for (const caminho of ["/nao-existe", "/vendas/zzz/xxx"]) {
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    // navegação interna (histórico com a tela anterior), para o «Voltar» ter para onde ir
    await irParaEndereco(page, caminho);
    const tela = page.getByTestId("nao-encontrada");
    await expect(tela).toBeVisible();
    await expect(page.getByRole("heading", { level: 1, name: TITULO })).toBeVisible();
    await expect(tela).toContainText("O endereço pode ter sido alterado ou foi digitado incorretamente.");
    await expect(page).toHaveTitle(new RegExp(`${TITULO} · Nitrous ERP$`));
    // dentro da casca: o topo (e, no computador, o dock) continuam
    await expect(page.locator(".top")).toBeVisible();
    if (!toque && !celular) await expect(page.locator(".dock")).toBeVisible();

    // alvos de 44 px no toque, sem rolagem lateral, nos dois temas
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      // no mouse o topo tem alvos de 34–38 px de propósito: os 44 px só se cobram no toque
      expect(await medirLayout(page, { conteudo: "[data-testid=nao-encontrada] .btn, [data-testid=nao-encontrada] h1", ...(toque ? {} : { navegacao: ".nada-de-alvo" }) })).toEqual([]);
      if (toque) for (const nome of ["Ir para o início", "Voltar"]) {
        const caixa = await page.getByRole(nome === "Voltar" ? "button" : "link", { name: nome }).boundingBox();
        conferirAlturaDeToque(caixa?.height ?? 0);
      }
    }
    await aplicarTema(page, "light");

    // «Voltar» devolve à tela anterior
    await clicar(page.getByRole("button", { name: "Voltar" }));
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");

    // «Ir para o início» leva ao painel
    await irParaEndereco(page, caminho);
    await expect(page.getByRole("heading", { level: 1, name: TITULO })).toBeVisible();
    await clicar(page.getByRole("link", { name: "Ir para o início" }));
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  }

  // abrir direto pelo endereço (sem histórico): «Voltar» fica desativado
  await page.goto("/nao-existe");
  await expect(page.getByRole("heading", { level: 1, name: TITULO })).toBeVisible();
  await expect(page.getByRole("button", { name: "Voltar" })).toBeDisabled();
});

test("Modo vendedor: endereço inexistente fica no layout do campo, fora da casca do ERP", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("rota.campo", info);
  await cadastrarEmpresa(page, `Rota Campo ${info.project.name} ${run}`, email, { nome: "Admin Campo" });
  await page.goto("/campo/zzz");
  await expect(page.getByTestId("nao-encontrada")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1, name: TITULO })).toBeVisible();
  await expect(page).toHaveURL(/\/campo\/zzz$/);
  // sem o topo nem o dock do ERP: quem responde é o layout do campo
  await expect(page.locator(".dock")).toHaveCount(0);
  await expect(page.locator(".top")).toHaveCount(0);
  expect(await medirLayout(page, { conteudo: "[data-testid=nao-encontrada] .btn" })).toEqual([]);
});

test.describe("a rota coringa não captura tela nenhuma", () => {
  // este bloco importa /src/router.tsx (só existe no Vite dev), como o rotas-lazy.spec.ts
  usarServidorDeDesenvolvimento(test);
  test.skip(!DEV_URL, "precisa do Vite dev (E2E_DEV_URL) para importar o roteador");

  test("todo caminho de rota registrado casa com a própria rota, nunca com a coringa", async ({ page }) => {
    await page.goto("/login");
    const resultado = await page.evaluate(async () => {
      const { router } = await import(/* @vite-ignore */ "/src/router.tsx");
      const rotas = Object.values(router.routesById as Record<string, { id: string; fullPath: string; path?: string }>);
      const coringas = new Set(rotas.filter((r) => r.path === "$").map((r) => r.id));
      const caminhos = [...new Set(rotas.filter((r) => !coringas.has(r.id) && r.fullPath && r.fullPath !== "/").map((r) => r.fullPath.replace(/\/$/, "")))];
      const capturados: string[] = [];
      for (const modelo of caminhos) {
        const caminho = modelo.replace(/\$[A-Za-z0-9_]+/g, "dummy");
        const casos = router.matchRoutes(caminho, {}) as { routeId: string }[];
        if (casos.some((c) => coringas.has(c.routeId))) capturados.push(modelo);
      }
      return { total: caminhos.length, coringas: coringas.size, capturados };
    });
    expect(resultado.coringas).toBe(2); // casca do ERP e Modo vendedor
    expect(resultado.total).toBeGreaterThan(100);
    expect(resultado.capturados).toEqual([]);
  });
});

test("sem sessão, um endereço inexistente leva ao login (não ao «Not Found» cru)", async ({ browser }, info) => {
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  try {
    await page.goto("/nao-existe");
    await expect(page).toHaveURL(/\/login/);
    await expect(page.getByText("Not Found", { exact: true })).toHaveCount(0);
  } finally {
    await ctx.close();
  }
});
