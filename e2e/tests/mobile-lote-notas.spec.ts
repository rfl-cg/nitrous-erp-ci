import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { hoje as hojeBR } from "./datas";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";

// YT-07: NFC-e de várias vendas de uma vez, pela barra de seleção (desktop) e por «Mais ações» (toque).
// A API do E2E usa o emissor simulado: nenhuma chamada à SEFAZ.

const configLoja = configFiscal("Mercado Lote Ltda", "Mercado Lote", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test("vendas: gerar a NFC-e de várias vendas de uma vez mostra o resultado de cada uma", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  const { celular } = perfil(info);
  const email = emailUnico("lote.notas", info);
  await cadastrarEmpresa(page, "Lote de notas", email, { nome: "Admin Lote" });
  const api = await apiLogada(page.request, email, { senha: SENHA });
  await api.chamar("PUT", "/fiscal/config", { ...configLoja, csc: "12345678901234567890123456789012" });
  const lojas = await api.chamar("GET", "/lojas");
  const produto = await api.chamar("POST", "/produtos", { nome: "Produto Lote", ncm: "10063021", custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const cliente = await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Consumidor Lote" });
  const dinheiro = (await api.chamar("GET", "/formas-pagamento")).find((f: { tipo: string }) => f.tipo === "dinheiro").id;
  const hoje = hojeBR();
  const vendas: string[] = [];
  for (let i = 0; i < 3; i++) {
    const v = await api.chamar("POST", "/vendas", { cliente_id: cliente.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }], condicao: "avista", parcelas: [{ vencimento: hoje, valor: "20,00", forma_id: dinheiro }] });
    vendas.push(v.id);
  }
  // uma das vendas já tem a NFC-e (pelo caminho de uma venda só): o lote a pula
  const rascunho = await api.chamar("POST", "/fiscal/nfce/de-venda", { pedido_id: vendas[0] });
  await api.chamar("POST", `/fiscal/nfce/${rascunho.id}/emitir`);

  await page.goto("/vendas");
  if (celular) await page.getByRole("button", { name: "Selecionar", exact: true }).click();
  const caixas = page.getByRole("checkbox", { name: /Selecionar nº/ });
  await expect(caixas).toHaveCount(3);
  for (let i = 0; i < 3; i++) await caixas.nth(i).check();
  // celular: a barra do lote dos cartões; computador e tablet: «Mais ações» do cabeçalho (o mesmo menu)
  await (celular ? page.getByTestId("lote-acoes") : page.getByRole("button", { name: /Mais ações/ })).click();
  await page.getByTestId("gerar-nfce").click();

  const janela = page.getByRole("dialog");
  await expect(janela).toContainText("Gerar NFC-e de 3 vendas");
  if (touch) await verificaLayout(page, { minimo: 44 });
  await page.getByTestId("lote-iniciar").click();
  const lote = page.getByTestId("lote-notas");
  await expect(lote).toHaveAttribute("data-status", "concluido", { timeout: 60_000 });
  await expect(lote).toContainText("3 de 3 vendas processadas");
  await expect(lote.getByTestId("lote-item")).toHaveCount(3);
  await expect(lote.locator('[data-status="autorizada"]')).toHaveCount(2);
  await expect(lote.locator('[data-status="pulada"]')).toHaveCount(1);
  await expect(lote.getByTestId("lote-nota-link")).toHaveCount(3);
  if (touch) await verificaLayout(page, { minimo: 44 });
  await page.getByTestId("lote-fechar").click();
  await expect(page.getByTestId("lote-notas")).toHaveCount(0);
});
