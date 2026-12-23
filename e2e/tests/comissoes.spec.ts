import { expect, test, type Page } from "@playwright/test";
import { lerDownload } from "./helpers/arquivos";
import { apiLogada, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";

// V-06 — Relatório de comissões por vendedor e período: integral (na venda), ao receber (pelas baixas) e devolução que abate.

const run = Date.now().toString(36);
const EMAIL = `comissoes.${run}@nitrous.test`;

test.describe.serial("Relatório de comissões", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let ana = "";
  let bruno = "";
  let vendaAna = "";
  let erros: string[];

  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock tem Comissões e a tela abre vazia no mês atual", async () => {
    await cadastrarEmpresa(page, `Mercado Comissao ${run}`, EMAIL, { nome: "Admin Comissao" });
    await page.getByRole("button", { name: "Vendas", exact: true }).hover();
    await page.getByRole("menu", { name: "Vendas" }).getByRole("menuitem", { name: "Comissões", exact: true }).click();
    await expect(page).toHaveURL(/\/vendas\/comissoes$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Comissões");
    await expect(page.getByText("sem print").first()).toBeVisible();
    await expect(page.getByText("Nenhuma comissão no período")).toBeVisible();
  });

  test("prepara vendedores, vendas e as baixas do financeiro", async () => {
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.chamar("GET", "/lojas");
    const loja = lojas[0].id;
    await api.chamar("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${run}@nitrous.test` });
    const cliente = (await api.chamar("GET", "/clientes?q=Serra")).items[0].id;
    const arroz = (await api.chamar("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "100" }] })).id;
    ana = (await api.chamar("POST", "/funcionarios", { nome: "Ana Lima", lojas: [loja], comissao_pct: "3,5", comissao_liberacao: "integral", acesso: { permitir: false } })).id;
    bruno = (await api.chamar("POST", "/funcionarios", { nome: "Bruno Reis", lojas: [loja], comissao_pct: "10", comissao_liberacao: "parcial", acesso: { permitir: false } })).id;
    const sits = await api.chamar("GET", "/situacoes-pedido");
    const concretizada = sits.find((s: { nome: string; etapa: string }) => s.nome === "Concretizada" && s.etapa !== "orcamento").id;
    const cancelada = sits.find((s: { nome: string; etapa: string }) => s.nome === "Cancelada" && s.etapa !== "orcamento").id;
    const boleto = await formaDePagamento(api, "boleto");

    // Ana (integral): 2 vendas em março de 2020 (26,00 e 13,00) e uma cancelada
    vendaAna = (await api.chamar("POST", "/vendas", { cliente_id: cliente, vendedor_id: ana, data: "2020-03-10", situacao_id: concretizada, itens: [{ item_id: arroz, quantidade: "2" }] })).id;
    await api.chamar("POST", "/vendas", { cliente_id: cliente, vendedor_id: ana, data: "2020-03-20", situacao_id: concretizada, itens: [{ item_id: arroz, quantidade: "1" }] });
    await api.chamar("POST", "/vendas", { cliente_id: cliente, vendedor_id: ana, data: "2020-03-12", situacao_id: cancelada, itens: [{ item_id: arroz, quantidade: "5" }] });
    // Bruno (ao receber): venda de 130,00 em duas parcelas; só a primeira (50,00) foi recebida em março
    const v5 = await api.chamar("POST", "/vendas", {
      cliente_id: cliente,
      vendedor_id: bruno,
      data: "2020-03-05",
      situacao_id: concretizada,
      itens: [{ item_id: arroz, quantidade: "10" }],
      condicao: "parcelado",
      parcelas: [
        { vencimento: "2020-03-15", valor: "50,00", forma_id: boleto },
        { vencimento: "2020-04-10", valor: "80,00", forma_id: boleto },
      ],
    });
    expect(v5.total).toBe("130.00");
    const contas = (await api.chamar("GET", `/financeiro/contas-a-receber?origem=venda&origem_id=${v5.id}&per_page=10`)).items;
    expect(contas).toHaveLength(2);
    await api.chamar("POST", `/financeiro/contas-a-receber/${contas[0].id}/baixas`, { data: "2020-03-15", valor: "50,00" });
  });

  test("março de 2020: integral inteiro, ao receber só o recebido, cancelada fora", async () => {
    await page.goto("/vendas/comissoes");
    await page.getByTestId("comissoes-de").fill("2020-03-01");
    await page.getByTestId("comissoes-ate").fill("2020-03-31");
    const anaSec = page.getByTestId("comissao-Ana Lima");
    await expect(anaSec).toBeVisible();
    await expect(anaSec.locator("tbody tr")).toHaveCount(2);
    await expect(anaSec).toContainText("3,5% · Integral");
    await expect(anaSec).toContainText("R$ 39,00"); // base: 26,00 + 13,00
    await expect(anaSec).toContainText("R$ 1,37"); // 0,91 + 0,46
    const brunoSec = page.getByTestId("comissao-Bruno Reis");
    await expect(brunoSec).toContainText("Ao receber");
    await expect(brunoSec.locator("tbody tr")).toHaveCount(1);
    await expect(brunoSec).toContainText("R$ 130,00"); // total da venda
    await expect(brunoSec).toContainText("R$ 50,00"); // recebido e base
    await expect(brunoSec).toContainText("R$ 5,00");
    await expect(page.getByTestId("comissoes-total")).toHaveText("R$ 6,37");
  });

  test("filtra por vendedor e mostra a parte restante no mês das baixas", async () => {
    await page.getByLabel("Vendedor", { exact: true }).selectOption({ label: "Bruno Reis" });
    await expect(page.getByTestId("comissao-Ana Lima")).toHaveCount(0);
    await expect(page.getByTestId("comissao-Bruno Reis")).toBeVisible();
    await page.getByLabel("Vendedor", { exact: true }).selectOption({ label: "Todos os vendedores" });
    // em abril entra a segunda parcela, assim que for recebida
    const contas = (await api.chamar("GET", `/financeiro/contas-a-receber?per_page=50`)).items.filter((c: { valor: string; origem: string }) => c.origem === "venda" && c.valor === "80.00");
    expect(contas).toHaveLength(1);
    await api.chamar("POST", `/financeiro/contas-a-receber/${contas[0].id}/baixas`, { data: "2020-04-10", valor: "80,00" });
    await page.getByTestId("comissoes-de").fill("2020-04-01");
    await page.getByTestId("comissoes-ate").fill("2020-04-30");
    const brunoSec = page.getByTestId("comissao-Bruno Reis");
    await expect(brunoSec).toContainText("R$ 80,00");
    await expect(brunoSec).toContainText("R$ 8,00");
    await expect(page.getByTestId("comissao-Ana Lima")).toHaveCount(0);
  });

  test("devolução abate a comissão da vendedora na data em que foi feita", async () => {
    await api.chamar("POST", "/devolucoes", { pedido_id: vendaAna, tipo: "devolucao", destino: "estorno", itens: [{ ordem: 1, quantidade: "1" }] });
    await page.getByRole("button", { name: "Este mês" }).click();
    // A devolução foi criada pela API de preparo, fora das mutations da interface.
    await page.reload();
    const anaSec = page.getByTestId("comissao-Ana Lima");
    await expect(anaSec).toBeVisible();
    await expect(anaSec.locator("tr.com-dev")).toHaveCount(1);
    await expect(anaSec.locator("tr.com-dev")).toContainText("Devolução nº 1");
    await expect(anaSec.locator("tr.com-dev")).toContainText("0,45");
    await expect(page.getByTestId("comissoes-resumo")).toContainText("Abatido por devoluções");
    await expect(page.getByTestId("comissoes-total")).toContainText("0,45");
  });

  test("exporta a planilha do período", async () => {
    await page.getByTestId("comissoes-de").fill("2020-03-01");
    await page.getByTestId("comissoes-ate").fill("2020-03-31");
    await expect(page.getByTestId("comissao-Ana Lima")).toBeVisible();
    const [dl] = await Promise.all([page.waitForEvent("download"), page.getByTestId("comissoes-exportar").click()]);
    expect(dl.suggestedFilename()).toBe("comissoes-2020-03-01-a-2020-03-31.csv");
    const texto = await lerDownload(dl, "utf8");
    expect(texto).toContain("Ana Lima");
    expect(texto).toContain("Bruno Reis");
    expect(texto).toContain('"Total geral"');
    expect(erros).toEqual([]);
  });
});
