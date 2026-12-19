import { diaDoMes, formatarBR, somarDias, somarMeses } from "./datas";
import { expect, test, type Page } from "@playwright/test";
import { lerDownload } from "./helpers/arquivos";
import { cadastrarEmpresa } from "./helpers/empresa";

// Migração do GestãoClick por planilha: pessoas → itens → saldos → contas em aberto, com prévia, relatório de erros e reimportação.
// As planilhas são fictícias (CSV com ";" e acentos em Latin-1, como o GestãoClick exporta).

const run = Date.now().toString(36);

const latin1 = (s: string) => Buffer.from(s, "latin1");

const CLIENTES = `Nome/Razão Social;CPF/CNPJ;E-mail;Telefone;Cidade;UF;Limite de Crédito
Mercadinho Bom Preço Ltda;04.221.987/0001-25;compras@bompreco.nitrous.test;(75) 3221-6181;Feira de Santana;BA;"1.500,00"
Ana Paula Ribeiro;529.982.247-25;ana@nitrous.test;(75) 99104-9960;Salvador;BA;
Cliente com CPF errado;111.111.111-11;;;;;
`;

const PRODUTOS = `Código;Código de Barras;Nome;Grupo;Unidade;Preço de Custo;Valor de Venda;NCM
CAFE500;7891000100103;Café torrado 500 g;Mercearia;PCT;"12,50";"19,90";0901.21.00
AGUA500;7894900011517;Água mineral 500 ml;Bebidas;GFA;"1,20";"2,50";22011000
`;

const SALDOS = `Código;Nome;Quantidade em Estoque;Custo
CAFE500;Café torrado 500 g;48;"12,50"
AGUA500;Água mineral 500 ml;"1.200";
`;

const CONTAS = `Nº Documento;Cliente;CPF/CNPJ;Data de Emissão;Data de Vencimento;Valor Total;Descrição
1001;Mercadinho Bom Preço Ltda;04.221.987/0001-25;${formatarBR(somarMeses(diaDoMes(1), -1))};${formatarBR(diaDoMes(15))};"1.250,40";Venda a prazo
1002;Ana Paula Ribeiro;529.982.247-25;${formatarBR(somarDias(somarMeses(diaDoMes(1), -1), 4))};${formatarBR(somarDias(somarMeses(diaDoMes(1), -1), 19))};"300,00";
`;

async function enviar(page: Page, tipo: string, nome: string, buffer: Buffer) {
  await page.getByTestId(`tipo-${tipo}`).click();
  await page.getByTestId("arquivo-migracao").setInputFiles({ name: nome, mimeType: "text/csv", buffer });
  await expect(page.getByRole("heading", { name: "Confira as colunas" })).toBeVisible();
}

async function conferir(page: Page) {
  await page.getByTestId("conferir-migracao").click();
  await expect(page.getByRole("heading", { name: "Confira antes de importar" })).toBeVisible();
}

test.describe.serial("Migração do GestãoClick", () => {
  let page: Page;
  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage();
  });
  test.afterAll(async () => page.close());

  test("abre o assistente pelo menu Configurações", async () => {
    await cadastrarEmpresa(page, `Migracao E2E ${run}`, `admin.${run}@nitrous.test`);
    await page.getByRole("button", { name: "Configurações" }).hover();
    const menu = page.getByRole("menu", { name: "Configurações" });
    await menu.getByRole("menuitem", { name: "Migrar do GestãoClick" }).click();
    await expect(page).toHaveURL(/\/configuracoes\/migracao-gestaoclick$/);
    await expect(page.getByRole("heading", { name: "Migrar do GestãoClick", level: 1 })).toBeVisible();
    // planilha que não é planilha: o sistema recusa e o assistente continua no primeiro passo
    await page.getByTestId("arquivo-migracao").setInputFiles({ name: "foto.png", mimeType: "image/png", buffer: Buffer.from("\x89PNG") });
    await expect(page.getByText("Envie uma planilha .xlsx ou .csv")).toBeVisible();
  });

  test("clientes: prévia sem gravar, importação e relatório de erros", async () => {
    await enviar(page, "pessoas", "clientes.csv", latin1(CLIENTES));
    // as colunas foram ligadas pelo nome, mesmo com acento, barra e maiúsculas
    await expect(page.getByLabel("Campo para CPF/CNPJ")).toHaveValue("documento");
    await expect(page.getByLabel("Campo para Limite de Crédito")).toHaveValue("limite_credito");
    await conferir(page);
    await expect(page.getByTestId("previa-criar")).toHaveText("2");
    await expect(page.getByTestId("previa-atualizar")).toHaveText("0");
    await expect(page.getByTestId("previa-erros")).toHaveText("1");
    await expect(page.locator("tr.linha-erro")).toContainText("CPF inválido");
    await expect(page.locator("tr.linha-erro")).toContainText("CPF/CNPJ"); // a coluna da planilha
    // nada foi gravado: a lista de clientes continua vazia
    await page.goto("/cadastros/clientes");
    await expect(page.getByText("Cadastre o primeiro cliente")).toBeVisible();

    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "pessoas", "clientes.csv", latin1(CLIENTES));
    await conferir(page);
    await page.getByTestId("confirmar-migracao").click();
    await expect(page.getByTestId("migracao-concluida")).toContainText("2 novos · 0 atualizados");
    const baixar = page.waitForEvent("download");
    await page.getByTestId("baixar-relatorio").click();
    const csv = await lerDownload(await baixar, "utf8");
    expect(csv).toContain("CPF inválido");
    expect(csv).toContain("Linha;Coluna");

    await page.goto("/cadastros/clientes");
    await expect(page.locator("tbody")).toContainText("Mercadinho Bom Preço Ltda");
    await expect(page.locator("tbody")).toContainText("Ana Paula Ribeiro");
  });

  test("a mesma planilha de clientes atualiza, não duplica", async () => {
    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "pessoas", "clientes.csv", latin1(CLIENTES));
    await conferir(page);
    await expect(page.getByTestId("previa-criar")).toHaveText("0");
    await expect(page.getByTestId("previa-atualizar")).toHaveText("2");
    await page.getByTestId("confirmar-migracao").click();
    await expect(page.getByTestId("migracao-concluida")).toContainText("0 novos · 2 atualizados");
    await page.goto("/cadastros/clientes");
    await expect(page.locator("tbody tr")).toHaveCount(2);
  });

  test("produtos e saldos de estoque", async () => {
    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "itens", "produtos.csv", latin1(PRODUTOS));
    await expect(page.getByLabel("Campo para Preço de Custo")).toHaveValue("custo");
    await conferir(page);
    await expect(page.getByTestId("previa-criar")).toHaveText("2");
    await page.getByTestId("confirmar-migracao").click();
    await expect(page.getByTestId("migracao-concluida")).toContainText("2 novos");
    await page.goto("/itens/produtos");
    await expect(page.locator("tbody")).toContainText("Café torrado 500 g");

    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "saldos", "estoque.csv", latin1(SALDOS));
    await conferir(page);
    await expect(page.getByTestId("previa-criar")).toHaveText("2");
    await page.getByTestId("confirmar-migracao").click();
    await expect(page.getByTestId("migracao-concluida")).toContainText("2 novos");
    await page.goto("/itens/produtos");
    const cafe = page.locator("tbody tr", { hasText: "Café torrado 500 g" });
    await expect(cafe).toContainText("48");
    await expect(page.locator("tbody tr", { hasText: "Água mineral" })).toContainText("1.200");

    // o mesmo arquivo de saldos não entra duas vezes
    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "saldos", "estoque.csv", latin1(SALDOS));
    await page.getByTestId("conferir-migracao").click();
    await expect(page.getByText("já foi importada")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Confira as colunas" })).toBeVisible();
  });

  test("contas a receber em aberto", async () => {
    await page.goto("/configuracoes/migracao-gestaoclick");
    await enviar(page, "contas", "receber.csv", latin1(CONTAS));
    await expect(page.getByLabel("Campo para Data de Vencimento")).toHaveValue("vencimento");
    await conferir(page);
    await expect(page.getByTestId("previa-criar")).toHaveText("2");
    await page.getByTestId("confirmar-migracao").click();
    await expect(page.getByTestId("migracao-concluida")).toContainText("2 novos");
    await page.goto("/financeiro/contas-a-receber");
    await expect(page.locator("tbody")).toContainText("Doc. 1001");
    await expect(page.locator("tbody")).toContainText("1.250,40");
    // histórico de lotes
    await page.goto("/configuracoes/migracao-gestaoclick");
    await page.getByRole("button", { name: "Lotes importados" }).click();
    await expect(page.getByRole("dialog")).toContainText("receber.csv");
    await expect(page.getByRole("dialog")).toContainText("clientes.csv");
  });

  // Uma importação que caiu no meio fica "importando". A API não tem como produzir esse estado pela tela, então a lista e a
  // resposta do servidor são simuladas aqui; o que se confere é o botão: aparece só nesse lote e chama "confirmar" de novo.
  test("lote interrompido: botão Retomar chama a confirmação de novo", async () => {
    const lote = (id: string, status: string, arquivo: string) => ({ id, tipo: "pessoas", arquivo, status, colunas: [], mapeamento: {}, campos: [], amostra: [], parametros: {}, total: 3, criados: 2, atualizados: 0, com_erro: 0, erros: [], criado_em: new Date().toISOString() });
    let confirmou = "";
    let concluido = false;
    await page.route("**/v1/migracao-gestaoclick/lotes", (rota) => {
      if (rota.request().method() !== "GET") return rota.fallback();
      return rota.fulfill({ json: [lote("11111111-1111-4111-8111-111111111111", concluido ? "concluida" : "importando", "interrompido.csv"), lote("22222222-2222-4222-8222-222222222222", "concluida", "pronto.csv")] });
    });
    await page.route("**/v1/migracao-gestaoclick/lotes/*/confirmar", (rota) => {
      confirmou = rota.request().url();
      concluido = true;
      return rota.fulfill({ json: { ...lote("11111111-1111-4111-8111-111111111111", "concluida", "interrompido.csv"), criados: 3 } });
    });
    await page.goto("/configuracoes/migracao-gestaoclick");
    await page.getByRole("button", { name: "Lotes importados" }).click();
    const dialogo = page.getByRole("dialog");
    await expect(dialogo.getByText("Interrompido", { exact: true })).toBeVisible();
    await expect(dialogo.getByTestId("retomar-lote")).toHaveCount(1); // o lote concluído não tem o botão
    await dialogo.getByTestId("retomar-lote").click();
    await expect.poll(() => confirmou).toContain("/lotes/11111111-1111-4111-8111-111111111111/confirmar");
    await expect(dialogo.getByTestId("retomar-lote")).toHaveCount(0);
    await expect(page.getByText("Importação concluída: 3 novos")).toBeVisible();
    await page.unroute("**/v1/migracao-gestaoclick/lotes");
    await page.unroute("**/v1/migracao-gestaoclick/lotes/*/confirmar");
  });
});
