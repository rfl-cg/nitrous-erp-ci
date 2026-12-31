import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { clienteApi, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, configFiscal, enderecoFiscalBA } from "./helpers/nfse";
import { aplicarTema } from "./helpers/layout";
import { abaDaNota } from "./helpers/nota-celular";

// X-58: regras da Bahia no que o usuário vê: CPF a partir de R$ 500, contingência da NFC-e (prazo do dia útil, duas vias),
// cancelamento fora do prazo com a nota de regularização, fim da inutilização com o relatório de números pulados e a
// antecipação parcial do ICMS na compra interestadual.

const dadosLoja = { ...configFiscal("Mercado Bahia Ltda", "", CNPJ_LOJA, { endereco: enderecoFiscalBA, telefone: "", email: "" }), csc: "12345678901234567890123456789012" };

test("Bahia: CPF em NFC-e de R$ 500, contingência com prazo do dia útil e duas vias", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia X58", nome: "Admin Bahia", email: `bahia-x58-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const api = clienteApi(page.request, headers);
    const configurar = async (razao_social: string) => {
      const r = await page.request.put("/v1/fiscal/config", { headers, data: { ...dadosLoja, razao_social } });
      expect(r.ok(), await r.text()).toBeTruthy();
    };
    await configurar(dadosLoja.razao_social);
    const naturezas = await api.chamar("GET", "/fiscal/naturezas?per_page=100");
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda balcão");
    const unidades = await api.chamar("GET", "/unidades");
    const lojas = await api.chamar("GET", "/lojas");
    const tabelas = await api.chamar("GET", "/tabelas-preco");
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
      custo: "10.00", precos: [{ tabela_id: tabelas[0].id, valor: "20.00" }], lojas: [{ loja_id: lojas[0].id, atual: "100" }],
    });
    const nfce = (quantidade: string, extra: object = {}) => ({
      natureza_id: natureza.id,
      itens: [{ item_id: produto.id, quantidade, valor_unit: "20.00" }],
      pagamentos: [{ meio: "01", valor: (Number(quantidade) * 20).toFixed(2) }],
      ...extra,
    });

    // (b) R$ 499,99 não pede documento; R$ 500,00 pede, na tela do rascunho e na emissão.
    const abaixo = await api.chamar("POST", "/fiscal/nfce", { ...nfce("1"), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "499.99" }], pagamentos: [{ meio: "01", valor: "499.99" }] });
    expect((await api.chamar("POST", `/fiscal/nfce/${abaixo.id}/emitir`)).status).toBe("autorizada");
    const alto = await api.chamar("POST", "/fiscal/nfce", nfce("25"));
    await page.goto(`/fiscal/nfce/${alto.id}`);
    await expect(page.getByText("informe o CPF ou CNPJ do destinatário na NFC-e de R$ 500,00 ou mais")).toBeVisible();
    const recusada = await page.request.post(`/v1/fiscal/nfce/${alto.id}/emitir`, { headers });
    expect(recusada.status()).toBe(422);
    expect(await recusada.text()).toContain("R$ 500,00");
    const identificada = await api.chamar("POST", "/fiscal/nfce", nfce("25", { destinatario: { documento: "52998224725", nome: "Cliente de Teste", codigo_municipio: "2927408", uf: "BA" } }));
    expect((await api.chamar("POST", `/fiscal/nfce/${identificada.id}/emitir`)).status).toBe("autorizada");

    // (a) contingência offline: a lista mostra a regra do dia útil e o cupom sai em duas vias completas.
    await configurar("SIMULAR INDISPONIBILIDADE");
    const offline = await api.chamar("POST", "/fiscal/nfce", nfce("1"));
    const emitida = await api.chamar("POST", `/fiscal/nfce/${offline.id}/emitir`);
    expect(emitida.forma_emissao).toBe(9);
    await page.goto("/fiscal/nfce");
    const fila = page.getByTestId("nfce-contingencias");
    await expect(fila).toContainText("1 pendente");
    await fila.locator("summary").click();
    await expect(fila).toContainText("1º dia útil");
    await expect(fila.getByTestId("nfce-contingencia-prazo")).toBeVisible();
    await page.goto(`/nfe/danfe/${emitida.token}`);
    await expect(page.getByTestId("danfe-cupom")).toHaveCount(2);
    await expect(page.getByTestId("danfe-via")).toHaveText(["1ª VIA - CONSUMIDOR", "2ª VIA - ESTABELECIMENTO"]);
    const caixa = await page.getByTestId("danfe-cupom").first().boundingBox();
    expect(caixa && caixa.x >= 0 && caixa.x + caixa.width <= (page.viewportSize()?.width ?? 1920)).toBeTruthy();
    await configurar(dadosLoja.razao_social);
  } finally {
    await page.close();
  }
});

test("Bahia: fora do prazo o cancelamento fica desabilitado e a regularização é oferecida; inutilização vira relatório", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia Regulariza", nome: "Admin Bahia", email: `bahia-reg-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const api = clienteApi(page.request, headers);
    await api.chamar("PUT", "/fiscal/config", dadosLoja);
    const naturezas = await api.chamar("GET", "/fiscal/naturezas?per_page=100");
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda balcão");
    const unidades = await api.chamar("GET", "/unidades");
    const lojas = await api.chamar("GET", "/lojas");
    const tabelas = await api.chamar("GET", "/tabelas-preco");
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
      custo: "10.00", precos: [{ tabela_id: tabelas[0].id, valor: "20.00" }], lojas: [{ loja_id: lojas[0].id, atual: "100" }],
    });
    const rascunho = await api.chamar("POST", "/fiscal/nfce", { natureza_id: natureza.id, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20.00" }], pagamentos: [{ meio: "01", valor: "20.00" }] });
    const nota = await api.chamar("POST", `/fiscal/nfce/${rascunho.id}/emitir`);
    expect(nota.status).toBe("autorizada");

    // Dentro dos 30 minutos o cancelamento está habilitado e a regularização não aparece.
    await page.goto(`/fiscal/nfce/${nota.id}`);
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-nota")).toBeEnabled();
    await expect(page.getByTestId("regularizar-nota")).toHaveCount(0);
    await page.keyboard.press("Escape");

    // Fora do prazo (o servidor responderia assim 30 minutos depois): cancelar desabilitado e «Regularizar estoque» à mão.
    // prazos só exibidos pela tela (quem decide se cancela ou regulariza é o servidor, por `cancelavel` e `regularizavel`)
    await page.route(`**/v1/fiscal/nfce/${nota.id}`, async (route) => {
      if (route.request().method() !== "GET") return route.continue();
      const resposta = await route.fetch();
      await route.fulfill({ response: resposta, json: { ...(await resposta.json()), cancelavel: false, regularizavel: true, prazo_regularizacao: "2027-01-20T23:59:00-03:00", prazo_cancelamento: `${DIA_FISCAL}T10:30:00-03:00` } });
    });
    await page.route(`**/v1/fiscal/nfce/${nota.id}/regularizar`, (route) => route.fulfill({ status: 201, json: { id: "00000000-0000-4000-8000-000000000001", numero: 7 } }));
    await page.goto(`/fiscal/nfce/${nota.id}`);
    await abaDaNota(page, "Detalhes");
    await expect(page.getByTestId("prazo-regularizacao")).toBeVisible();
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-nota")).toBeDisabled();
    await page.getByTestId("regularizar-nota").click();
    const modal = page.getByRole("dialog");
    await expect(modal).toContainText("RICMS-BA, art. 92");
    await expect(page.getByTestId("confirmar-regularizacao")).toBeDisabled();
    await page.getByTestId("motivo-regularizacao").fill("Nota emitida com o produto errado");
    const largura = page.viewportSize()!.width;
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      const area = await modal.boundingBox();
      expect(area && area.x >= 0 && area.x + area.width <= largura).toBeTruthy();
      expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy();
    }
    await page.getByTestId("confirmar-regularizacao").click();
    await expect(page).toHaveURL(/\/fiscal\/nfe\/00000000-0000-4000-8000-000000000001\/editar$/);
    await page.unroute(`**/v1/fiscal/nfce/${nota.id}`);

    // (d) Inutilização: só o histórico e o relatório de números pulados.
    await page.goto("/fiscal/nfe");
    await page.getByRole("button", { name: /Mais ações/ }).click();
    const abrir = page.getByTestId("abrir-historico-inutilizacoes");
    await expect(page.getByTestId("abrir-inutilizar")).toHaveCount(0);
    await abrir.click();
    await expect(page.getByRole("dialog")).toContainText("Ajuste SINIEF 38/2026 e 40/2026");
    await expect(page.getByTestId("sem-numeros-pulados")).toBeVisible();
    await expect(page.getByTestId("confirmar-inutilizacao")).toHaveCount(0);
  } finally {
    await page.close();
  }
});

test("Bahia: antecipação parcial do ICMS na compra de outro estado vira conta a pagar do mês", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia Antecipa", nome: "Admin Bahia", email: `bahia-ant-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const api = clienteApi(page.request, headers);
    await api.chamar("PUT", "/fiscal/config", dadosLoja); // Simples: 20% de redução no prazo
    const unidades = await api.chamar("GET", "/unidades");
    const lojas = await api.chamar("GET", "/lojas");
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Camiseta", ncm: "61091000", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
      custo: "10.00", lojas: [{ loja_id: lojas[0].id, atual: "0" }],
    });
    const fornecedor = await api.chamar("POST", "/fornecedores", {
      tipo_pessoa: "PJ", nome: "Confecções Paulistas", razao_social: "Confecções Paulistas Ltda", documento: "04221987000125", ie: "203887769", tipo_contribuinte: 1,
      enderecos: [{ cep: "01310-100", logradouro: "Avenida Paulista", numero: "1", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP", principal: true }],
    });
    const situacoes = await api.chamar("GET", "/situacoes-compra");
    await api.chamar("POST", "/compras-produtos", {
      fornecedor_id: fornecedor.id, data_emissao: DIA_FISCAL, situacao_id: situacoes[2].id, forma_pagamento: "avista",
      itens: [{ item_id: produto.id, quantidade: "10", custo_unit: "100,00" }],
    });
    await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês da compra
    await page.goto("/estoque/compras-produtos");
    await page.locator('[data-testid="linha-compra"], .lista-cartao').locator("visible=true").first().click();
    const cartao = page.getByTestId("antecipacao-parcial");
    await expect(cartao).toContainText("ICMS antecipação parcial");
    await expect(page.getByTestId("antecipacao-devido")).toContainText("108,00"); // (20,5% − 7%) × 1.000 = 135,00 − 20%
    await expect(cartao).toContainText("DAE 2175");
    // a gaveta ainda desliza para dentro: espera a caixa assentar dentro da janela
    await expect.poll(async () => {
      const caixa = await cartao.boundingBox();
      return !!caixa && caixa.x >= 0 && caixa.x + caixa.width <= page.viewportSize()!.width;
    }).toBeTruthy();
    const contas = await api.chamar("GET", "/financeiro/contas-a-pagar?origem=antecipacao_parcial&per_page=50");
    expect(contas.items).toHaveLength(1);
    expect(contas.items[0].valor).toBe("108.00");
  } finally {
    await page.close();
  }
});
