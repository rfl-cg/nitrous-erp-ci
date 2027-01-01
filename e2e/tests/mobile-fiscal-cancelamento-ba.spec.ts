import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { clienteApi, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { CNPJ_LOJA, configFiscal, enderecoFiscalBA } from "./helpers/nfse";
import { emTodasAsLarguras } from "./helpers/layout";
import { situacaoDaNota } from "./helpers/nota-celular";

test("NFC-e da Bahia mostra o tempo para cancelar", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    // Cadastro por cookie de propósito: o spec usa a sessão da tela, não o token (por isso não é empresaPorApi).
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia", nome: "Admin Bahia", email: `fiscal-ba-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const { get, put, post } = clienteApi(page.request, headers);
    await put("/fiscal/config", configFiscal("Mercado Bahia Ltda", "", CNPJ_LOJA, { endereco: enderecoFiscalBA, telefone: "", email: "" }));
    const naturezas = await get("/fiscal/naturezas?per_page=100");
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda balcão");
    const unidades = await get("/unidades");
    const lojas = await get("/lojas");
    const tabelas = await get("/tabelas-preco");
    const produto = await post("/produtos", {
      nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
      custo: "10.00", precos: [{ tabela_id: tabelas[0].id, valor: "20.00" }], lojas: [{ loja_id: lojas[0].id, atual: "1" }],
    });
    const data = {
      natureza_id: natureza.id,
      itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20.00" }],
      pagamentos: [{ meio: "01", valor: "20.00" }],
    };
    const { id } = await post("/fiscal/nfce", data);
    await post(`/fiscal/nfce/${id}/emitir`);

    await page.goto(`/fiscal/nfce/${id}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("cancelar-nota").click();
    const modal = page.getByRole("dialog");
    await expect(modal).toContainText(/Tempo restante para cancelar: (?:2[0-9]|30) min/);
    const larguras = hasTouch ? [page.viewportSize()!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width: largura }) => {
      const caixa = await modal.boundingBox();
      expect(caixa && caixa.x >= 0 && caixa.x + caixa.width <= largura).toBeTruthy();
    }, { larguras, altura: 768, redimensionar: !hasTouch });
    await page.getByTestId("justificativa-cancelamento").fill("Venda cancelada antes da entrega.");
    await page.getByTestId("confirmar-cancelamento").click();
    await expect(situacaoDaNota(page)).toContainText("Cancelada");
  } finally {
    await page.close();
  }
});
