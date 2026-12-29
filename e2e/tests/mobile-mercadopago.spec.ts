import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { hoje as hojeBR } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { perfil } from "./helpers/perfil";

// MP-01: Mercado Pago. Conectar pela autorização no site (o Mercado Pago é o falso montado em /v1/teste/mp), escolher a conta dos
// repasses, gerar o link de pagamento de uma conta a receber, simular o pagamento (o falso entrega o aviso assinado) e ver a baixa
// e o repasse na conciliação. Nenhuma chamada real. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Mercado Pago: conectar, gerar o link de pagamento, receber o pagamento e trazer o repasse", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "mp", empresa: "Mercado Pago E2E", nome: "Operador Mercado Pago", cnpj: "11222333000181", base: base }, info);

  // preparo por API: a conta bancária do Mercado Pago, um cliente e uma conta a receber de R$ 500
  const contaBanco = await contaBancaria(api);
  await api.put(`/financeiro/contas-bancarias/${contaBanco}`, { nome: "Mercado Pago PJ", banco: "Mercado Pago", agencia: "0001", conta: "7654321-0" });
  const receita = await planoDeContas(api, "receita");
  const formas = (await api.get("/financeiro/formas-pagamento")) as { id: string; tipo: string }[];
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", email: "serra.mp@nitrous.test",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const hoje = hojeBR();
  const conta = await api.post("/financeiro/contas-a-receber", { descricao: "Venda no link", competencia: hoje, vencimento: hoje, valor: "500,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: formas[0].id, conta_bancaria_id: contaBanco });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar pela autorização no site do Mercado Pago (falso): volta à Central com a conta conectada
  await page.goto("/configuracoes/integracoes?app=mp");
  const gaveta = page.getByRole("dialog", { name: /Integração Mercado Pago/ }).or(page.getByRole("complementary", { name: /Integração Mercado Pago/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-token-avancado").waitFor();
  await gaveta.getByTestId("int-conectar").click();
  await expect(page).toHaveURL(/\/configuracoes\/integracoes/);
  await expect(page.getByText("Conta conectada.")).toBeVisible();
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta).toContainText("Mercado Pago LOJATESTE");
  expect(await page.evaluate(() => window.location.search)).not.toContain("mensagem");
  // nenhuma credencial na tela
  await expect(gaveta).not.toContainText("APP_USR");

  // 2) a conta bancária dos repasses
  const cfg = gaveta.getByTestId("mp-config");
  await expect(cfg).toBeVisible();
  await cfg.getByTestId("mp-conta").selectOption({ label: "Mercado Pago PJ" });
  await cfg.getByTestId("mp-salvar-conta").click();
  await expect(page.getByText("Conta dos repasses salva.")).toBeVisible();
  if (toque) await semRolagemLateral(page);
  await page.keyboard.press("Escape");
  await esperarFechamentoDasFolhas(page);

  // 3) o link de pagamento, no Pix da conta a receber
  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Venda no link" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  const bloco = page.getByTestId("mp-link");
  await bloco.getByTestId("mp-link-gerar").click();
  const url = bloco.getByTestId("mp-link-url");
  await expect(url).toHaveValue(/\/checkout\//);
  await expect(bloco.getByTestId("mp-link-situacao")).toContainText("Aguardando pagamento");
  const preferencia = ((await url.inputValue()).match(/\/checkout\/([^?]+)/) ?? [])[1];
  expect(preferencia).toBeTruthy();
  // o link vai por e-mail ao cliente, no clique (e-mail de teste)
  await bloco.getByTestId("mp-link-enviar").click();
  await expect(page.getByText(/Link enviado para serra\.mp@nitrous\.test|e-mail não está configurado/)).toBeVisible();
  await bloco.getByTestId("mp-link-consultar").click();
  await expect(page.getByText("O Mercado Pago ainda não confirmou o pagamento")).toBeVisible();
  // A consulta ainda atualiza a lista de links após o aviso. Só pague quando ela terminar.
  await expect(bloco.getByTestId("mp-link-consultar")).toBeEnabled();
  if (toque) await semRolagemLateral(page);

  // 4) o cliente paga na página do Mercado Pago (simulado): o aviso assinado chega, o Nitrous confere no provedor e baixa
  const pago = await request.post(base + "/v1/teste/mp/_pagar", { data: { preferencia } });
  expect(pago.ok(), await pago.text()).toBeTruthy();
  await expect.poll(async () => ((await api.get("/financeiro/lancamentos/" + conta.id + "/mercado-pago")) as { situacao: string }[])[0]?.situacao, { timeout: 15_000 }).toBe("paga");
  const lanc = (await api.get("/financeiro/contas-a-receber/" + conta.id)) as { baixas: { valor: string; estornada_em: string | null }[] };
  expect(lanc.baixas.filter((b) => !b.estornada_em)).toHaveLength(1);
  await bloco.getByTestId("mp-link-consultar").click();
  await expect(page.getByText("Pagamento confirmado e baixado no recebimento")).toBeVisible();
  await expect(bloco.getByTestId("mp-link-situacao")).toContainText("Paga e baixada");

  // 5) o repasse: o relatório de liberações vira extrato na conciliação (o falso gera na hora)
  await page.goto("/configuracoes/integracoes?app=mp");
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("mp-buscar-repasses").click();
  await expect(gaveta.getByTestId("mp-repasses-resultado")).toContainText("1 relatório importado");
  const extratos = (await api.get("/financeiro/extratos")) as { items: { arquivo_nome: string }[] };
  expect(extratos.items.some((x) => x.arquivo_nome.startsWith("Mercado Pago "))).toBe(true);
  if (toque) await semRolagemLateral(page);

  // 6) pagamento que chega depois de o link ser cancelado: fica nas pendências até uma pessoa dizer o que fez com o dinheiro
  const tardia = await api.post("/financeiro/contas-a-receber", { descricao: "Venda paga tarde", competencia: hoje, vencimento: hoje, valor: "50,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: formas[0].id, conta_bancaria_id: contaBanco });
  const atrasado = (await api.post("/financeiro/mercado-pago/links", { lancamento_id: tardia.id })) as { id: string; link: string };
  await api.post(`/financeiro/mercado-pago/links/${atrasado.id}/cancelar`, {});
  const depois = await request.post(base + "/v1/teste/mp/_pagar", { data: { preferencia: (atrasado.link.match(/\/checkout\/([^?]+)/) ?? [])[1] } });
  expect(depois.ok(), await depois.text()).toBeTruthy();
  await page.goto("/financeiro/conciliacao/cartoes");
  const pendencias = page.getByTestId("mp-link-pendencias");
  await expect(pendencias.getByTestId("mp-link-pendente")).toContainText("Venda paga tarde");
  if (toque) await semRolagemLateral(page);
  await pendencias.getByTestId("mp-link-resolver").click();
  // recebimentos-51: o diálogo mostra o que chegou ao lado do valor do link
  await expect(page.getByRole("dialog").getByTestId("mp-link-recebido")).toContainText("50,00");
  await page.getByTestId("mp-link-motivo").fill("Devolvido em dinheiro ao cliente");
  if (toque) await semRolagemLateral(page);
  await page.getByTestId("mp-link-resolver-confirmar").click();
  await expect(page.getByText("Pagamento marcado como resolvido.")).toBeVisible();
  await expect(pendencias).toHaveCount(0);
  // a conta continua em aberto: com o dinheiro resolvido, a tela volta a oferecer um link
  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Venda paga tarde" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  await expect(page.getByTestId("mp-link-resolvido")).toBeVisible();
  await expect(page.getByTestId("mp-link-gerar")).toBeVisible();
  if (toque) await semRolagemLateral(page);
});

// MP-04: maquininha Point (falsa). Desligada por padrão; ligar na gaveta, cobrar o saldo de uma conta a receber, «pagar» no aparelho
// simulado e ver a venda na conciliação de cartões, ligada à conta, sem baixa antes do repasse.
test("Mercado Pago Point: ligar, cobrar na maquininha e conciliar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "mpp", empresa: "Mercado Pago Point E2E", nome: "Operador Point", cnpj: "11222333000181", base: base }, info);
  await api.post("/integracoes/provedores/mp/conexoes", { campos: { access_token: `TEST-point-${Date.now()}` } });
  const receita = await planoDeContas(api, "receita");
  const formas = (await api.get("/financeiro/formas-pagamento")) as { id: string }[];
  const contaBanco = await contaBancaria(api);
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Point", email: "cliente.point@nitrous.test" });
  // data-real: a venda no aparelho leva a data do servidor e a conciliação abre no período corrente; nada aqui confere data
  const hoje = hojeBR();
  const conta = await api.post("/financeiro/contas-a-receber", { descricao: "Venda na maquininha", competencia: hoje, vencimento: hoje, valor: "120,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: formas[0].id, conta_bancaria_id: contaBanco });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  const abrirPix = async () => {
    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").filter({ hasText: "Venda na maquininha" }).getByRole("button", { name: /^Mais ações/ }).click();
    await page.getByTestId("gerar-pix").click();
    await expect(page.getByTestId("mp-link")).toBeVisible();
  };

  // 1) desligada por padrão: o bloco não aparece e a conciliação de cartões não oferece a adquirente
  await abrirPix();
  await expect(page.getByTestId("mp-point")).toHaveCount(0);
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByTestId("cartoes-adquirente")).toBeVisible();
  await expect(page.getByTestId("cartoes-adquirente").locator('option[value="mercadopago_point"]')).toHaveCount(0);

  // 2) ligar na gaveta da integração
  await page.goto("/configuracoes/integracoes?app=mp");
  const gaveta = page.getByRole("dialog", { name: /Integração Mercado Pago/ }).or(page.getByRole("complementary", { name: /Integração Mercado Pago/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("mp-point-ligar").click();
  await expect(page.getByText("Maquininha ativada.")).toBeVisible();
  await expect(gaveta.getByTestId("mp-point-aparelho")).toHaveCount(2);
  if (toque) await semRolagemLateral(page);

  // MP-04c: com mais de uma loja, cada maquininha pode ser ligada a uma delas
  await api.post("/lojas", { nome: "Filial da Maquininha" });
  await page.goto("/configuracoes/integracoes?app=mp");
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  const lojaDaMaquininha = gaveta.getByTestId("mp-point-loja").first();
  await lojaDaMaquininha.selectOption({ label: "Filial da Maquininha" });
  await expect(page.getByText("Loja da maquininha salva.").first()).toBeVisible();
  await expect(lojaDaMaquininha.locator("option:checked")).toHaveText("Filial da Maquininha");
  if (toque) await semRolagemLateral(page);
  await lojaDaMaquininha.selectOption({ label: "Todas as lojas" });
  await expect(lojaDaMaquininha.locator("option:checked")).toHaveText("Todas as lojas");

  // 3) cobrar o saldo
  await abrirPix();
  const bloco = page.getByTestId("mp-point");
  await expect(bloco.getByTestId("mp-point-terminal")).toBeVisible();
  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Na maquininha");
  if (toque) await semRolagemLateral(page);
  const ref = ((await api.get(`/financeiro/lancamentos/${conta.id}/mercado-pago/point`)) as { cobrancas: { id: string }[] }).cobrancas[0].id;

  // 4) o cliente paga no aparelho (simulado): o aviso assinado chega e o Nitrous confere no provedor
  const pago = await request.post(base + "/v1/teste/mp/_point", { data: { referencia: ref, acao: "pagar", taxa: "1.50" } });
  expect(pago.ok(), await pago.text()).toBeTruthy();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Paga na maquininha", { timeout: 15_000 });
  await expect(bloco.getByTestId("mp-point-paga")).toContainText("A conta continua em aberto até o repasse ser conciliado");
  const lanc = (await api.get("/financeiro/contas-a-receber/" + conta.id)) as { baixas: unknown[] };
  expect(lanc.baixas).toHaveLength(0);

  // 5) a venda aparece na conciliação de cartões, já ligada à conta
  await page.goto("/financeiro/conciliacao/cartoes");
  await page.getByTestId("cartoes-adquirente").selectOption("mercadopago_point");
  await expect(page.getByTestId("cartoes-importar")).toHaveCount(0);
  // a mesma quantia existe na linha secundária (escondida quando a coluna cabe): vale a cópia visível
  await expect(page.getByText(/120,00/).filter({ visible: true }).first()).toBeVisible();
  if (toque) await semRolagemLateral(page);

  // 6) recusa, cancelamento e cobrança sem confirmação, em outra conta
  const outra = await api.post("/financeiro/contas-a-receber", { descricao: "Segunda venda na maquininha", competencia: hoje, vencimento: hoje, valor: "80,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: formas[0].id, conta_bancaria_id: contaBanco });
  const simular = async (modo: string) => {
    const r = await request.post(base + "/v1/teste/mp/_point", { data: { referencia: modo, acao: "simular" } });
    expect(r.ok(), await r.text()).toBeTruthy();
  };
  const abrirOutra = async () => {
    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").filter({ hasText: "Segunda venda na maquininha" }).getByRole("button", { name: /^Mais ações/ }).click();
    await page.getByTestId("gerar-pix").click();
    await expect(page.getByTestId("mp-point")).toBeVisible();
  };
  const confirmar = (nome: string) => page.getByRole("dialog").last().getByRole("button", { name: nome, exact: true }).click();

  await abrirOutra();
  await simular("recusa");
  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Não aprovada");
  await expect(bloco.getByTestId("mp-point-erro")).toBeVisible();

  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Na maquininha");
  await bloco.getByTestId("mp-point-cancelar").click();
  await confirmar("Cancelar cobrança");
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Cancelada");
  if (toque) await semRolagemLateral(page);

  // sem resposta: fica «sem confirmação»; a conta muda e o reenvio vira conferência; só a pessoa libera
  await simular("nao_chegou");
  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Sem confirmação");
  await api.post(`/financeiro/contas-a-receber/${outra.id}/baixas`, { valor: "10,00", confirmar_cobranca_na_maquininha: true });
  await abrirOutra();
  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Requer conferência");
  await expect(bloco.getByTestId("mp-point-mensagem")).toContainText("aplicativo do Mercado Pago");
  await expect(bloco.getByTestId("mp-point-cobrar")).toHaveCount(0);
  if (toque) await semRolagemLateral(page);
  await bloco.getByTestId("mp-point-cancelar").click();
  await confirmar("Conferido, descartar");
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Cancelada");
  await expect(bloco.getByTestId("mp-point-cobrar")).toContainText("70,00");
  if (toque) await semRolagemLateral(page);

  // 7) com a cobrança no aparelho, a baixa manual pede confirmação e as pendências a mostram na conciliação
  await bloco.getByTestId("mp-point-cobrar").click();
  await expect(bloco.getByTestId("mp-point-situacao")).toContainText("Na maquininha");
  await page.goto(`/financeiro/contas-a-receber/${outra.id}`);
  await page.getByTestId("baixar").click();
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByRole("dialog").last()).toContainText("há uma cobrança na maquininha");
  if (toque) await semRolagemLateral(page);
  await confirmar("Baixar mesmo assim");
  await expect(page.getByText(/quitado/).first()).toBeVisible();

  await page.goto("/financeiro/conciliacao/cartoes");
  const pendencias = page.getByTestId("mp-point-pendencias");
  await expect(pendencias.getByTestId("mp-point-pendente")).toContainText("Segunda venda na maquininha");
  if (toque) await semRolagemLateral(page);
  await pendencias.getByTestId("mp-point-cancelar").click();
  await confirmar("Cancelar cobrança");
  await expect(pendencias).toHaveCount(0);
});

// MP-04c: a conta que já tem boleto em aberto só ganha um link, ou vai à maquininha, depois de a pessoa confirmar; o boleto não é cancelado.
test("Mercado Pago: conta com boleto em aberto pede confirmação antes do link e da maquininha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "mpb", empresa: "Mercado Pago Boleto E2E", nome: "Operador Boleto", cnpj: "11222333000181", base: base }, info);
  await api.post("/integracoes/provedores/mp/conexoes", { campos: { access_token: `TEST-boleto-${Date.now()}` } });
  const receita = await planoDeContas(api, "receita");
  const forma = await formaDePagamento(api, "boleto");
  const contaBanco = await contaBancaria(api);
  // api:ok boleto-config: a conta, a forma e a configuração do boleto do banco não têm helper próprio
  await api.put(`/financeiro/contas-bancarias/${contaBanco}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
  await api.put(`/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: contaBanco, emite_boleto: true });
  await api.put(`/financeiro/formas-pagamento/${forma}/boleto`, { conta_bancaria_id: contaBanco, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", email: "serra.boleto@nitrous.test",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const hoje = hojeBR(); // data-real: o boleto só registra com vencimento de hoje em diante
  const conta = await api.post("/financeiro/contas-a-receber", { descricao: "Venda com boleto", competencia: hoje, vencimento: hoje, valor: "90,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: forma, conta_bancaria_id: contaBanco });
  const noAparelho = await api.post("/financeiro/contas-a-receber", { descricao: "Boleto e maquininha", competencia: hoje, vencimento: hoje, valor: "70,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: forma, conta_bancaria_id: contaBanco });
  const gerou = (await api.post("/financeiro/boletos", { lancamento_ids: [conta.id, noAparelho.id] })) as { erros: unknown[] };
  expect(gerou.erros).toEqual([]);
  await api.put("/financeiro/mercado-pago/point/config", { ativo: true });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Venda com boleto" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  const bloco = page.getByTestId("mp-link");
  await bloco.getByTestId("mp-link-gerar").click();
  const dialogo = page.getByRole("dialog").filter({ hasText: "Já existe boleto em aberto para esta conta" }).last();
  await expect(dialogo).toBeVisible();
  if (toque) await semRolagemLateral(page);
  await dialogo.getByRole("button", { name: "Cobrar mesmo assim", exact: true }).click();
  await expect(bloco.getByTestId("mp-link-url")).toHaveValue(/\/checkout\//);

  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Boleto e maquininha" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  const point = page.getByTestId("mp-point");
  await point.getByTestId("mp-point-cobrar").click();
  await expect(dialogo).toBeVisible();
  if (toque) await semRolagemLateral(page);
  await dialogo.getByRole("button", { name: "Cobrar mesmo assim", exact: true }).click();
  await expect(point.getByTestId("mp-point-situacao")).toContainText("Na maquininha");

  // MP-04d: o sentido inverso. Com o link já ativo, o boleto só sai depois de a pessoa confirmar, e o Pix da conta avisa na tela.
  await api.put(`/financeiro/contas-bancarias/${contaBanco}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6", pix_tipo: "cnpj", pix_chave: "42407426000104" });
  const comLink = await api.post("/financeiro/contas-a-receber", { descricao: "Link antes do boleto", competencia: hoje, vencimento: hoje, valor: "60,00", pessoa_id: cliente.id,
    plano_conta_id: receita, forma_pagamento_id: forma, conta_bancaria_id: contaBanco });
  await api.post("/financeiro/mercado-pago/links", { lancamento_id: comLink.id });
  await page.goto("/financeiro/boletos");
  if (perfil(info).celular) {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Gerar boletos", exact: true }).click();
  } else {
    await page.getByTestId("gerar-boletos").click();
  }
  await page.getByRole("checkbox", { name: `Selecionar recebimento ${comLink.numero}`, exact: true }).check();
  await page.getByTestId("confirmar-gerar-boletos").click();
  const pergunta = page.getByRole("dialog").filter({ hasText: "link de pagamento ativo" }).last();
  await expect(pergunta).toBeVisible();
  if (toque) await semRolagemLateral(page);
  await pergunta.getByRole("button", { name: "Gerar mesmo assim", exact: true }).click();
  await expect(page.getByText("1 boleto gerado")).toBeVisible();

  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Link antes do boleto" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  await expect(page.getByTestId("pix-link-ativo")).toBeVisible();
  if (toque) await semRolagemLateral(page);
});
