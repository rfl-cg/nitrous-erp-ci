import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { SENHA } from "./helpers/empresa";
import { medirLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// OE-22b: marca «Cancela a venda» na situação de venda (Vendas > Opções auxiliares). A situação de fábrica já vem marcada,
// uma situação nova liga o interruptor, e a tela cabe e tem alvos de 44 px no computador, no celular e no tablet.

test("situação de venda: interruptor «Cancela a venda» vem ligado na de fábrica e grava em situação nova", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cancela", empresa: "Loja Situação Cancela", nome: "Admin Cancela" }, info);
  await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
  const sessao = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(sessao.ok(), await sessao.text()).toBeTruthy();

  const rotulo = "Cancela a venda (devolve estoque, cupom e reserva)";
  await page.goto("/vendas/auxiliares");
  await page.getByRole("tab", { name: "De venda", exact: true }).click();

  // a situação «Cancelada» de fábrica já vem marcada; «Em aberto» não
  await page.getByRole("button", { name: "Editar Cancelada", exact: true }).click();
  const chave = page.getByRole("switch", { name: rotulo });
  await expect(chave).toHaveAttribute("aria-checked", "true");
  expect(await medirLayout(page, { formularios: true, minimo: perfil(info).toque ? 44 : 0 })).toEqual([]); // 44 px só no toque
  await page.keyboard.press("Escape");
  await expect(page.getByLabel("Nome da situação")).toHaveCount(0);
  await page.getByRole("button", { name: "Editar Em aberto", exact: true }).click();
  await expect(page.getByRole("switch", { name: rotulo })).toHaveAttribute("aria-checked", "false");
  await page.keyboard.press("Escape");
  await expect(page.getByLabel("Nome da situação")).toHaveCount(0);

  // situação nova com a marca: o nome não importa
  await page.getByTestId("nova-situacao").click();
  await page.getByLabel("Nome da situação").fill("Desistência do cliente");
  await page.getByRole("switch", { name: rotulo }).click();
  await expect(page.getByRole("switch", { name: rotulo })).toHaveAttribute("aria-checked", "true");
  await page.getByTestId("salvar-situacao").click();
  await expect(page.getByLabel("Nome da situação")).toHaveCount(0);

  const lista = await get("/situacoes-pedido?etapa=venda");
  const nova = lista.find((s: { nome: string }) => s.nome === "Desistência do cliente");
  expect(nova?.cancela).toBe(true);
  expect(lista.find((s: { nome: string }) => s.nome === "Cancelada")?.cancela).toBe(true);
  expect(lista.find((s: { nome: string }) => s.nome === "Em aberto")?.cancela).toBe(false);
});
