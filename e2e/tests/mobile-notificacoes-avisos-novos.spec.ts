import { clienteApi, entrar, emailUnico } from "./helpers/empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { base, empresa, esperaAvisos } from "./helpers/notificacoes";
import { semRolagemLateralTolerante } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { perfil } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";
import { expect, test } from "@playwright/test";

// NOT-02, NOT-03 e LOT-01: avisos novos do sino. Os de acompanhamento (venda parada, meta em risco, limite de crédito, custo que subiu)
// vêm desligados; os de lote vêm ligados. Ligado, o aviso do limite de crédito chega ao sino; a lista de lotes abre filtrada pelo link.
// A tela funciona em qualquer largura (a decisão usa isMobile e a janela, nunca o nome do perfil).

test("preferências: avisos de vendas e de custo desligados, lote ligado; crédito estourado chega ao sino depois de ligado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("sino.novos", info);
  const c = await empresa(request, "Sino Avisos Novos E2E", email);
  await entrar(page, email, { exato: true, titulo: "Dona" });

  await page.goto("/notificacoes/preferencias");
  await expect(page.getByRole("heading", { level: 1, name: "Preferências de notificações" })).toBeVisible();
  for (const chave of ["pedido_parado", "meta_em_risco", "credito_estourado", "custo_subiu"]) {
    await expect(page.getByTestId(`pref-${chave}`).getByRole("switch")).toHaveAttribute("aria-checked", "false");
  }
  for (const chave of ["lote_vencendo", "lote_vencido"]) {
    await expect(page.getByTestId(`pref-${chave}`).getByRole("switch")).toHaveAttribute("aria-checked", "true");
  }
  await semRolagemLateralTolerante(page);

  // liga o de crédito estourado e o de custo que subiu
  await page.getByTestId("pref-credito_estourado").getByRole("switch").click();
  await page.getByTestId("pref-custo_subiu").getByRole("switch").click();
  const salvo = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/notificacoes/preferencias" && r.request().method() === "PUT");
  await page.getByTestId("pref-salvar").click();
  expect((await salvo).ok()).toBeTruthy();
  const prefs = (await (await request.get(base + "/v1/notificacoes/preferencias", { headers: c.h })).json()).avisos as { chave: string; sino: boolean }[];
  const sino = (k: string) => prefs.find((a) => a.chave === k)?.sino;
  expect(sino("credito_estourado")).toBe(true);
  expect(sino("custo_subiu")).toBe(true);
  expect(sino("pedido_parado")).toBe(false);

  // a venda que passa do limite (cliente que pode exceder) avisa o sino de quem ligou
  const api = clienteApi(request, c.h, { base });
  const arroz = (await api.post("/produtos", { nome: "Arroz do Limite", custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: c.loja, atual: "50" }] })).id as string;
  const cliente = (await api.post("/clientes", { nome: "Cliente do Limite", tipo_pessoa: "PF", limite_credito: "100.00", permite_exceder_limite: true })).id as string;
  const boleto = await formaDePagamento(api, "boleto");
  await api.post("/vendas", {
    cliente_id: cliente,
    data: hoje(), // data-real: a venda é de hoje e a rotina do servidor usa o relógio dele
    itens: [{ item_id: arroz, quantidade: "1", valor_unit: "150,00" }],
    parcelas: [{ vencimento: "2099-01-10", valor: "150,00", forma_id: boleto }],
  });
  await esperaAvisos(c, 1);
  await page.goto("/notificacoes");
  await expect(page.getByTestId("notif-aviso").filter({ hasText: "Cliente acima do limite de crédito: Cliente do Limite" })).toHaveCount(1, { timeout: 60_000 });
  await expect(page.getByTestId("notif-aviso").filter({ hasText: "limite de R$ 100,00" })).toHaveCount(1);
  await semRolagemLateralTolerante(page);
});

test("lotes: a lista abre filtrada pelo link do aviso de lote", async ({ page, request }, info) => {
  const email = emailUnico("sino.lote", info);
  const c = await empresa(request, "Sino Lote E2E", email);
  const p = await request.post(base + "/v1/produtos", {
    headers: c.h,
    data: {
      nome: "Leite do Aviso",
      unidade_id: c.unidade,
      custo: "10,00",
      despesas_acessorias: "0",
      controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
      lojas: [{ loja_id: c.loja, atual: "0" }],
    },
  });
  expect(p.ok(), await p.text()).toBeTruthy();
  const item = (await p.json()).id as string;
  // data-real: a validade é relativa ao hoje do servidor, que classifica vencido ou a vencer
  for (const [lote, validade] of [["LOTE-VENCIDO", somarDias(hoje(), -2)], ["LOTE-NOVO", somarDias(hoje(), 20)]]) {
    const a = await request.post(base + "/v1/ajustes-estoque", { headers: c.h, data: { tipo: "entrada", itens: [{ item_id: item, quantidade: "5", lote, validade }] } });
    expect(a.ok(), await a.text()).toBeTruthy();
  }
  await entrar(page, email, { exato: true, titulo: "Dona" });
  await page.goto(`/estoque/lotes?situacao=vencido&loja_id=${c.loja}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  // o filtro do link fica visível: no celular é a pílula «Vencidos» marcada; no computador e no tablet, o chip
  if (perfil(info).celular) await expect(page.getByRole("button", { name: "Vencidos", exact: true })).toHaveAttribute("aria-pressed", "true");
  else await expect(page.locator("button.chip.on").filter({ hasText: "Situação: Vencido" })).toBeVisible();
  await expect(page.getByText("LOTE-VENCIDO").first()).toBeVisible();
  await expect(page.getByText("LOTE-NOVO")).toHaveCount(0);
  await semRolagemLateralTolerante(page);
});
