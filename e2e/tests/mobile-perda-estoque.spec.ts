import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { escolherOpcaoToque } from "./helpers/campos";
import { definirQtdEstoque, salvarAjuste } from "./helpers/estoque-celular";
import { API_BASE as base } from "./helpers/ambiente";

// OE-09: saída de estoque com motivo (perda) pela tela de ajustes. Roda no computador e nos perfis de toque.

test("perda de estoque: saída com motivo vira perda, aparece no ajuste e no relatório", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "perda", empresa: "Perda E2E", nome: "Dono Perda", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  await post("/produtos", { nome: "Leite da perda", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "20" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  const celular = perfil(info).celular;
  await page.goto("/estoque/ajustes/novo");
  if (celular) await page.getByRole("button", { name: "Saída", exact: true }).click();
  else await page.getByRole("radio", { name: /Saída/ }).click();
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto por nome, código ou leitor", "leite", /Leite da perda/);
  await definirQtdEstoque(page, celular, "Leite da perda", "3");
  await page.getByLabel(celular ? "Motivo da perda (opcional)" : "Motivo da perda").selectOption({ label: "Vencimento" });
  await salvarAjuste(page, celular);
  await expect(page.getByText(/Ajuste nº 1 salvo/)).toBeVisible();

  const lista = await get("/ajustes-estoque");
  const a = await get(`/ajustes-estoque/${lista.items[0].id}`);
  expect(a.motivo_perda).toBe("Vencimento");
  const rel = await get("/relatorios/perdas-estoque?de=2020-01-01&ate=2099-12-31");
  expect(JSON.stringify(rel)).toContain("Vencimento");

  // a lista de motivos é editável nas opções auxiliares
  await page.goto("/estoque/auxiliares?aba=perdas");
  await expect(page.getByRole("cell", { name: "Quebra" }).first()).toBeVisible();
  await page.getByLabel("Novo motivo de perda").fill("Enchente");
  await page.getByRole("button", { name: "Adicionar" }).click();
  await expect(page.getByRole("cell", { name: "Enchente" }).first()).toBeVisible();
});

// GRAVA-76: a resposta se perde depois de o servidor gravar; salvar de novo não baixa o estoque outra vez.
test("perda com resposta perdida: salvar de novo registra uma perda só", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "perda76", empresa: "Perda Repetida E2E", nome: "Dono Perda", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const leite = await post("/produtos", { nome: "Leite repetido", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "20" }] });
  await entrar(page, email, { exato: true, titulo: "Dono" });
  const celular = perfil(info).celular;
  await page.goto("/estoque/ajustes/novo");
  if (celular) await page.getByRole("button", { name: "Saída", exact: true }).click();
  else await page.getByRole("radio", { name: /Saída/ }).click();
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto por nome, código ou leitor", "leite", /Leite repetido/);
  await definirQtdEstoque(page, celular, "Leite repetido", "3");
  await page.getByLabel(celular ? "Motivo da perda (opcional)" : "Motivo da perda").selectOption({ label: "Vencimento" });

  const chaves = await perderPrimeiraResposta(page, "/v1/ajustes-estoque/perdas");
  await salvarAjuste(page, celular);
  await expect(page.getByText("Não foi possível salvar agora.").first()).toBeVisible();
  await salvarAjuste(page, celular);
  await expect(page.getByText(/Ajuste nº 1 salvo/)).toBeVisible();

  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  expect((await get("/ajustes-estoque")).total).toBe(1);
  expect(Number((await get(`/produtos/${leite.id}`)).lojas[0].atual)).toBe(17);
});
