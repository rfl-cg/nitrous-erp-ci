import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { clienteApi, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { hoje as hojeBR } from "./datas";
import { CNPJ_LOJA, configFiscal, enderecoFiscalBA } from "./helpers/nfse";
import { emTodasAsLarguras } from "./helpers/layout";
import { situacaoDaNota } from "./helpers/nota-celular";

test("NFC-e da Bahia é cancelada por substituição pela nota autorizada em contingência", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia", nome: "Admin Bahia", email: `fiscal-substituicao-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const api = clienteApi(page.request, headers, { verificarGet: true });
    const dadosLoja = { ...configFiscal("Mercado Bahia Ltda", "", CNPJ_LOJA, { endereco: enderecoFiscalBA, telefone: "", email: "" }), csc: "12345678901234567890123456789012" };
    const configurar = async (razao_social: string) => {
      const r = await page.request.put("/v1/fiscal/config", { headers, data: { ...dadosLoja, razao_social } });
      expect(r.ok(), await r.text()).toBeTruthy();
    };
    await configurar(dadosLoja.razao_social);
    const { get } = api;
    const naturezas = await get("/fiscal/naturezas?per_page=100");
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda balcão");
    const unidades = await get("/unidades");
    const lojas = await get("/lojas");
    const tabelas = await get("/tabelas-preco");
    const produto = await page.request.post("/v1/produtos", {
      headers,
      data: {
        nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
        custo: "10.00", precos: [{ tabela_id: tabelas[0].id, valor: "20.00" }], lojas: [{ loja_id: lojas[0].id, atual: "8" }],
      },
    });
    expect(produto.ok(), await produto.text()).toBeTruthy();
    const produtoId = (await produto.json()).id;
    const data = {
      natureza_id: natureza.id,
      itens: [{ item_id: produtoId, quantidade: "1", valor_unit: "20.00" }],
      pagamentos: [{ meio: "01", valor: "20.00" }],
    };
    const criar = async () => {
      const r = await page.request.post("/v1/fiscal/nfce", { headers, data });
      expect(r.ok(), await r.text()).toBeTruthy();
      return (await r.json()).id as string;
    };
    const emitir = async (id: string) => {
      const r = await page.request.post(`/v1/fiscal/nfce/${id}/emitir`, { headers });
      expect(r.ok(), await r.text()).toBeTruthy();
      return r.json();
    };
    const avulsaId = await criar();
    expect((await emitir(avulsaId)).status).toBe("autorizada");
    expect((await api.chamar("POST", `/fiscal/nfce/${avulsaId}/financeiro`)).lancamentos).toBe(1);

    const cliente = await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Consumidor final" });
    const formas = await get("/formas-pagamento");
    const dinheiro = formas.find((f: { tipo: string }) => f.tipo === "dinheiro").id;
    const hoje = hojeBR();
    const venda = await api.chamar("POST", "/vendas", {
      cliente_id: cliente.id, data: hoje, itens: data.itens, condicao: "avista",
      parcelas: [{ vencimento: hoje, valor: "20.00", forma_id: dinheiro }],
    });
    await configurar("SIMULAR ENVIO PERDIDO");
    const { id } = await api.chamar("POST", "/fiscal/nfce/de-venda", { pedido_id: venda.id });
    const offline = await emitir(id);
    expect(offline.forma_emissao).toBe(9);
    const substitutaId = offline.id;
    expect(substitutaId).not.toBe(id);

    await configurar("SIMULAR ENVIO CONFIRMADO");
    const substituta = await emitir(substitutaId);
    expect(substituta.status).toBe("autorizada");
    await api.chamar("POST", `/fiscal/nfce/${id}/consultar`);
    const original = await get(`/fiscal/nfce/${id}`);
    expect(original.status).toBe("autorizada");
    expect(original.contingencia_substituta_id).toBe(substitutaId);
    expect(original.pedido_id).toBe(venda.id);
    expect(substituta.pedido_id).toBe(venda.id);
    const financeiroVenda = (await get(`/fiscal/nfce/${id}/financeiro`)).lancamentos;

    const recusada = await page.request.post(`/v1/fiscal/nfce/${avulsaId}/cancelar-por-substituicao`, {
      headers,
      data: { substituta_id: substitutaId, justificativa: "Venda já coberta pela NFC-e emitida em contingência." },
    });
    expect(recusada.status()).toBe(422);
    expect((await get(`/fiscal/nfce?substituta_de=${avulsaId}`)).items).toEqual([]);
    await page.goto(`/fiscal/nfce/${avulsaId}`);
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-por-substituicao")).toHaveCount(0);
    expect((await get(`/fiscal/nfce/${avulsaId}/financeiro`)).lancamentos).toBe(1);

    await page.goto(`/fiscal/nfce/${id}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("cancelar-por-substituicao").click();
    const modal = page.getByRole("dialog");
    await expect(modal).toContainText("por substituição");
    await Promise.all([
      page.waitForResponse((r) => new URL(r.url()).searchParams.get("q") === substituta.chave && r.ok()),
      modal.getByRole("textbox", { name: "Buscar NFC-e substituta" }).fill(substituta.chave),
    ]);
    const seletor = modal.getByRole("combobox", { name: "NFC-e substituta", exact: true });
    await expect(seletor.getByRole("option")).toHaveCount(2);
    await expect(page.getByTestId("confirmar-cancelamento")).toBeDisabled();
    await seletor.selectOption(substitutaId);
    const larguras = hasTouch ? [page.viewportSize()!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width: largura }) => {
      const caixa = await modal.boundingBox();
      expect(caixa && caixa.x >= 0 && caixa.x + caixa.width <= largura).toBeTruthy();
      expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy();
    }, { larguras, altura: 768, redimensionar: !hasTouch });
    await page.getByTestId("justificativa-cancelamento").fill("Venda já coberta pela NFC-e emitida em contingência.");
    await page.getByTestId("confirmar-cancelamento").click();
    await expect(situacaoDaNota(page)).toContainText("Cancelada");
    expect((await get(`/fiscal/nfce/${substitutaId}`)).status).toBe("autorizada");
    expect((await get(`/fiscal/nfce/${id}/financeiro`)).lancamentos).toBe(financeiroVenda);
  } finally {
    await page.close();
  }
});
