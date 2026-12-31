import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";
import { abaDaNota, situacaoDaNota } from "./helpers/nota-celular";

// X-37: vínculo de pagamento depois da autorização (evento 110300) e cancelamento do vínculo (110001) na tela da nota.
// Roda no computador e nos perfis de toque (menu Editar, folha do vínculo, confirmação).
// A API do E2E usa o emissor simulado: nada vai à SEFAZ. Com a chave «vincular_pagamento» da loja desligada (padrão), a tela da nota
// não muda em nada (regra 11); ligada, o menu Editar ganha «Vínculo de pagamento».

const run = Date.now().toString(36);
let EMAIL = ""; // criado no beforeAll com o perfil: os perfis compartilham o módulo

const configLoja = (vincular: boolean) => ({ ...configFiscal("Mercado Vinculo Ltda", "Mercado Vinculo", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }), vincular_pagamento: vincular });

test.describe.serial("Fiscal: vínculo de pagamento depois da autorização", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let notaId = "";
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    EMAIL = emailUnico("vinculo", info);
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("prepara empresa, nota autorizada e duas transações", async () => {
    await cadastrarEmpresa(page, `Mercado Vinculo ${run}`, EMAIL, { nome: "Admin Vinculo" });
    api = await apiLogada(page.request, EMAIL, { verificarGet: true });
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja(false));
    const prod = await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    const natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
    const nota = await api.post("/fiscal/nfe", {
      natureza_id: natureza, itens: [{ item_id: prod.id, quantidade: "1", valor_unit: "20,00" }],
      destinatario: destinatarioFiscal("Comercial Serra Ltda"),
    });
    notaId = nota.id;
    const emitida = await api.post(`/fiscal/nfe/${notaId}/emitir`, {});
    expect(emitida.status).toBe("autorizada");
    for (const t of [{ id_transacao: "E12345678202612011200abcdef12345", meio: "17" }, { id_transacao: "boleto-0001", meio: "15" }]) {
      await api.post("/fiscal/transacoes-pagamento", { ...t, cnpj_receb: CNPJ_LOJA, cnpj_base_psp: "00416968" });
    }
  });

  test("com a chave da loja desligada, a tela da nota não ganha nada", async () => {
    await page.goto(`/fiscal/nfe/${notaId}`);
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("carta-correcao")).toBeVisible();
    await expect(page.getByTestId("vinculo-pagamento")).toHaveCount(0);
    await page.keyboard.press("Escape");
  });

  test("com a chave ligada: vincula, vê na lista, cancela só esse vínculo", async ({}, info) => {
    await api.put("/fiscal/config", configLoja(true));
    await page.goto(`/fiscal/nfe/${notaId}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("vinculo-pagamento").click();
    await expect(page.getByRole("dialog")).toContainText("Vínculo de pagamento da nota nº");
    await expect(page.getByTestId("vinculo-enviar")).toBeDisabled();
    await page.getByTestId("vinculo-transacao").selectOption({ label: "E12345678202612011200abcdef12345 · Pix QRCode" });
    await page.getByTestId("vinculo-enviar").click();
    await expect(page.getByText("Vínculo de pagamento registrado na SEFAZ")).toBeVisible();
    const v1 = page.getByTestId("vinculo-1");
    await expect(v1).toContainText("E12345678202612011200abcdef12345");
    await expect(v1).toContainText("Vinculada");
    // a transação vinculada sai das opções; vincula a segunda
    await expect(page.getByTestId("vinculo-transacao").locator("option", { hasText: "E12345678202612011200abcdef12345" })).toHaveCount(0);
    await page.getByTestId("vinculo-transacao").selectOption({ label: "boleto-0001 · Boleto" });
    await page.getByTestId("vinculo-enviar").click();
    await expect(page.getByTestId("vinculo-2")).toContainText("Vinculada");

    // cancela o primeiro (confirmação) e o segundo continua vinculado
    await page.getByTestId("vinculo-cancelar-1").click();
    await page.getByRole("button", { name: "Cancelar vínculo", exact: true }).last().click();
    await expect(page.getByText("Vínculo cancelado na SEFAZ")).toBeVisible();
    await expect(page.getByTestId("vinculo-1")).toContainText("Cancelado");
    await expect(page.getByTestId("vinculo-2")).toContainText("Vinculada");
    await expect(page.getByTestId("vinculo-cancelar-1")).toHaveCount(0);
    // a transação do vínculo cancelado volta às opções
    await expect(page.getByTestId("vinculo-transacao").locator("option", { hasText: "E12345678202612011200abcdef12345" })).toHaveCount(1);
    // sem rolagem lateral na janela (e, no toque, sem alvo fora da tela ou pequeno demais)
    await semRolagemLateral(page, { referencia: "janela" });
    await semRolagemLateral(page, { referencia: "dispositivo" });
    // alvo de 44 px só no toque: no computador (mouse) os botões de ícone da barra do topo têm 36 px de propósito
    await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0 });
    await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).first().click();

    // a nota segue autorizada e o histórico registra os eventos
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    await abaDaNota(page, "Histórico");
    await expect(page.getByText("Vínculo de pagamento 1 cancelado")).toBeVisible();
  });
});
