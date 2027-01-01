import { compacta, competenciaAtual, diaDoMes, formatarBR } from "./datas";
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { ofx } from "./helpers/ofx";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { escolherDaLista } from "./helpers/listas";

// Etapa 4 (F-07) — Conciliação bancária por OFX: importar o extrato, conferir linha a linha, conciliar, criar lançamento, ignorar e desfazer.

const run = Date.now().toString(36);
const EMAIL = `conciliacao.${run}@nitrous.test`;

const EXTRATO = ofx([
  { data: compacta(diaDoMes(6)), valor: "2500.00", fitid: "E2E1", memo: "PIX RECEBIDO CLIENTE EXEMPLO" },
  { data: compacta(diaDoMes(5)), valor: "-842.30", fitid: "E2E2", memo: "DEB AUT ENERGIA EXEMPLO" },
  { data: compacta(diaDoMes(7)), valor: "-39.90", fitid: "E2E3", memo: "TARIFA PACOTE DE SERVICOS" },
  { data: compacta(diaDoMes(7)), valor: "-10.00", fitid: "E2E4", memo: "CESTA DE RELACIONAMENTO" },
]);

test.describe.serial("Conciliação bancária", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let receberId = "";
  let pagarId = "";
  let conferirUrl = "";
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  const arquivo = (nome: string, conteudo: string) => ({ name: nome, mimeType: "application/x-ofx", buffer: Buffer.from(conteudo, "latin1") });
  const linha = (texto: string | RegExp) => page.getByTestId("linha-ext").filter({ hasText: texto });

  test("prepara a empresa, um recebimento e um pagamento", async () => {
    await cadastrarEmpresa(page, `Mercado Conciliação ${run}`, EMAIL);
    api = await apiLogada(page.request, EMAIL);
    const base = { competencia: competenciaAtual(), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api) };
    receberId = (await api.post("/financeiro/contas-a-receber", { ...base, descricao: "Venda 5121", valor: "2.500,00", vencimento: diaDoMes(6), plano_conta_id: await planoDeContas(api, "receita") })).id;
    pagarId = (await api.post("/financeiro/contas-a-pagar", { ...base, descricao: "Energia elétrica", valor: "842,30", vencimento: diaDoMes(5), plano_conta_id: await planoDeContas(api, "tributos") })).id;
  });

  test("Contas, plano e categorias leva à conciliação; o Open Finance fica só como botão", async () => {
    await page.goto("/financeiro/auxiliares");
    await expect(page.getByTestId("importar-extrato-conta")).toBeVisible();
    await page.getByRole("tab", { name: "Conciliação bancária" }).click();
    await expect(page).toHaveURL(/\/financeiro\/conciliacao$/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Conciliação bancária");
    await expect(page.getByText("Nenhuma conciliação registrada")).toBeVisible();
    // MENU-62: a conciliação está no grupo «Banco e cartões» do menu; a fileira do Financeiro marca ela, não mais a configuração
    await expect(page.getByRole("tab", { name: "Conciliação bancária" })).toHaveAttribute("aria-selected", "true");
    await expect(page.getByTestId("open-finance")).toBeDisabled();
  });

  test("recusa arquivo que não é OFX e mostra a prévia sem gravar nada", async () => {
    await page.getByTestId("importar-extrato").click();
    const modal = page.getByRole("dialog", { name: "Importar extrato bancário" });
    await expect(modal.getByTestId("extrato-importar")).toBeDisabled();
    await modal.getByTestId("extrato-arquivo").setInputFiles(arquivo("planilha.ofx", "data;valor\n01/11/2026;10,00\n"));
    await expect(modal.getByTestId("extrato-erro")).toContainText("não parece ser um extrato OFX");
    await expect(modal.getByTestId("extrato-importar")).toBeDisabled();

    await modal.getByTestId("extrato-arquivo").setInputFiles(arquivo("EXTRATO_NOV.OFX", EXTRATO));
    const previa = modal.getByTestId("extrato-previa");
    await expect(previa).toContainText(formatarBR(diaDoMes(1)));
    await expect(previa).toContainText("R$ 2.500,00");
    await expect(previa).toContainText("R$ 892,20");
    await expect(modal.getByTestId("extrato-importar")).toHaveText("Importar 4 linhas");
    // a prévia não grava: a lista continua vazia
    expect((await api.get("/financeiro/extratos")).total).toBe(0);
  });

  test("importa o extrato e abre a conferência com as sugestões", async () => {
    const modal = page.getByRole("dialog", { name: "Importar extrato bancário" });
    await modal.getByTestId("extrato-importar").click();
    await expect(page).toHaveURL(/\/financeiro\/conciliacao\/[0-9a-f-]{36}$/);
    conferirUrl = new URL(page.url()).pathname;
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Conferência do extrato");
    await expect(page.getByTestId("progresso")).toContainText("0 de 4 linhas resolvidas");
    await expect(page.getByTestId("linha-ext")).toHaveCount(4);
    await expect(linha("PIX RECEBIDO")).toContainText("Sugestão");
    await expect(linha("DEB AUT ENERGIA")).toContainText("Sugestão");
    await expect(linha("TARIFA")).toContainText("Sem correspondência");
  });

  test("concilia o recebimento: baixa com a data do banco", async () => {
    await linha("PIX RECEBIDO").click();
    const detalhe = page.getByTestId("detalhe-linha");
    await expect(detalhe).toContainText("Recebimento");
    await expect(detalhe).toContainText("Venda 5121");
    await expect(detalhe).toContainText("Exata (valor e vencimento)");
    await page.getByTestId("conciliar").click();
    // a mensagem aparece no aviso e na linha conciliada; basta uma delas visível
    await expect(page.getByText("Conciliada: lançamento baixado com a data do banco").last()).toBeVisible();
    await expect(page.getByTestId("progresso")).toContainText("1 de 4 linhas resolvidas");
    expect((await api.get(`/financeiro/contas-a-receber/${receberId}`)).status).toBe("confirmado");
  });

  test("escolhe outro lançamento na busca manual", async () => {
    await linha("DEB AUT ENERGIA").click();
    await page.getByTestId("escolher-outro").click();
    const modal = page.getByRole("dialog", { name: "Selecionar outro lançamento" });
    await modal.getByTestId("candidato-busca").fill("Energia");
    await expect(modal.getByTestId("candidato")).toHaveCount(1);
    await expect(modal.getByTestId("candidato")).toContainText("Energia elétrica");
    await modal.getByTestId("usar-candidato").click();
    // a mensagem aparece no aviso e na linha conciliada; basta uma delas visível
    await expect(page.getByText("Conciliada: lançamento baixado com a data do banco").last()).toBeVisible();
    await expect(page.getByTestId("progresso")).toContainText("2 de 4 linhas resolvidas");
    expect((await api.get(`/financeiro/contas-a-pagar/${pagarId}`)).status).toBe("confirmado");
  });

  test("cria um lançamento a partir da linha da tarifa", async () => {
    await linha("TARIFA").click();
    await page.getByTestId("criar-lancamento").click();
    const modal = page.getByRole("dialog", { name: "Criar pagamento a partir da linha" });
    await expect(modal).toContainText("R$ 39,90");
    await escolherDaLista(modal.getByTestId("criar-plano"), { label: "1.1.2 - Assessorias e associações" });
    await modal.getByTestId("criar-confirmar").click();
    await expect(page.getByText("Lançamento criado e baixado com a data do banco")).toBeVisible();
    await expect(page.getByTestId("progresso")).toContainText("3 de 4 linhas resolvidas");
  });

  test("ignora a última linha e conclui a conciliação", async () => {
    await expect(page.getByTestId("concluir")).toBeDisabled();
    await linha("CESTA").click();
    await page.getByTestId("ignorar").click();
    await expect(page.getByText("Linha ignorada")).toBeVisible();
    await expect(page.getByTestId("progresso")).toContainText("4 de 4 linhas resolvidas");
    await expect(page.getByText("Nenhuma linha pendente. Tudo foi conferido.")).toBeVisible();
    await expect(page.getByTestId("concluir")).toBeEnabled();
  });

  test("desfaz a conciliação: o lançamento volta a ficar em aberto", async () => {
    await page.getByTestId("filtro-conciliada").click();
    await expect(page.getByTestId("linha-ext")).toHaveCount(3);
    await linha("PIX RECEBIDO").click();
    await expect(page.getByTestId("detalhe-linha")).toContainText("A baixa foi registrada por esta conciliação");
    await page.getByTestId("desfazer").click();
    await page.getByRole("dialog").getByRole("button", { name: "Desfazer" }).click();
    await expect(page.getByText("Linha retornada para pendente")).toBeVisible();
    await expect(page.getByTestId("progresso")).toContainText("3 de 4 linhas resolvidas");
    expect((await api.get(`/financeiro/contas-a-receber/${receberId}`)).status).not.toBe("confirmado");
    await page.getByTestId("filtro-pendente").click();
    await expect(linha("PIX RECEBIDO")).toContainText("Sugestão");
    await page.getByTestId("conciliar").click();
    await expect(page.getByTestId("progresso")).toContainText("4 de 4 linhas resolvidas");
  });

  test("reimportar o mesmo arquivo não repete nenhuma linha", async () => {
    await page.goto("/financeiro/conciliacao");
    await expect(page.getByTestId("linha-extrato")).toHaveCount(1);
    await expect(page.getByTestId("linha-extrato")).toContainText("Concluída");
    await expect(page.getByTestId("linha-extrato")).toContainText("4 de 4");
    await page.getByTestId("importar-extrato").click();
    const modal = page.getByRole("dialog", { name: "Importar extrato bancário" });
    await modal.getByTestId("extrato-arquivo").setInputFiles(arquivo("EXTRATO_NOV.OFX", EXTRATO));
    await expect(modal.getByTestId("extrato-previa")).toContainText("Todas as linhas deste arquivo já estão importadas");
    await expect(modal.getByTestId("extrato-importar")).toBeDisabled();
  });

  test("a conta bancária deixa de contar conciliação pendente e a conferência reabre", async () => {
    expect((await api.get("/financeiro/contas-bancarias")).conciliacoes_pendentes).toBe(0);
    await page.goto(conferirUrl);
    await page.getByTestId("filtro-todas").click();
    await expect(page.getByTestId("linha-ext")).toHaveCount(4);
    await expect(page.getByTestId("progresso")).toContainText("4 de 4 linhas resolvidas");
    expect(erros).toEqual([]);
  });
});
