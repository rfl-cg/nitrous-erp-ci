import { expect, test } from "@playwright/test";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
const configLoja = configFiscal("Mercado Emissao Ltda", "Mercado Emissao", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

// NFC-e de uma venda comum: gera e emite pela API do Fiscal e abre o cupom com QR; em contingência, a fila aparece
// em Fiscal › NFC-e e a transmissão baixa a pendência.
for (const offline of [false, true])
  test(`NFC-e da venda abre o cupom com QR${offline ? " em contingencia" : ""}`, async ({
    browser,
  }, info) => {
    const page = await browser.newPage();
    try {
      const email = emailUnico("nfce.venda", info);
      await cadastrarEmpresa(page, "NFC-e da venda", email, { nome: "Caixa Fiscal", titulo: "Caixa" });
      const api = await apiLogada(page.request, email);
      await api.chamar("PUT", "/fiscal/config", {
        ...configLoja,
        ...(offline ? { razao_social: "SIMULAR INDISPONIBILIDADE" } : {}),
        csc: "12345678901234567890123456789012",
      });
      const lojas = await api.chamar("GET", "/lojas");
      const produto = await api.chamar("POST", "/produtos", {
        nome: "Produto NFCe",
        ncm: "10063021",
        custo: "10",
        lojas: [{ loja_id: lojas[0].id, atual: "8" }],
      });
      const cliente = await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Consumidor Teste" });
      const formas = await api.chamar("GET", "/formas-pagamento");
      const dinheiro = formas.find((f: { tipo: string }) => f.tipo === "dinheiro").id;
      const venda = await api.chamar("POST", "/vendas", {
        cliente_id: cliente.id,
        data: DIA_FISCAL,
        itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }],
        condicao: "avista",
        parcelas: [{ vencimento: DIA_FISCAL, valor: "20,00", forma_id: dinheiro }],
      });
      // o rascunho da NFC-e nasce na própria tela da venda; a emissão sai da API (como o botão Emitir da nota)
      await page.goto(`/vendas/${venda.id}`);
      await page.getByTestId("acoes-pedido").click();
      await page.getByTestId("gerar-nfce-venda").click();
      await expect(page).toHaveURL(/\/fiscal\/nfce\/[0-9a-f-]+\/editar$/);
      const notaId = page.url().match(/\/fiscal\/nfce\/([0-9a-f-]+)\/editar/)![1];
      // data-real: a NFC-e leva a hora do envio (dhEmi ≈ agora); o teste não confere data
      const nota = await api.chamar("POST", `/fiscal/nfce/${notaId}/emitir`);
      await page.goto(`/nfe/danfe/${nota.token}`);
      await expect(page.getByTestId("danfe-cupom")).toBeVisible();
      await expect(page.locator('img[alt*="QR"]')).toBeVisible();
      if (offline) {
        await expect(page.getByTestId("danfe-aviso")).toContainText(
          "EMITIDA EM CONTINGÊNCIA",
        );
        await page.goto("/fiscal/nfce");
        await expect(page.getByTestId("nfce-contingencias")).toContainText(
          "1 pendente",
        );
        await page.getByTestId("nfce-contingencias").locator("summary").click();
        await expect(page.getByTestId("nfce-contingencias")).toContainText(
          "24 horas",
        );
        await api.chamar("PUT", "/fiscal/config", {
          ...configLoja,
          csc: "12345678901234567890123456789012",
        });
        await page
          .getByRole("button", { name: "Transmitir", exact: true })
          .click();
        await expect(page.getByTestId("nfce-contingencias")).toHaveCount(0);
      }
    } finally {
      await page.close();
    }
  });
