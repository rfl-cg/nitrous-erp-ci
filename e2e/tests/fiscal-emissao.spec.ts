import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// Etapa 5 (X-05) — emissão e eventos da NF-e e da NFC-e, DANFE, e-mail, inutilização e "Emitir nota" na venda.
// A API do E2E roda com NITROUS_FISCAL_EMISSOR=simulado: nada vai à SEFAZ e toda nota sai marcada "sem valor fiscal".
// Nomes de destinatário "SIMULAR REJEICAO", "SIMULAR DENEGACAO" e "SIMULAR CHAVE DIVERGENTE" provocam a resposta correspondente do emissor simulado.

const run = Date.now().toString(36);
const EMAIL = `emissao.${run}@nitrous.test`;

const configLoja = configFiscal("Mercado Emissao Ltda", "Mercado Emissao", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test.describe.serial("Fiscal: emissão e eventos", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let natureza: string;
  let natBalcao: string;
  let arroz: string;
  let clienteId: string;
  let notaId = "";
  let tokenLink = "";
  let erros: string[];

  /** Rascunho de NF-e pela API (o destinatário completo evita a rejeição por IBGE). */
  // data-real: a nota emitida leva a hora do envio (a SEFAZ exige dhEmi ≈ agora) e as listas abrem no mês corrente; nada aqui confere data
  const rascunho = async (nome: string) =>
    (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: arroz, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };

  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("prepara empresa, dados fiscais, cliente e produto", async () => {
    await cadastrarEmpresa(page, `Mercado Emissao ${run}`, EMAIL);
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    const cli = await api.post("/clientes", {
      tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1, email: "compras@nitrous.test",
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "Vila Sem Código E2E", uf: "SP" }],
    });
    clienteId = cli.id;
    const prod = await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    arroz = prod.id;
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
    natBalcao = nats.items.find((n: { nome: string }) => n.nome === "Venda balcão").id;
  });

  test("Cadastrar e emitir: sem o código IBGE o rascunho fica salvo; completando, a nota é autorizada", async () => {
    await page.goto("/fiscal/nfe");
    await page.getByTestId("nova-55").first().click();
    await expect(page.getByRole("heading", { name: "Nova NF-e" })).toBeVisible();
    await page.getByLabel("Natureza da operação").selectOption({ label: "5102 - Venda de mercadoria" });
    await page.getByLabel("Buscar cliente ou fornecedor").fill("Serra");
    await page.getByRole("option", { name: /Mercado Serra/ }).first().click();
    await page.getByLabel("Buscar produto por nome, código ou leitor").fill("Arroz");
    await page.getByRole("option", { name: /Arroz 5 kg/ }).first().click();
    // ROB-16: o milhar digitado conta («1.000,5» é mil e meio, não «1.000.5»); depois volta para 2
    await page.getByLabel("Quantidade do item 1").fill("1.000,5");
    await expect(page.getByTestId("total-nota")).toContainText("20.010,00");
    await page.getByLabel("Quantidade do item 1").fill("2");
    await expect(page.getByTestId("total-nota")).toContainText("40,00");
    await page.getByTestId("salvar-emitir-nota").click();
    // a validação barra o envio: nada vai à SEFAZ e o rascunho fica salvo na tela da nota
    await expect(page.getByText(/IBGE/).first()).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº 1");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Rascunho");
    notaId = page.url().split("/").pop()!;

    await page.getByTestId("menu-editar").click();
    await page.getByTestId("editar-nota").click();
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
    await page.locator(".fis-dest-resumo").getByRole("button", { name: "Editar" }).click();
    await page.getByLabel("Código IBGE do município").fill("3550308");
    await page.getByTestId("salvar-emitir-nota").click();
    await expect(page.getByText(/NF-e nº 1 autorizada/).first()).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Autorizada");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("simulação");
    // nota emitida não edita mais, nem emite de novo
    await expect(page.getByTestId("emitir-nota")).toHaveCount(0);
  });

  test("DANFE: chave e link nos detalhes, impressão, link público sem login e XML", async ({ browser }) => {
    await page.goto(`/fiscal/nfe/${notaId}`);
    await page.getByRole("tab", { name: "Detalhes" }).click();
    await expect(page.getByText(/\b\d{44}\b/).first()).toBeVisible();
    await expect(page.getByTestId("link-danfe")).toContainText("/nfe/danfe/");
    tokenLink = new URL((await page.getByTestId("link-danfe").textContent())!.trim()).pathname;

    // imprimir DANFE (A4) numa aba nova, sem o menu
    await page.getByRole("button", { name: /Compartilhar/ }).click();
    const [aba] = await Promise.all([page.waitForEvent("popup"), page.getByTestId("imprimir-danfe").click()]);
    await expect(aba.getByTestId("danfe-a4")).toBeVisible();
    await expect(aba.getByTestId("danfe-a4")).toContainText("Comercial Serra Ltda");
    await expect(aba.getByTestId("danfe-aviso")).toContainText("SIMULAÇÃO");
    await expect(aba.getByTestId("danfe-chave")).toContainText(/\d{4} \d{4}/);
    await aba.close();

    // o cliente abre o link público, sem login
    const ctx = await browser.newContext({ locale: "pt-BR" });
    const publica = await ctx.newPage();
    await publica.goto(tokenLink);
    await expect(publica.getByTestId("danfe-a4")).toContainText("Comercial Serra Ltda");
    await expect(publica.getByRole("button", { name: /Imprimir ou salvar em PDF/ })).toBeVisible();
    await publica.goto("/nfe/danfe/token-que-nao-existe");
    await expect(publica.getByText("Link não encontrado")).toBeVisible();
    await ctx.close();

    // baixar o XML
    await page.getByRole("button", { name: /Compartilhar/ }).click();
    const [dl] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Baixar XML" }).click()]);
    expect(dl.suggestedFilename()).toMatch(/\.xml$/);
  });

  test("e-mail: envia o link e o XML e registra na aba Envios", async () => {
    await page.goto(`/fiscal/nfe/${notaId}`);
    await page.getByRole("button", { name: /Compartilhar/ }).click();
    await page.getByTestId("enviar-email").click();
    await page.getByTestId("email-para").fill("cliente.danfe@nitrous.test");
    await page.getByTestId("enviar-email-nota").click();
    await expect(page.getByText(/E-mail enviado para cliente\.danfe@nitrous\.test/)).toBeVisible();
    await page.getByRole("tab", { name: "Envios" }).click();
    await expect(page.getByTestId("lista-envios")).toContainText("cliente.danfe@nitrous.test");
    await expect(page.getByTestId("lista-envios")).toContainText(".xml");
  });

  test("carta de correção: de 15 a 1000 caracteres, histórico e lista de cartas", async () => {
    await page.goto(`/fiscal/nfe/${notaId}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("carta-correcao").click();
    await page.getByTestId("texto-carta").fill("curta");
    await expect(page.getByTestId("enviar-carta")).toBeDisabled();
    await page.getByTestId("texto-carta").fill("Correção do endereço de entrega informado no pedido");
    await page.getByTestId("enviar-carta").click();
    await expect(page.getByText("Carta de correção nº 1 registrada")).toBeVisible();
    await page.getByRole("tab", { name: "Histórico" }).click();
    await expect(page.getByText("Carta de correção 1 registrada")).toBeVisible();

    await page.goto("/fiscal/nfe");
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("abrir-cartas").click();
    await expect(page.getByTestId("lista-cartas")).toContainText("Correção do endereço de entrega");
    await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).first().click();
  });

  test("cancelamento: justificativa de 15 a 255 caracteres e a nota fica Cancelada", async () => {
    await page.goto(`/fiscal/nfe/${notaId}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("cancelar-nota").click();
    await page.getByTestId("justificativa-cancelamento").fill("Erro simples");
    await expect(page.getByTestId("confirmar-cancelamento")).toBeDisabled();
    await page.getByTestId("justificativa-cancelamento").fill("Pedido cancelado pelo cliente antes da entrega");
    await page.getByTestId("confirmar-cancelamento").click();
    await expect(page.getByText(/NF-e nº 1 cancelada/)).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cancelada");
    await page.getByRole("tab", { name: "Histórico" }).click();
    await expect(page.locator(".timeline-v li").filter({ hasText: /^Cancelada/ })).toHaveCount(1);
    // cancelada: não cancela nem corrige de novo
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-nota")).toHaveCount(0);
    await expect(page.getByTestId("carta-correcao")).toHaveCount(0);
  });

  test("Emitir selecionadas: autorizada, rejeitada e denegada, cada uma com o seu motivo", async () => {
    await rascunho("Comercial Normal Ltda");
    await rascunho("SIMULAR REJEICAO Ltda");
    await rascunho("SIMULAR DENEGACAO Ltda");
    await page.goto("/fiscal/nfe");
    const linhas = page.getByTestId("linha-nota-55");
    for (const nome of ["Comercial Normal", "SIMULAR REJEICAO", "SIMULAR DENEGACAO"]) await linhas.filter({ hasText: nome }).getByRole("checkbox").check();
    await page.getByRole("button", { name: /Mais ações \(3\)/ }).click();
    await page.getByTestId("emitir-selecionadas").click();
    await page.getByRole("dialog").getByRole("button", { name: "Emitir", exact: true }).click();
    const res = page.getByTestId("resultado-lote");
    await expect(res).toContainText("Autorizada");
    await expect(res).toContainText("Rejeitada");
    await expect(res).toContainText("Denegada");
    await expect(res).toContainText("NCM inexistente");
    await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).first().click();
    await expect(linhas.filter({ hasText: "Comercial Normal" })).toContainText("Autorizada");
    const rej = linhas.filter({ hasText: "SIMULAR REJEICAO" });
    await expect(rej).toContainText("Rejeitada");
    await expect(rej).toContainText("NCM inexistente");
    await expect(linhas.filter({ hasText: "SIMULAR DENEGACAO" })).toContainText("Denegada");

    // a rejeitada continua editável: abre pelo lápis (e a autorizada não)
    await rej.getByRole("button", { name: /Editar nº/ }).click();
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
  });

  test("emitir uma nota pelo botão da linha da lista", async () => {
    await rascunho("Comercial Linha Ltda");
    await page.goto("/fiscal/nfe");
    const linha = page.getByTestId("linha-nota-55").filter({ hasText: "Comercial Linha" });
    await expect(linha).toContainText("Rascunho");
    await linha.getByRole("button", { name: /Emitir nº/ }).click();
    await expect(page.getByText(/autorizada \(simulação/).first()).toBeVisible();
    await expect(linha).toContainText("Autorizada");
    await expect(linha).toContainText("simulação");
    await expect(linha.getByRole("button", { name: /Emitir nº/ })).toHaveCount(0);
  });

  test("inutilizar numeração: faixa, justificativa e lista", async () => {
    await page.goto("/fiscal/nfe");
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("abrir-inutilizar").click();
    await page.getByTestId("inutilizar-inicial").fill("900");
    await page.getByTestId("inutilizar-final").fill("901");
    await page.getByTestId("inutilizar-justificativa").fill("curta");
    await expect(page.getByTestId("confirmar-inutilizacao")).toBeDisabled();
    await page.getByTestId("inutilizar-justificativa").fill("Numeração pulada por falha do sistema");
    await page.getByTestId("confirmar-inutilizacao").click();
    await expect(page.getByText("Numeração inutilizada", { exact: true })).toBeVisible();
    await expect(page.getByTestId("lista-inutilizacoes")).toContainText("900 a 901");
    await expect(page.getByTestId("lista-inutilizacoes")).toContainText("Homologada");
  });

  test("venda: Emitir nota gera o rascunho, mostra o que falta e a nota continua ligada à venda", async () => {
    const sits = await api.get("/situacoes-pedido");
    const formas = await api.get("/formas-pagamento");
    const venda = await api.post("/vendas", {
      cliente_id: clienteId, data: DIA_FISCAL, situacao_id: sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto").id,
      itens: [{ item_id: arroz, quantidade: "3", valor_unit: "20,00" }], parcelas: [{ vencimento: DIA_FISCAL, valor: "60", forma_id: formas[0].id }],
    });
    await page.goto(`/vendas/${venda.id}`);
    await page.getByTestId("acoes-pedido").click();
    await page.getByTestId("emitir-nota-venda").click();
    // o cadastro do cliente não guarda o código IBGE: a emissão é barrada, o rascunho fica salvo na tela da nota
    await expect(page).toHaveURL(/\/fiscal\/nfe\/[0-9a-f-]+$/);
    await expect(page.getByText(/IBGE/).first()).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Rascunho");
    await expect(page.getByRole("link", { name: /#\d+/ }).first()).toBeVisible();
    // pelo menu da venda de novo: usa a mesma nota, sem duplicar
    await page.goto(`/vendas/${venda.id}`);
    await page.getByTestId("acoes-pedido").click();
    await page.getByTestId("emitir-nota-venda").click();
    await expect(page).toHaveURL(/\/fiscal\/nfe\/[0-9a-f-]+$/);
    const l = await api.get(`/fiscal/nfe?pedido_id=${venda.id}`);
    expect(l.total).toBe(1);
    // completa o destinatário e emite
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("editar-nota").click();
    await page.locator(".fis-dest-resumo").getByRole("button", { name: "Editar" }).click();
    await page.getByLabel("Código IBGE do município").fill("3550308");
    await page.getByTestId("salvar-emitir-nota").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Autorizada");
    await page.goto(`/vendas/${venda.id}`);
    await page.getByTestId("acoes-pedido").click();
    await page.getByTestId("emitir-nota-venda").click();
    await expect(page.getByText(/já tem a NF-e/)).toBeVisible();
  });

  test("NFC-e: emite pela lista e o DANFE sai em 80 mm com QR Code", async () => {
    const nfce = (await api.post("/fiscal/nfce", { natureza_id: natBalcao, itens: [{ item_id: arroz, quantidade: "2", valor_unit: "20,00" }], pagamentos: [{ meio: "01", valor: "40.00" }] })) as { id: string; numero: number };
    await page.goto("/fiscal/nfce");
    const linha = page.getByTestId("linha-nota-65");
    await linha.getByRole("button", { name: new RegExp(`Emitir nº ${nfce.numero}`) }).click();
    await expect(page.getByText(/NFC-e nº \d+ autorizada/).first()).toBeVisible();
    await expect(linha).toContainText("Autorizada");
    // a carta de correção é só da NF-e
    await linha.getByRole("button", { name: /Ações do nº/ }).click();
    await expect(page.getByRole("button", { name: "Carta de correção" })).toHaveCount(0);
    await page.keyboard.press("Escape");

    await page.goto(`/imprimir/danfe?modelo=65&ids=${nfce.id}`);
    await expect(page.getByTestId("danfe-cupom")).toContainText("DANFE NFC-e");
    await expect(page.getByTestId("danfe-qrcode")).toBeVisible();
    await expect(page.getByTestId("danfe-aviso")).toContainText("SIMULAÇÃO");
  });

  test("Conciliar: desistir reserva outro número (adotar tem o spec próprio, mobile-fiscal-conciliar)", async () => {
    const nota = await rascunho("SIMULAR CHAVE DIVERGENTE Ltda");
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await page.getByTestId("emitir-nota").click();
    await expect(page.getByTestId("aviso-divergencia")).toBeVisible();
    // consultar não resolve: o aviso é de conciliação, não o da emissão incerta
    await expect(page.getByTestId("aviso-incerta")).toHaveCount(0);
    const antes = await api.get(`/fiscal/nfe/${nota.id}`);
    const chaveSefaz = antes.divergencia.chave_sefaz as string;
    expect(chaveSefaz).toHaveLength(44);
    expect(antes.cstat).toBe(539);
    expect(antes.status).toBe("rascunho");
    await expect(page.getByTestId("aviso-divergencia")).toContainText(chaveSefaz);
    await page.getByRole("tab", { name: "Detalhes" }).click();
    await expect(page.getByText(/539 — /)).toBeVisible();

    // o modal não pede XML (o Adotar baixa da SEFAZ); aqui o caminho é desistir, com a orientação
    await page.getByTestId("conciliar-nota").click();
    await expect(page.getByTestId("chave-sefaz")).toHaveText(chaveSefaz);
    await expect(page.getByTestId("conciliar-xml")).toHaveCount(0);
    await expect(page.getByRole("dialog")).toContainText("contador ou o suporte");
    await page.getByTestId("confirmar-conciliacao").click();
    await expect(page.getByTestId("orientacao-conciliacao")).toContainText(`Cancele a chave ${chaveSefaz}`);
    await expect(page.getByTestId("orientacao-conciliacao")).toContainText("o novo número é");
    await page.getByTestId("fechar-conciliacao").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Rejeitada");
    await expect(page.getByTestId("aviso-divergencia")).toHaveCount(0);
    const desistida = await api.get(`/fiscal/nfe/${nota.id}`);
    expect(desistida).toMatchObject({ status: "rejeitada", editavel: true, cstat: 539, emissao_incerta: false });
    expect(desistida.numero).not.toBe(antes.numero);
  });
});
