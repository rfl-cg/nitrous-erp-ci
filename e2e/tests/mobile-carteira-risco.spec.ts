import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { hoje, somarDias } from "./datas";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { respostaProblema } from "./helpers/falhar-rota";

// LX-04: carteira em risco («Parou de comprar»), selo na ficha do cliente e «Refazer pedido».
// Roda no computador e nos perfis de toque: a lista, a ficha e a folha do «Refazer pedido» cabem na tela, sem rolagem lateral e, no toque, com alvos de 44 px.

const run = Date.now().toString(36);
let EMAIL = ""; // criado no beforeAll com o perfil: os perfis compartilham o módulo
// alvo de 44 px só no toque: no computador (mouse) os botões de ícone da barra do topo têm 36 px de propósito
const alvos = (info: TestInfo) => ({ minimo: perfil(info).toque ? 44 : 0 });

test.describe.serial("Carteira em risco", () => {
  let page: Page;
  let clienteId = "";
  let erros: string[];
  test.beforeAll(async ({ browser }, info) => {
    EMAIL = emailUnico("carteira", info);
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("prepara a empresa, o cliente e as vendas de um ciclo de 30 dias", async ({ request }) => {
    await cadastrarEmpresa(page, `Carteira ${run}`, EMAIL, { nome: "Admin Carteira" });
    const api = await apiLogada(request, EMAIL);
    const lojas = await api.get("/lojas");
    const servico = await api.post("/servicos", { nome: "Manutenção mensal", custo: "20", valor_venda: "100,00", lojas: [{ loja_id: lojas[0].id }] });
    const cliente = await api.post("/clientes", { nome: "Cliente Sumido", tipo_pessoa: "PF" });
    clienteId = cliente.id;
    const situacoes = (await api.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
    const concretizada = situacoes.find((s) => s.etapa === "venda" && s.nome === "Concretizada")!;
    for (const dias of [150, 120, 90]) {
      const v = await api.post("/vendas", { cliente_id: clienteId, data: somarDias(hoje(), -dias), itens: [{ item_id: servico.id, quantidade: "1" }] });
      await api.put(`/vendas/${v.id}/situacao`, { situacao_id: concretizada.id });
    }
  });

  test("a lista mostra o cliente como perdido, com ciclo e valor em risco", async ({}, info) => {
    await page.goto("/relatorios/vendas/carteira-em-risco");
    await expect(page.getByRole("heading", { level: 1, name: "Carteira em risco" })).toBeVisible();
    const linha = page.getByTestId("carteira-tabela").getByRole("row", { name: /Cliente Sumido/ });
    await expect(linha).toContainText("Perdido");
    await expect(linha).toContainText("30 dias");
    await expect(linha.getByRole("button", { name: "Agendar retorno" })).toBeVisible();
    await verificaLayout(page, alvos(info));
  });

  test("a ficha do cliente mostra o selo «em risco»", async ({}, info) => {
    await page.goto(`/cadastros/clientes/${clienteId}`);
    await expect(page.getByTestId("selo-em-risco")).toContainText("90 dias sem comprar");
    await verificaLayout(page, alvos(info));
  });

  test("«Refazer pedido» cria o orçamento e o abre", async ({}, info) => {
    await page.goto("/relatorios/vendas/carteira-em-risco");
    await page.getByTestId("carteira-tabela").getByRole("row", { name: /Cliente Sumido/ }).getByTestId("refazer-pedido").click();
    await expect(page.getByTestId("recompra-resumo")).toContainText("rascunho, sem baixa de estoque");
    await verificaLayout(page, alvos(info));
    await semRolagemLateral(page, { referencia: "dispositivo" });
    await page.getByTestId("abrir-recompra").click();
    await expect(page).toHaveURL(/\/orcamentos\/[0-9a-f-]{36}$/);
    expect(erros).toEqual([]);
  });

  // PRINT-03: a página recusada pelo limite de linhas não apaga o que já está na tela. O limite pede mais de 50 clientes em risco
  // para valer na 3ª página; aqui a resposta da API é simulada.
  test("«Carregar mais» além do limite mantém a lista e explica", async () => {
    const detalhe = "A tela mostra até 1 linhas deste relatório. Para ver mais, exporte pedindo a aprovação de outra pessoa.";
    const rota = "**/v1/clientes/carteira-em-risco?*";
    await page.route(rota, async (r) => {
      if (new URL(r.request().url()).searchParams.get("page") === "1") {
        const resposta = await r.fetch();
        await r.fulfill({ response: resposta, json: { ...(await resposta.json()), total: 30 } });
      } else {
        await r.fulfill(respostaProblema(409, "Conflict", { type: "/problemas/aprovacao_necessaria", detail: detalhe }));
      }
    });
    try {
      await page.goto("/relatorios/vendas/carteira-em-risco");
      await page.getByTestId("carregar-mais").click();
      await expect(page.getByTestId("carteira-limite")).toHaveText(detalhe);
      await expect(page.getByTestId("carteira-tabela").getByRole("row", { name: /Cliente Sumido/ })).toBeVisible();
      await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
      await semRolagemLateral(page, { referencia: "janela" });
    } finally {
      await page.unroute(rota);
    }
  });

  test("sem rolagem lateral em nenhum tamanho", async () => {
    await page.goto("/relatorios/vendas/carteira-em-risco");
    await expect(page.getByTestId("carteira-tabela")).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela" });
  });
});
