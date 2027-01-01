import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { xmlNota } from "./helpers/nfe-xml";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// Etapa 5 (X-03 e X-04) — cadastros fiscais, NF-e em rascunho, importar XML e notas de compras.
// Nada aqui toca a SEFAZ: só rascunhos e XMLs fictícios (CNPJs de teste).

const run = Date.now().toString(36);
const EMAIL = `fiscal.${run}@nitrous.test`;

const configLoja = configFiscal("Mercado Fiscal Ltda", "Mercado Fiscal", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test.describe.serial("Fiscal: cadastros e notas", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    await page.clock.setFixedTime(MEIO_DIA_FISCAL); // XML, rascunhos e venda no mesmo mês em que as listas abrem
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("dock abre o submenu do Fiscal", async () => {
    await cadastrarEmpresa(page, `Mercado Fiscal ${run}`, EMAIL);
    await page.getByRole("button", { name: "Fiscal", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Fiscal" });
    await expect(menu).toBeVisible();
    for (const s of ["Notas de produtos (NF-e)", "Notas do consumidor (NFC-e)", "Impostos e certificado"]) await expect(menu.getByRole("menuitem", { name: s, exact: true })).toBeVisible();
    // MENU-62: notas de compras e a importação do XML do fornecedor ficam em Compras
    await page.getByRole("button", { name: "Compras", exact: true }).hover();
    const compras = page.getByRole("menu", { name: "Compras" });
    for (const s of ["Notas de compras", "Importar XML"]) await expect(compras.getByRole("menuitem", { name: s, exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Fiscal", exact: true }).hover();
    await menu.getByRole("menuitem", { name: "Notas de produtos (NF-e)" }).click();
    await expect(page).toHaveURL(/\/fiscal\/nfe$/);
    await expect(page.getByRole("heading", { level: 1, name: "NF-e" })).toBeVisible();
    await expect(page.getByText(/Nenhum registro de NF-e/)).toBeVisible();
  });

  test("prepara dados fiscais, cliente e produto pela API", async () => {
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    await api.post("/clientes", {
      tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
    });
    await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "50" }],
    });
  });

  test("impostos e certificado: naturezas de fábrica, grupo novo e configurações", async () => {
    await page.getByRole("tab", { name: "Impostos e certificado" }).click();
    await expect(page).toHaveURL(/\/fiscal\/auxiliares$/);
    await expect(page.getByTestId("linha-natureza")).toHaveCount(7);
    await expect(page.getByRole("row", { name: /Venda balcão/ })).toContainText("5102 · 6108");

    await page.getByRole("tab", { name: "Tributações" }).click();
    await expect(page.getByTestId("linha-grupo")).toHaveCount(12);
    await page.getByTestId("novo-grupo").click();
    await page.getByLabel("Nome do grupo").fill(`Grupo E2E ${run}`);
    await page.getByTestId("icms-situacao").selectOption("500");
    // X-57: o Simples Nacional não informa DIFAL (ADI 5469): a partilha fica desligada e sem base.
    await expect(page.getByTestId("icms-base-difal")).toHaveCount(0);
    await expect(page.getByLabel("Informar partilha de ICMS interestadual")).toBeDisabled();
    await page.getByTestId("salvar-grupo").click();
    await expect(page.getByRole("row", { name: new RegExp(`Grupo E2E ${run}`) })).toBeVisible();

    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(page.getByRole("heading", { name: "Configure a NF-e" })).toBeVisible();
    await expect(page.getByLabel("Razão social", { exact: true })).toHaveValue("Mercado Fiscal Ltda");
    await page.getByLabel("Informações complementares da NFC-e").fill("Obrigado pela preferência");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByTestId("salvar-config-fiscal")).toBeEnabled();
    await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();

    await page.getByLabel("Regime tributário", { exact: true }).selectOption("2");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByTestId("salvar-config-fiscal")).toBeEnabled();
    await page.getByRole("tab", { name: "Tributações" }).click();
    await page.getByTestId("novo-grupo").click();
    await expect(page.getByTestId("icms-situacao").locator('option[value="20"]')).toHaveCount(1);
    await page.getByTestId("icms-situacao").selectOption("20");
    // DIFAL (X-56): no regime normal, a base e o FCP da UF só aparecem quando a partilha está ligada.
    await expect(page.getByTestId("icms-base-difal")).toHaveCount(0);
    await page.getByLabel("Informar partilha de ICMS interestadual").check();
    await expect(page.getByTestId("icms-base-difal")).toBeVisible();
    await expect(page.getByLabel("Usar o FCP geral da UF de destino")).toBeVisible();
    await page.getByLabel("Informar partilha de ICMS interestadual").uncheck();
    await expect(page.getByTestId("icms-base-difal")).toHaveCount(0);
    await page.getByRole("dialog").getByRole("button", { name: "Cancelar", exact: true }).click();
    await page.getByRole("tab", { name: "Configurações" }).click();
    await page.getByLabel("Regime tributário", { exact: true }).selectOption("1");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByTestId("salvar-config-fiscal")).toBeEnabled();

    await page.getByRole("tab", { name: "Certificado digital" }).click();
    await expect(page.getByRole("heading", { name: "Selecione o certificado digital da empresa" })).toBeVisible();
    await expect(page.getByTestId("enviar-certificado")).toBeDisabled();
  });

  test("NF-e: rascunho calculado no servidor, visualizar e editar", async () => {
    await page.goto("/fiscal/nfe");
    await page.getByTestId("nova-55").first().click();
    await expect(page.getByRole("heading", { name: "Nova NF-e" })).toBeVisible();
    await expect(page.getByTestId("natureza")).not.toHaveValue("");
    await page.getByLabel("Buscar cliente ou fornecedor").fill("Serra");
    await page.getByRole("option", { name: /Mercado Serra/ }).first().click();
    await expect(page.getByText("Comercial Serra Ltda").first()).toBeVisible();
    await page.getByLabel("Buscar produto por nome, código ou leitor").fill("Arroz");
    await page.getByRole("option", { name: /Arroz 5 kg/ }).first().click();
    await page.getByLabel("Quantidade do item 1").fill("3");
    await expect(page.getByTestId("total-nota")).toContainText("60,00");
    await page.getByLabel("Tributação do item 1").click();
    await expect(page.getByRole("dialog", { name: "Tributação do item 1" })).toContainText("ICMS");
    await page.getByLabel("Grupo de tributação do item", { exact: true }).selectOption({ label: "Venda balcão" });
    await page.getByLabel("CFOP do item", { exact: true }).fill("5103");
    await page.getByRole("button", { name: "Concluir" }).click();
    await page.getByTestId("salvar-nota").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº 1");
    await expect(page.getByText("Rascunho").first()).toBeVisible();
    await page.getByRole("tab", { name: /Produtos/ }).click();
    await expect(page.getByText("CFOP 5103")).toBeVisible();

    // lista, editar pelo lápis e salvar de novo
    await page.goto("/fiscal/nfe");
    const linha = page.getByTestId("linha-nota-55");
    await expect(linha).toHaveCount(1);
    await expect(linha).toContainText("Comercial Serra Ltda");
    await expect(linha).toContainText("R$");
    await page.getByRole("button", { name: "Editar nº 1" }).click();
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
    await page.getByLabel("Tributação do item 1").click();
    const grupos = await api.get("/fiscal/tributacoes?per_page=100");
    await expect(page.getByLabel("Grupo de tributação do item", { exact: true })).toHaveValue(grupos.items.find((g: { nome: string }) => g.nome === "Venda balcão").id);
    await expect(page.getByLabel("CFOP do item", { exact: true })).toHaveValue("5103");
    await page.getByRole("button", { name: "Concluir" }).click();
    await page.getByLabel("Quantidade do item 1").fill("5");
    await expect(page.getByTestId("total-nota")).toContainText("100,00");
    await page.getByTestId("salvar-nota").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº 1");
    await expect(page.getByText("100,00").first()).toBeVisible();
    await page.getByRole("tab", { name: /Produtos/ }).click();
    await expect(page.getByText("CFOP 5103")).toBeVisible();
  });

  test("Importar XML cria a nota autorizada e os cadastros; nota emitida não edita", async () => {
    await page.goto("/fiscal/importar-xml");
    await expect(page.getByRole("heading", { name: "Importar XML" })).toBeVisible();
    await page.getByTestId("arquivos-xml").setInputFiles([
      { name: "boa.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota(CNPJ_LOJA, "Mercado Fiscal Ltda", "99999999000191", "Cliente Importado Ltda", 501)) },
      { name: "fornecedor.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", "Fornecedor Alheio Ltda", CNPJ_LOJA, "Mercado Fiscal Ltda", 502)) },
    ]);
    const res = page.getByTestId("resultado-importacao");
    await expect(res).toContainText("1 importado,");
    await expect(res).toContainText("1 com erro");
    await expect(res).toContainText("Sem assinatura");
    await expect(res).toContainText("cliente: Cliente Importado Ltda");
    await expect(res).toContainText("Notas de compras");

    await page.goto("/fiscal/nfe");
    const importada = page.getByTestId("linha-nota-55").filter({ hasText: "Cliente Importado Ltda" });
    await expect(importada).toContainText("Autorizada");
    await expect(importada).toContainText("importada");
    await importada.getByRole("button", { name: /Editar nº 501/ }).click();
    await expect(page.getByText("Esta nota já foi emitida e não pode ser editada.")).toBeVisible();
    const cli = await api.get("/clientes?q=Importado");
    expect(cli.total).toBe(1);
  });

  test("Notas de compras: importar, manifestar e gerar compra", async () => {
    await page.goto("/fiscal/notas-compras");
    await expect(page.getByRole("heading", { level: 1, name: "Notas de compras" })).toBeVisible();
    await page.getByTestId("arquivos-compras").setInputFiles([{ name: "alfa.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado Fiscal Ltda", 7001)) }]);
    await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
    const linha = page.getByTestId("linha-nota-compra").filter({ hasText: "Alfa Distribuidora Ltda" });
    await expect(linha).toContainText("Recebida");
    await expect(linha).toContainText("Sem assinatura");
    await linha.getByTestId("manifestar").click();
    await page.getByRole("radio", { name: /Confirmação da operação/ }).click();
    await page.getByTestId("registrar-manifestacao").click();
    await expect(linha).toContainText("Confirmada");
    await expect(linha).not.toContainText("não enviada");
    await linha.getByTestId("gerar-compra").click();
    await expect(page).toHaveURL(/\/estoque\/compras-produtos\/nova$/);
    await expect(page.getByText("Produto do XML 7001").first()).toBeVisible();
    await expect(page.getByText("Sem assinatura", { exact: true })).toBeVisible();
  });

  test("Consulta de compras na SEFAZ respeita a espera", async () => {
    // data-real: o simulador data a nota consultada com o dia do servidor, e ela tem de cair no mês em que a lista abre
    await page.clock.setFixedTime(new Date());
    await page.goto("/fiscal/notas-compras");
    await page.getByRole("button", { name: "Consultar notas na SEFAZ" }).click();
    await expect(page.getByText(/1 documento.*SIMULAÇÃO/)).toBeVisible();
    const nota = page.getByTestId("linha-nota-compra").filter({ hasText: "FORNECEDOR SIMULADO" });
    await nota.getByTestId("manifestar").click();
    await page.getByRole("radio", { name: /Ciência da operação/ }).click();
    await page.getByTestId("registrar-manifestacao").click();
    await expect(nota).toContainText("Ciência");
    await page.getByRole("button", { name: "Consultar notas na SEFAZ" }).click();
    // o aviso da 1ª consulta pode ainda estar na tela
    await expect(page.getByText(/1 documento.*SIMULAÇÃO/).last()).toBeVisible();
    await page.getByRole("button", { name: "Consultar notas na SEFAZ" }).click();
    await expect(page.getByText(/Aguarde até/)).toBeVisible();
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  });

  test("Venda vira rascunho de NF-e pelo menu da lista", async () => {
    const sits = await api.get("/situacoes-pedido");
    const formas = await api.get("/formas-pagamento");
    const clientes = await api.get("/clientes?q=Serra");
    const produtos = await api.get("/produtos?q=Arroz");
    await api.post("/vendas", {
      cliente_id: clientes.items[0].id, data: DIA_FISCAL, situacao_id: sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto").id,
      itens: [{ item_id: produtos.items[0].id, quantidade: "4", valor_unit: "20,00" }], parcelas: [{ vencimento: DIA_FISCAL, valor: "80", forma_id: formas[0].id }],
    });
    await page.goto("/vendas");
    await page.getByRole("checkbox", { name: /Selecionar nº/ }).first().check();
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByRole("button", { name: "Gerar NF-e", exact: true }).click();
    await expect(page).toHaveURL(/\/fiscal\/nfe\/[0-9a-f-]+\/editar$/);
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
    await expect(page.getByTestId("total-nota")).toContainText("80,00");
  });

  test("NFC-e: lista vazia, formulário curto e rascunho com pagamento", async () => {
    await page.goto("/fiscal/nfce");
    await expect(page.getByRole("heading", { level: 1, name: "Notas do consumidor" })).toBeVisible();
    await expect(page.getByText(/Nenhum registro de NFC-e/)).toBeVisible();
    await page.getByTestId("nova-65").first().click();
    await expect(page.getByRole("heading", { name: "Nova NFC-e" })).toBeVisible();
    await page.getByLabel("Buscar produto por nome, código ou leitor").fill("Arroz");
    await page.getByRole("option", { name: /Arroz 5 kg/ }).first().click();
    await page.getByLabel("Quantidade do item 1").fill("2");
    await expect(page.getByTestId("total-nota")).toContainText("40,00");
    await page.getByTestId("add-pagamento").click();
    await page.getByLabel("Forma do pagamento 1").selectOption({ label: "Dinheiro" });
    await page.getByTestId("salvar-nota").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NFC-e nº 1");
    await page.getByRole("button", { name: "Gerar financeiro", exact: true }).click();
    await expect(page.getByText("Financeiro gerado", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Ver no financeiro", exact: true }).click();
    await expect(page).toHaveURL(/contas-a-receber.*origem=nota/);
    await expect(page.getByRole("table")).toContainText("40,00");
    await page.goto("/fiscal/nfce");
    await expect(page.getByTestId("linha-nota-65")).toHaveCount(1);
  });
});
