import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcao } from "./helpers/campos";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { escolherDaLista } from "./helpers/listas";

// Etapa 4 (F-02 e F-03) — Financeiro: base, lançamentos a pagar e a receber, baixas, contas fixas e transferências de ponta a ponta.

const run = Date.now().toString(36);

test.describe.serial("Financeiro", () => {
  let page: Page;
  let aluguelUrl = "";
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock abre o submenu de Financeiro", async () => {
    await cadastrarEmpresa(page, `Mercado Financeiro ${run}`, `financeiro.${run}@nitrous.test`);
    await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Financeiro" });
    await expect(menu).toBeVisible();
    for (const s of ["Contas a pagar", "Contas a receber", "DRE gerencial", "Fluxo de caixa", "Boletos emitidos", "Contas, plano e categorias"]) await expect(menu.getByRole("menuitem", { name: s })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Contas a pagar" }).click();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar$/);
    await expect(page.getByRole("heading", { name: /^Nenhum pagamento/ })).toBeVisible();
  });

  test("prepara fornecedor e cliente", async () => {
    for (const [rota, nome] of [
      ["fornecedores", "Imobiliária Centro"],
      ["clientes", "Mercado Serra"],
    ]) {
      await page.goto(`/cadastros/${rota}/novo?completo=1`);
      await page.getByTestId("nome").fill(nome);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText(nome);
    }
  });

  test("opções auxiliares: seed da empresa e nova conta bancária", async () => {
    await page.goto("/financeiro/auxiliares");
    await expect(page.getByTestId("linha-conta")).toHaveCount(1);
    await page.getByTestId("nova-conta").click();
    await page.getByTestId("conta-nome").fill("Banco Teste PJ");
    await page.getByLabel("Saldo inicial (R$)").fill("1000,00");
    await page.getByTestId("salvar-conta").click();
    await expect(page.getByText("Conta salva")).toBeVisible();
    await expect(page.getByTestId("linha-conta")).toHaveCount(2);
    await expect(page.getByTestId("linha-conta").filter({ hasText: "Banco Teste PJ" })).toContainText("R$ 1.000,00");

    await page.getByRole("tab", { name: "Formas de pagamento" }).click();
    await expect(page.getByRole("row", { name: /Boleto/ }).first()).toBeVisible();
    await page.getByRole("tab", { name: "Plano de contas" }).click();
    await expect(page.getByText("Aluguel").first()).toBeVisible();
    await page.getByRole("tab", { name: "Situações" }).click();
    await expect(page.getByText("Em aberto").first()).toBeVisible();
  });

  test("lança um pagamento único", async () => {
    await page.goto("/financeiro/contas-a-pagar");
    await page.getByTestId("novo-lancamento").click();
    await expect(page).toHaveURL(/\/contas-a-pagar\/novo$/);
    // sem descrição, valor, plano nem fornecedor o servidor recusa e destaca os campos
    await page.getByTestId("salvar-lancamento").click();
    await expect(page.getByText("Confira os campos destacados.")).toBeVisible();
    await expect(page.getByTestId("lanc-descricao")).toBeFocused();
    await page.getByTestId("lanc-descricao").fill("Aluguel da loja");
    await page.getByTestId("lanc-valor").fill("1000,00");
    await escolherOpcao(page, "Buscar fornecedor", "Imobili", /Imobiliária Centro/);
    await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.1 - Aluguel" });
    await expect(page.getByLabel("Confira o resumo")).toContainText("R$ 1.000,00");
    await page.getByTestId("salvar-lancamento").click();
    await expect(page.getByText(/Lançamento nº 1 criado/)).toBeVisible();
    await expect(page).toHaveURL(/\/contas-a-pagar\/[0-9a-f-]{36}$/);
    aluguelUrl = new URL(page.url()).pathname;
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Aluguel da loja");
    await expect(page.getByTestId("saldo")).toHaveText("R$ 1.000,00");
    await expect(page.getByTestId("valor-pago")).toHaveText("R$ 0,00");
    await expect(page.getByText("1.1.1 Aluguel")).toBeVisible();
  });

  test("parcela um pagamento em 3 vezes", async () => {
    await page.goto("/financeiro/contas-a-pagar/novo");
    await page.getByTestId("lanc-descricao").fill("Compra de móveis");
    await page.getByTestId("lanc-valor").fill("100,00");
    await escolherOpcao(page, "Buscar fornecedor", "Imobili", /Imobiliária Centro/);
    await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.2 - Assessorias e associações" });
    await page.getByTestId("lanc-forma").selectOption({ label: "Boleto bancário" });
    await page.getByTestId("parcelado").click();
    await page.getByTestId("parcelas-qtd").fill("3");
    // a última parcela leva a diferença dos centavos
    await expect(page.getByLabel("Valor da parcela 1")).toHaveValue("33,33");
    await expect(page.getByLabel("Valor da parcela 3")).toHaveValue("33,34");
    await page.getByTestId("salvar-lancamento").click();
    await expect(page.getByText("3 parcelas criadas")).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Compra de móveis");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("(1/3)");
    await expect(page.getByRole("heading", { name: "Parcelas", exact: true })).toBeVisible();
    await expect(page.locator("section", { has: page.getByRole("heading", { name: "Parcelas", exact: true }) }).locator("tbody tr")).toHaveCount(3);
  });

  test("ratear o lançamento entre dois planos de contas", async () => {
    await page.goto("/financeiro/contas-a-pagar/novo");
    await page.getByTestId("lanc-descricao").fill("Conta de energia e internet");
    await page.getByTestId("lanc-valor").fill("200,00");
    await page.getByTestId("ratear").click();
    const modal = page.getByRole("dialog", { name: "Ratear o lançamento" });
    await escolherDaLista(modal.getByLabel("Plano de contas da linha 1"), { label: "1.1.16 - Energia elétrica" });
    await modal.getByLabel("Porcentagem da linha 1").fill("60,00");
    await modal.getByRole("button", { name: "Adicionar plano de contas" }).click();
    await escolherDaLista(modal.getByLabel("Plano de contas da linha 2"), { label: "1.1.18 - Internet e telefone" });
    await expect(modal.getByLabel("Porcentagem da linha 2")).toHaveValue("40,0000");
    await modal.getByTestId("aplicar-rateio").click();
    await page.getByTestId("salvar-lancamento").click();
    await expect(page.getByText(/Lançamento nº \d+ criado/)).toBeVisible();
    const rateio = page.locator("section", { has: page.getByRole("heading", { name: "Rateio", exact: true }) });
    await expect(rateio).toContainText("Energia elétrica");
    await expect(rateio).toContainText("R$ 120,00");
    await expect(rateio).toContainText("Internet e telefone");
    await expect(rateio).toContainText("R$ 80,00");
  });

  test("baixa parcial, baixa do resto e cancelar confirmação", async () => {
    await page.goto(aluguelUrl);
    await page.getByTestId("baixar").click();
    await page.getByTestId("baixa-valor").fill("400,00");
    await expect(page.getByText(/Baixa parcial: ficam/)).toBeVisible();
    await page.getByTestId("confirmar-baixa").click();
    await expect(page.getByText(/Baixa parcial registrada/)).toBeVisible();
    await expect(page.getByTestId("saldo")).toHaveText("R$ 600,00");
    await expect(page.getByTestId("valor-pago")).toHaveText("R$ 400,00");
    await expect(page.getByText("Parcial", { exact: true }).first()).toBeVisible();

    // o resto quita o lançamento
    await page.getByTestId("baixar").click();
    await expect(page.getByTestId("baixa-valor")).toHaveValue("600,00");
    await page.getByTestId("confirmar-baixa").click();
    await expect(page.getByText(/nº 1 quitado/)).toBeVisible();
    await expect(page.getByTestId("saldo")).toHaveText("R$ 0,00");
    await expect(page.getByText("Confirmado", { exact: true }).first()).toBeVisible();
    await expect(page.getByTestId("baixar")).toHaveCount(0);

    // cancelar a confirmação estorna as baixas e o lançamento volta a ficar em aberto
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Cancelar confirmação" }).click();
    await page.getByRole("dialog", { name: "Cancelar a confirmação?" }).getByRole("button", { name: "Cancelar confirmação" }).click();
    await expect(page.getByText("Confirmação cancelada")).toBeVisible();
    await expect(page.getByTestId("saldo")).toHaveText("R$ 1.000,00");
    await expect(page.getByTestId("valor-pago")).toHaveText("R$ 0,00");
    await expect(page.getByTestId("baixar")).toBeVisible();
  });

  test("lista com cartões, busca e filtro pelo cartão", async () => {
    await page.goto("/financeiro/contas-a-pagar");
    await expect(page.getByTestId("cartao-total")).toContainText("pagamentos do período");
    await expect(page.getByTestId("linha-lancamento").filter({ hasText: "Aluguel da loja" })).toBeVisible();
    await page.getByTestId("busca-lancamento").fill("energia");
    await expect(page.getByTestId("linha-lancamento")).toHaveCount(1);
    await expect(page.getByTestId("linha-lancamento")).toContainText("Conta de energia e internet");
    await page.getByTestId("busca-lancamento").fill("");
    // o cartão filtra pela situação
    await page.getByTestId("cartao-pagos").click();
    await expect(page.getByText("Nada encontrado")).toBeVisible();
  });

  test("recebe em lote", async () => {
    await page.goto("/financeiro/contas-a-receber/novo");
    await page.getByTestId("lanc-descricao").fill("Venda a prazo");
    await page.getByTestId("lanc-valor").fill("500,00");
    await escolherOpcao(page, "Buscar cliente", "Serra", /Mercado Serra/);
    await escolherDaLista(page.getByTestId("lanc-plano"), { label: "2.1.1 - Vendas de produtos" });
    await page.getByTestId("salvar-lancamento").click();
    // a numeração é uma só por loja (pagar e receber dividem o mesmo contador); espera a tela do lançamento, que é estável
    await expect(page).toHaveURL(/\/contas-a-receber\/[0-9a-f-]{36}$/);
    await expect(page.getByTestId("link-entidade")).toHaveAttribute("href", /\/cadastros\/clientes\/[0-9a-f-]{36}$/); // o cliente abre o cadastro

    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").first().getByRole("checkbox").check();
    await page.getByTestId("baixar-lote").click();
    await page.getByRole("dialog").getByRole("button", { name: "Baixar", exact: true }).click();
    await expect(page.getByText(/(?<!\d)1 baixado(?!s)/)).toBeVisible();
    await expect(page.getByTestId("linha-lancamento")).toContainText("Confirmado");
    await expect(page.getByTestId("cartao-pagos")).toContainText("R$ 500,00");
  });

  test("conta fixa gera a fatura em contas a pagar", async () => {
    await page.goto("/financeiro/contas-fixas");
    await expect(page.getByText("Nenhuma conta fixa cadastrada")).toBeVisible();
    await page.getByTestId("nova-fixa").click();
    await page.getByTestId("fixa-descricao").fill("Internet fibra");
    await page.getByTestId("fixa-valor").fill("150,00");
    await escolherDaLista(page.getByTestId("fixa-plano"), { label: "1.1.18 - Internet e telefone" });
    await page.getByTestId("salvar-fixa").click();
    await expect(page.getByText("Conta fixa salva")).toBeVisible();
    await expect(page.getByTestId("linha-fixa")).toContainText("Internet fibra");
    await expect(page.getByTestId("linha-fixa")).toContainText("Ativa");

    await page.goto("/financeiro/contas-a-pagar");
    await expect(page.getByTestId("linha-lancamento").filter({ hasText: "Internet fibra" })).toBeVisible();
  });

  test("gerenciar colunas: a escolha fica guardada e o padrão volta", async () => {
    await page.goto("/financeiro/contas-a-pagar");
    const cabecalho = (nome: string) => page.getByRole("columnheader", { name: nome, exact: true });
    await expect(cabecalho("Pagamento")).toBeVisible();
    await expect(cabecalho("Loja")).toHaveCount(0);
    await page.getByTestId("gerenciar-colunas").click();
    await page.getByRole("checkbox", { name: "Loja" }).check();
    await page.getByRole("checkbox", { name: "Plano de contas" }).check();
    await page.reload();
    await expect(cabecalho("Loja")).toBeVisible();
    await expect(cabecalho("Plano de contas")).toBeVisible();
    await page.getByTestId("gerenciar-colunas").click();
    await page.getByRole("button", { name: "Restaurar padrão" }).click();
    await expect(cabecalho("Loja")).toHaveCount(0);
    await expect(cabecalho("Plano de contas")).toHaveCount(0);

    await page.goto("/financeiro/contas-fixas");
    await expect(cabecalho("Conta bancária")).toHaveCount(0);
    await page.getByTestId("gerenciar-colunas").click();
    await page.getByRole("checkbox", { name: "Conta bancária" }).check();
    await expect(cabecalho("Conta bancária")).toBeVisible();
  });

  test("transfere entre contas e desfaz", async () => {
    await page.goto("/financeiro/transferencia");
    await expect(page.getByText("Nenhuma transferência ainda")).toBeVisible();
    await page.getByTestId("transf-origem").selectOption({ index: 1 });
    await page.getByTestId("transf-destino").selectOption({ index: 2 });
    await page.getByTestId("transf-valor").fill("50,00");
    await escolherOpcao(page, "Buscar cliente", "Serra", /Mercado Serra/); // o último campo: o cliente do destino (opcional)
    await page.getByTestId("transferir").click();
    await expect(page.getByText("Transferência realizada")).toBeVisible();
    await expect(page.getByTestId("linha-transferencia")).toContainText("R$ 50,00");
    // dois lançamentos quitados, um de cada lado
    await page.goto("/financeiro/contas-a-receber");
    await expect(page.getByTestId("linha-lancamento").filter({ hasText: "Transferência entre contas" })).toContainText("Confirmado");
    await expect(page.getByTestId("linha-lancamento").filter({ hasText: "Transferência entre contas" })).toContainText("Mercado Serra");

    await page.goto("/financeiro/transferencia");
    await page.getByRole("button", { name: /Desfazer transferência/ }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Desfazer", exact: true }).click();
    await expect(page.getByText("Transferência desfeita")).toBeVisible();
    await expect(page.getByText("Nenhuma transferência ainda")).toBeVisible();
  });

  test("não houve erro de JavaScript na página", async () => {
    expect(erros).toEqual([]);
  });
});
