import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// EST-01: contagem cíclica. Desligada por padrão; a gerência liga em Estoque › Contagens, vê a rodada sugerida da semana (sem venda,
// todo produto é classe C e nunca foi contado), aceita e cai na contagem comum com a lista da rodada. Roda no computador e nos perfis de toque.

const run = Date.now().toString(36);

test.describe.serial("Contagem cíclica (EST-01)", () => {
  let page: Page;
  let toque = false;
  let auth: Record<string, string> = {};
  const nomes = [`Cíclica Alfa ${run}`, `Cíclica Beta ${run}`, `Cíclica Gama ${run}`];

  test.beforeAll(async ({ browser }, info) => {
    toque = !!info.project.use.hasTouch;
    const ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    test.setTimeout(TEMPO.fluxo);
    const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", {
      data: { empresa: `Ciclica ${run} ${info.project.name}`, nome: "Admin Ciclica", email: `ciclica.${run}.${info.project.name}@nitrous.test`, senha: SENHA },
    });
    expect(conta.ok(), await conta.text()).toBeTruthy();
    const h = { Authorization: `Bearer ${(await conta.json()).access_token}` };
    auth = h;
    expect((await page.request.post("/v1/primeiro-acesso/encerrar", { headers: h, data: { acao: "dispensar" } })).ok()).toBeTruthy();
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    for (const nome of nomes) {
      const r = await page.request.post("/v1/produtos", { headers: h, data: { nome, custo: "10,00", lojas: [{ loja_id: loja, atual: "5" }] } });
      expect(r.ok(), await r.text()).toBeTruthy();
    }
  });

  test("desligada por padrão; a gerência liga e vê a rodada da semana", async () => {
    await page.goto("/estoque/contagens");
    const painel = page.getByTestId("ciclica-painel");
    await expect(painel).toContainText("desativada");
    await expect(page.getByTestId("ciclica-aceitar")).toHaveCount(0);
    await page.getByTestId("ciclica-ajustar").click();
    await page.getByRole("switch", { name: "Contagem cíclica ativada" }).click();
    await page.getByTestId("ciclica-dia").selectOption("3"); // EST-06: o aviso semanal sai a partir da quarta-feira
    if (toque) await verificaLayout(page, { navegacao: ".top, .gv", formularios: true });
    await page.getByTestId("ciclica-salvar").click();
    await expect(page.getByTestId("ciclica-itens")).toBeVisible();
    for (const nome of nomes) await expect(page.getByTestId("ciclica-item").filter({ hasText: nome })).toContainText("Nunca");
    // EST-06: cobertura por classe (sem venda, tudo é classe C e nada foi contado)
    await expect(page.getByTestId("ciclica-cobertura")).toContainText("Classe C");
    await expect(page.getByTestId("ciclica-cobertura")).toContainText("0,0%");
    // EST-06c: nenhum foi contado, então todos estão atrasados; o filtro por classe esvazia a lista de A
    const atrasados = page.getByTestId("ciclica-atrasados");
    // determinístico: pela API com página grande (a tela mostra 10 por página)
    const lista = await (await page.request.get("/v1/contagens/ciclica/atrasados?per_page=200", { headers: auth })).json();
    for (const nome of nomes) {
      const i = lista.items.find((x: { nome: string }) => x.nome === nome);
      expect(i, nome).toBeTruthy();
      expect(i.dias_atraso).toBeNull();
      expect(i.ultima_contagem).toBeNull();
    }
    await expect(atrasados.getByTestId("ciclica-atrasado").first()).toContainText("Nunca contado");
    await page.getByTestId("ciclica-atrasados-A").click();
    await expect(page.getByTestId("ciclica-atrasados-vazia")).toContainText("classe A");
    await page.getByTestId("ciclica-atrasados-todas").click();
    await expect(atrasados.getByTestId("ciclica-atrasado").first()).toBeVisible();
    if (toque) await verificaLayout(page, { navegacao: ".top, .gv", conteudo: ".cc-atr" });
    await page.getByTestId("ciclica-ajustar").click();
    await expect(page.getByTestId("ciclica-dia")).toHaveValue("3");
    await page.getByRole("button", { name: "Cancelar" }).click();
    if (toque) await verificaLayout(page, { navegacao: ".top, .gv, .cc-acoes .btn", conteudo: ".cc-painel" });
  });

  test("aceitar gera a contagem comum com a lista da rodada", async () => {
    await page.getByTestId("ciclica-aceitar").click();
    await expect(page).toHaveURL(/\/estoque\/contagens\/[0-9a-f-]{36}$/);
    await expect(page.getByTestId("contagem-status")).toHaveText("Aberta");
    const rodada = page.getByTestId("ciclica-rodada");
    await expect(rodada).toBeVisible();
    for (const nome of nomes) await expect(page.getByTestId("ciclica-rodada-item").filter({ hasText: nome })).toContainText("Pendente de contagem");
    if (toque) await verificaLayout(page, { navegacao: ".top, .gv", conteudo: ".cc-painel" });
    // com a contagem aberta, a lista volta a avisar e não oferece outra rodada
    await page.goto("/estoque/contagens");
    await expect(page.getByTestId("ciclica-painel")).toContainText("contagem aberta");
    await expect(page.getByTestId("ciclica-aceitar")).toHaveCount(0);
  });
});
