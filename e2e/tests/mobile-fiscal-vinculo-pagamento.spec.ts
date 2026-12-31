import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { parteDaNota } from "./helpers/nota-celular";

// X-36c: inclui o selo «Pronto para 14/12» (prontidão) e confere que o seletor «Pix do Inter» fica escondido sem a conta do Inter.
// X-36b: chave «Vincular pagamento à nota», cadastro de transações de pagamento e o vínculo no pagamento da nota (grupo YC).
// Roda no computador e nos perfis de toque. Nada toca a SEFAZ: só rascunhos.

test("vínculo de pagamento: chave, transações e campo no pagamento da NF-e", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.medio);
  const api = await empresaPorApi(request, { prefixo: "vinculo", empresa: "Vinculo Pagamento E2E", nome: "Dono Vinculo", base: base }, info);
  const lojas = await api.get("/lojas");
  const tabelas = await api.get("/tabelas-preco");
  const unidades = await api.get("/unidades");
  await api.put("/fiscal/config", configFiscal("Vinculo Ltda", "Vinculo"));
  const produto = await api.post("/produtos", {
    nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
    precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "50" }],
  });
  const natureza = (await api.get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");

  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  const nota = await api.post("/fiscal/nfe", {
    natureza_id: natureza.id, presenca: 1,
    destinatario: { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" },
    itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20,00" }],
  });

  // ---- chave desligada: a nota não muda (regra 11) ----
  await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
  await parteDaNota(page, "Pagamento");
  await page.getByRole("switch", { name: "Informar forma de pagamento" }).click();
  await page.getByTestId("add-pagamento").click();
  await expect(page.getByLabel("Forma do pagamento 1")).toBeVisible();
  await expect(page.getByLabel("Transação vinculada do pagamento 1")).toHaveCount(0);

  // ---- chave nas configurações ----
  await page.goto("/fiscal/auxiliares?aba=configuracoes");
  const chave = page.getByRole("switch", { name: "Vincular pagamento à nota" });
  await expect(chave).toHaveAttribute("aria-checked", "false");
  await expect(page.getByText(/Permanece desativado até a ativação oficial em 2027/)).toBeVisible();
  // selo de prontidão: chave desligada e sem transações é permitido (aviso), esquemas embutidos conferem
  const selo = page.getByTestId("selo-prontidao");
  await expect(selo).toHaveText("Pronto para 14/12");
  await expect(page.getByTestId("prontidao-xsd_embutido")).toContainText("PL 010h v1.03");
  await expect(page.getByTestId("prontidao-cadastro_transacoes")).toContainText("Atenção");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await chave.click();
  const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT");
  await page.getByTestId("salvar-config-fiscal").click();
  const salvaCfg = await resposta;
  expect(salvaCfg.status(), await salvaCfg.text()).toBe(200);
  expect(await salvaCfg.json()).toHaveProperty("vincular_pagamento", true);
  await page.reload();
  await expect(chave).toHaveAttribute("aria-checked", "true");
  // chave ligada sem nenhuma transação cadastrada: o selo fica vermelho
  await expect(selo).toHaveText("Não está pronto para 14/12");
  await expect(page.getByTestId("prontidao-cadastro_transacoes")).toContainText("Pendente");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- transações de pagamento ----
  await page.goto("/fiscal/auxiliares?aba=transacoes");
  await expect(page.getByText("Nenhuma transação")).toBeVisible();
  await expect(page.getByTestId("pix-inter-abrir")).toHaveCount(0); // sem a conta do Inter configurada; o caminho positivo (seletor, «Usar») não tem Inter simulado no E2E e é coberto por TestFiscalVinculoPixInterSeletor (Go)
  const criar = async (id: string) => {
    await page.getByTestId("nova-transacao").click();
    const modal = page.getByRole("dialog", { name: "Nova transação de pagamento" });
    await modal.getByLabel("Identificador da transação").fill(id);
    await modal.getByLabel("Base do CNPJ do PSP").fill("00416968");
    await modal.getByLabel("Valor da transação").fill("40,00");
    await page.getByTestId("salvar-transacao").click();
    return modal;
  };
  // identificador curto: o erro do servidor aparece no campo
  let modal = await criar("X");
  await expect(modal.getByText(/2 a 35|YC04/).first()).toBeVisible();
  await modal.getByLabel("Identificador da transação").fill("TXID-E2E-0001");
  await page.getByTestId("salvar-transacao").click();
  await expect(modal).toBeHidden();
  modal = await criar("TXID-E2E-0002");
  await expect(modal).toBeHidden();
  await expect(page.getByTestId("linha-transacao")).toHaveCount(2);
  await expect(page.getByTestId("linha-transacao").first()).toContainText("Pix QRCode");
  await page.getByLabel("Situação da transação").selectOption("vinculada");
  await expect(page.getByText("Nenhuma transação")).toBeVisible();
  await page.getByLabel("Situação da transação").selectOption("livre");
  await expect(page.getByTestId("linha-transacao")).toHaveCount(2);
  if (hasTouch) await verificaLayout(page);

  // com a transação cadastrada o selo volta ao verde
  await page.goto("/fiscal/auxiliares?aba=configuracoes");
  await expect(page.getByTestId("selo-prontidao")).toHaveText("Pronto para 14/12");
  await expect(page.getByTestId("prontidao-cadastro_transacoes")).toContainText("2 transações cadastradas");
  await page.goto("/fiscal/auxiliares?aba=transacoes");

  // ---- vínculo no pagamento da nota ----
  await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  await parteDaNota(page, "Pagamento");
  await page.getByRole("switch", { name: "Informar forma de pagamento" }).click();
  await page.getByTestId("add-pagamento").click();
  await page.getByTestId("add-pagamento").click();
  const t1 = page.getByLabel("Transação vinculada do pagamento 1");
  const t2 = page.getByLabel("Transação vinculada do pagamento 2");
  await expect(t1).toBeVisible();
  const tx1 = (await api.get("/fiscal/transacoes-pagamento")).items.find((x: { id_transacao: string }) => x.id_transacao === "TXID-E2E-0001");
  await t1.selectOption(tx1.id);
  await t2.selectOption(tx1.id);
  await page.getByTestId("salvar-nota").click();
  await expect(page.getByText("A mesma transação não pode vincular dois pagamentos da nota.")).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await t2.selectOption("");
  await page.getByTestId("salvar-nota").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº");
  const salva = await api.get(`/fiscal/nfe/${nota.id}`);
  expect(salva.pagamentos[0].transacao_id).toBeTruthy();
  expect(salva.pagamentos[1].transacao_id ?? null).toBeNull();

  // ---- exclusão: livre exclui, a que está na nota não ----
  await page.goto("/fiscal/auxiliares?aba=transacoes");
  await expect(page.getByTestId("linha-transacao")).toHaveCount(2);
  await page.getByRole("button", { name: "Excluir TXID-E2E-0002" }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(page.getByTestId("linha-transacao")).toHaveCount(1);
  await expect(page.getByTestId("linha-transacao")).toContainText("TXID-E2E-0001");
});
