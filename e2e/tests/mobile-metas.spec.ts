import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// LX-01 (com D-10 e OE-25): metas de venda. Cadastro em Vendas > Opções auxiliares > Metas e o widget «Metas» do Painel
// (gestor vê empresa, loja e vendedores; o vendedor vê só a própria linha e a própria comissão). Roda no computador e nos perfis de toque.

const run = Date.now().toString(36);
// uma linha por meta: o botão «Editar» existe na tabela (computador, tablet) e nos cartões (celular)
let pg: Page;
const linhas = () => pg.getByRole("button", { name: /^Editar meta de/ });
const widget = (page: Page, tipo: string) => page.locator(`.pn-w[data-tipo="${tipo}"]`);

test.describe.serial("Metas de venda", () => {
  test.setTimeout(TEMPO.fluxo);
  let ctx: BrowserContext;
  let page: Page;
  let nomeProjeto = "";
  let erros: string[];
  const sufixo = () => `${nomeProjeto}.${run}`;

  test.beforeAll(async ({ browser }, info) => {
    nomeProjeto = info.project.name;
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    pg = page;
    ({ erros } = vigiarErrosDaPagina(page));
    const admin = `metas.${sufixo()}@nitrous.test`;
    await cadastrarEmpresa(page, `Metas ${sufixo()}`, admin, { nome: "Admin Metas" });
    const api = await apiLogada(page.request, admin);
    const lojaId = (await (await api.resposta("GET", "/lojas")).json())[0].id;
    // a vendedora, com comissão de 10% e permissão de ver as metas e a própria comissão
    const grupo = await (await api.resposta("POST", "/grupos-acesso", { nome: "Vendedora metas", permissoes: ["vendas.metas.ver", "vendas.vendas.ver", "vendas.comissoes.ver"] })).json();
    const f = await api.resposta("POST", "/funcionarios", { nome: "Vera Vendedora", email: `metas.vera.${sufixo()}@nitrous.test`, lojas: [lojaId], comissao_pct: "10", comissao_liberacao: "integral", acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const vera = (await f.json()).id;
    await api.resposta("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${sufixo()}@nitrous.test` });
    const cliente = ((await (await api.resposta("GET", "/clientes?q=Serra")).json()).items[0]).id;
    const arroz = (await (await api.resposta("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaId, atual: "100" }] })).json()).id;
    const sits = await (await api.resposta("GET", "/situacoes-pedido")).json();
    const concretizada = sits.find((x: { nome: string; etapa: string }) => x.nome === "Concretizada" && x.etapa !== "orcamento").id;
    const hoje = hojeBR();
    const rv = await api.resposta("POST", "/vendas", { cliente_id: cliente, data: hoje, situacao_id: concretizada, vendedor_id: vera, itens: [{ item_id: arroz, quantidade: "3", valor_unit: "100,00" }] });
    expect(rv.ok(), await rv.text()).toBeTruthy();
  });
  test.afterAll(async () => ctx?.close());

  test("cadastra a meta da loja e do vendedor, edita e exclui", async () => {
    await page.goto("/vendas/auxiliares");
    await page.getByRole("tab", { name: "Metas" }).click();
    await expect(page.getByTestId("aba-metas")).toBeVisible();
    await expect(page.getByText(/Sem metas em/)).toBeVisible();

    await page.getByTestId("nova-meta").click();
    await page.getByLabel("Loja da meta").selectOption({ index: 1 });
    await page.getByLabel("Valor da meta").fill("1.000,00");
    await page.getByTestId("salvar-meta").click();
    await expect(linhas()).toHaveCount(1);
    await expect(page.getByTestId("aba-metas")).toContainText("1.000,00");

    // meta duplicada (mesma loja e mês, sem vendedor): erro no campo, sem fechar a janela
    await page.getByTestId("nova-meta").click();
    await page.getByLabel("Loja da meta").selectOption({ index: 1 });
    await page.getByLabel("Valor da meta").fill("500,00");
    await page.getByTestId("salvar-meta").click();
    await expect(page.getByText("Já existe uma meta para esta loja, vendedor e mês.")).toBeVisible();
    await page.getByLabel("Vendedor da meta").selectOption({ label: "Vera Vendedora" });
    await page.getByLabel("Valor da meta").fill("200,00");
    await page.getByTestId("salvar-meta").click();
    await expect(linhas()).toHaveCount(2);

    // editar a da loja
    await page.getByRole("button", { name: /^Editar meta de/ }).first().click();
    await page.getByLabel("Valor da meta").fill("5.000,00");
    await page.getByTestId("salvar-meta").click();
    await expect(page.getByTestId("aba-metas")).toContainText("5.000,00");

    // excluir e recadastrar uma meta de teste
    await page.getByTestId("nova-meta").click();
    await page.getByLabel("Mês da meta").fill("2030-01");
    await page.getByLabel("Loja da meta").selectOption({ index: 1 });
    await page.getByLabel("Valor da meta").fill("1,00");
    await page.getByTestId("salvar-meta").click();
    await page.getByTestId("meta-mes").fill("2030-01");
    await expect(linhas()).toHaveCount(1);
    await page.getByRole("button", { name: /^Excluir meta de/ }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByText(/Sem metas em/)).toBeVisible();
  });

  test("o painel do gestor mostra a meta da loja e a do vendedor, com ritmo e comissão", async () => {
    await page.goto("/painel");
    const w = widget(page, "metas");
    await expect(w).toBeVisible();
    await expect(w.locator(".pn-meta")).toHaveCount(2); // a loja e a Vera (uma loja só: sem a linha da empresa)
    await expect(w.locator('.pn-meta[data-tipo="loja"]')).toContainText(/R\$\s300 de R\$\s5\.000/);
    const vera = w.locator('.pn-meta[data-tipo="vendedor"]');
    await expect(vera).toContainText("Vera Vendedora");
    await expect(vera).toContainText("Meta atingida");
    await expect(vera).toContainText("Comissão do mês");
    await expect(w.locator(".pn-meta-trilho em").first()).toBeVisible();
    await expect(w.getByRole("img", { name: /da meta; esperado hoje/ }).first()).toBeVisible();
    // «Abrir» leva ao cadastro das metas, já na aba certa
    await w.getByRole("button", { name: /Abrir Metas de venda/ }).click();
    await expect(page).toHaveURL(/\/vendas\/auxiliares\?aba=metas/);
    await expect(page.getByTestId("aba-metas")).toBeVisible();
  });

  test("o vendedor vê só a própria linha e não edita as metas", async ({ browser }, info) => {
    const c2 = await contextoDoPerfil(browser, info);
    const p = await c2.newPage();
    await entrar(p, `metas.vera.${sufixo()}@nitrous.test`, { titulo: "Vera" });
    await p.goto("/painel");
    const w = widget(p, "metas");
    await expect(w).toBeVisible();
    await expect(w.locator(".pn-meta")).toHaveCount(1);
    await expect(w.locator(".pn-meta")).toContainText("Vera Vendedora");
    await expect(w.locator(".pn-meta")).toContainText("Comissão do mês");
    await expect(w.locator('.pn-meta[data-tipo="loja"]')).toHaveCount(0);
    // só leitura no cadastro
    await p.goto("/vendas/auxiliares?aba=metas");
    await expect(p.getByTestId("aba-metas")).toBeVisible();
    await expect(p.getByTestId("nova-meta")).toHaveCount(0);
    await expect(p.getByRole("button", { name: /^Editar meta de/ })).toHaveCount(0);
    await c2.close();
  });

  test("sem erro de JavaScript na página", async () => {
    expect(erros).toEqual([]);
  });
});
