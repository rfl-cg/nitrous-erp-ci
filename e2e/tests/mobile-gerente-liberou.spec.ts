import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { apiLogada, emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { abrirSecao } from "./helpers/pedido-celular";

// GER-01: «quem liberou». O gerente que autorizou o desconto acima do teto aparece na ficha do pedido («Liberado por») e no
// histórico; pedido sem liberação não mostra a linha. Preparo pela API; a conferência é na tela, em todos os perfis.

const run = Date.now().toString(36);

test.describe.serial("Quem liberou (GER-01)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let comLiberacao = "";
  let semLiberacao = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    const sufixo = testInfo.project.name;
    const emails = emailsUnicos("gerliberou", testInfo);
    const admin = emails("admin");
    const vendedor = emails("vend");
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Liberou ${run} ${sufixo}`, admin, { nome: "Admin Liberou" });

    const { get, post } = await apiLogada(page.request, admin);
    const lojaId = (await get("/lojas"))[0].id;
    const tabelas = (await get("/tabelas-preco")) as { id: string; padrao: boolean }[];
    const grupos = (await get("/grupos-acesso")) as { id: string; nome: string }[];
    const produto = await post("/produtos", { nome: `Arroz GER01 ${run}`, custo: "6,00", precos: [{ tabela_id: tabelas.find((t) => t.padrao)!.id, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: `Cliente GER01 ${run}`, documento: "52998224725" });
    await post("/funcionarios", { nome: "Marta Gerente", email: emails("ger"), lojas: [lojaId], codigo_gerente: "7070", acesso: { permitir: false } });
    await post("/funcionarios", { nome: "Vera Vendedora", email: vendedor, lojas: [lojaId], desconto_max_pct: "5", acesso: { permitir: true, grupo_id: grupos.find((g) => g.nome === "Vendedor")!.id, senha: SENHA } });

    const vend = await apiLogada(page.request, vendedor);
    const corpo = (desconto: string, extra: object = {}) => ({
      cliente_id: cliente.id,
      data: "2026-11-08",
      condicao: "avista",
      itens: [{ item_id: produto.id, quantidade: "2", desconto, desconto_tipo: "percentual" }],
      ...extra,
    });
    comLiberacao = (await vend.post("/orcamentos", corpo("12", { codigo_gerente: "7070" }))).id;
    semLiberacao = (await vend.post("/orcamentos", corpo("3"))).id;
  });
  test.afterAll(async () => ctx.close());

  test("a ficha e o histórico mostram quem liberou o desconto", async ({}, info) => {
    const minimo = perfil(info).toque ? 44 : 0; // 44 px é para o toque; no computador o cabeçalho tem 34 px
    await page.goto(`/orcamentos/${comLiberacao}`);
    const linha = page.getByTestId("ver-liberacoes");
    await expect(linha).toContainText("Marta Gerente");
    await expect(linha).toContainText("desconto de 12,00 %");
    await verificaLayout(page, { minimo, conteudo: "[data-testid=ver-liberacoes]" });
    await abrirSecao(page, info, "Histórico");
    await expect(page.getByText("teve uma liberação do gerente")).toContainText("Marta Gerente");
    await verificaLayout(page, { minimo, conteudo: ".timeline-v li" });
  });

  test("pedido sem liberação não mostra a linha", async () => {
    await page.goto(`/orcamentos/${semLiberacao}`);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("nº");
    await expect(page.getByTestId("ver-liberacoes")).toHaveCount(0);
  });
});
