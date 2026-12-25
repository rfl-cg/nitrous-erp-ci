import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { clienteApi, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { CNPJ_LOJA, configFiscal, enderecoFiscalBA } from "./helpers/nfse";

// DEV-02: a devolução acha a venda pela chave (leitor de código de barras) ou pelo número da NFC-e autorizada.
// Roda no computador e nos perfis de celular e tablet; emissor simulado, sem SEFAZ.

test("devolução: achar a venda pela chave e pelo número da NFC-e", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Devolução Nota", nome: "Admin Nota", email: `dev-nota-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await cadastro.json()).access_token}` };
    const api = clienteApi(page.request, headers);
    const dadosLoja = { ...configFiscal("Mercado Bahia Ltda", "", CNPJ_LOJA, { endereco: enderecoFiscalBA, telefone: "", email: "" }), csc: "12345678901234567890123456789012" };
    await api.chamar("PUT", "/fiscal/config", dadosLoja);
    const naturezas = await api.chamar("GET", "/fiscal/naturezas?per_page=100");
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda balcão");
    const unidades = await api.chamar("GET", "/unidades");
    const lojas = await api.chamar("GET", "/lojas");
    const tabelas = await api.chamar("GET", "/tabelas-preco");
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id,
      custo: "10.00", precos: [{ tabela_id: tabelas[0].id, valor: "20.00" }], lojas: [{ loja_id: lojas[0].id, atual: "8" }],
    });
    const cliente = await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Consumidor final" });
    const formas = await api.chamar("GET", "/formas-pagamento");
    const dinheiro = formas.find((f: { tipo: string }) => f.tipo === "dinheiro").id;
    const hoje = hojeBR();
    const venda = await api.chamar("POST", "/vendas", {
      cliente_id: cliente.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20.00" }], condicao: "avista",
      parcelas: [{ vencimento: hoje, valor: "40.00", forma_id: dinheiro }],
    });
    const rascunho = await api.chamar("POST", "/fiscal/nfce/de-venda", { pedido_id: venda.id });
    const nota = await api.chamar("POST", `/fiscal/nfce/${rascunho.id}/emitir`);
    expect(nota.status).toBe("autorizada");
    expect(nota.chave).toHaveLength(44);

    const semRolagem = async () => await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    const abrir = async (por: string) => {
      await page.goto("/vendas/devolucoes/nova");
      await page.getByTestId("buscar-por").selectOption(por);
    };

    // o seletor mostra as três opções e a mensagem do leitor
    await abrir("nfce");
    await expect(page.getByTestId("buscar-por").locator("option")).toHaveText(["Número da venda", "NF-e", "NFC-e"]);
    await expect(page.getByTestId("msg-leitor")).toContainText("leitor de código de barras");
    await semRolagem();

    // o leitor digita a chave inteira e manda Enter
    const campo = page.getByTestId("numero-venda");
    await campo.pressSequentially(nota.chave);
    await campo.press("Enter");
    await expect(page.getByRole("heading", { name: new RegExp(`Devolução da venda nº ${venda.numero_venda}`) })).toBeVisible();
    await expect(page.getByLabel("Quantidade a devolver de Arroz")).toBeVisible();
    await semRolagem();

    // pelo número da nota
    await abrir("nfce");
    await campo.fill(String(nota.numero));
    await page.getByTestId("buscar-venda").click();
    await expect(page.getByRole("heading", { name: new RegExp(`Devolução da venda nº ${venda.numero_venda}`) })).toBeVisible();

    // a mesma chave não é de NF-e; o dígito errado é recusado antes de buscar
    await abrir("nfe");
    await campo.fill(nota.chave);
    await campo.press("Enter");
    await expect(page.getByText("Esta chave é de NFC-e: escolha NFC-e em «Buscar por».")).toBeVisible(); // a59f1f350: a API aponta o modelo certo
    await semRolagem();
    await abrir("nfce");
    const ultimo = (Number(nota.chave.at(-1)) + 1) % 10;
    await campo.fill(nota.chave.slice(0, 43) + ultimo);
    await campo.press("Enter");
    await expect(page.getByText("dígito verificador")).toBeVisible();

    // a busca pelo número da venda segue igual
    await abrir("venda");
    await campo.fill(String(venda.numero_venda));
    await page.getByTestId("buscar-venda").click();
    await expect(page.getByRole("heading", { name: new RegExp(`Devolução da venda nº ${venda.numero_venda}`) })).toBeVisible();
  } finally {
    await page.close();
  }
});
