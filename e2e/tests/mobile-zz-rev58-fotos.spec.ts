import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

// descartável: só fotografa a fila e o pedido com muitas mudanças e nomes longos (falha de propósito para o relatório subir)
test("fotos da revisão 58", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "rev58foto", empresa: "Fotos Revisão", nome: "Dono Fotos", base }, info);
  const { get, post, put, email, cabecalho } = api as unknown as { get: (p: string) => Promise<any>; post: (p: string, d: unknown) => Promise<any>; put: (p: string, d: unknown) => Promise<any>; email: string; cabecalho: Record<string, string> };
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id;
  const prods: string[] = [];
  for (let i = 1; i <= 9; i++)
    prods.push((await post("/produtos", { nome: `Arroz agulhinha tipo 1 longo fino pacote econômico de cinco quilos número ${i}`, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id);
  const forn = async (nome: string, documento: string) => (await post("/fornecedores", { tipo_pessoa: "PJ", nome, razao_social: nome, documento, email: "forn@nitrous.test" })).id as string;
  const a = await forn("Distribuidora de Alimentos e Bebidas do Vale do Paraíba Ltda", "04221987000125");
  const b = await forn("Atacadista Internacional de Mantimentos e Suprimentos Sociedade Anônima", "11444777000161");
  const sits = await get("/situacoes-compra");
  const linha = (i: number, q: string, c = "10,00") => ({ item_id: prods[i], quantidade: q, custo_unit: c });
  const corpo = (f: string, itens: unknown[], sit: string) => ({ fornecedor_id: f, data_emissao: "2026-11-12", situacao_id: sit, itens });
  const oito = [0, 1, 2, 3, 4, 5, 6, 7].map((i) => linha(i, "10"));
  const compra = (await post("/compras-produtos", corpo(a, oito, sits[0].id))).id as string;
  await put(`/compras-produtos/${compra}/situacao`, { situacao_id: sits[2].id });
  await put("/config/alcada", { tipo: "compra", limite: "100,00", ativo: true });
  const novo = [linha(0, "10"), linha(1, "7"), linha(2, "10", "9,3745"), linha(3, "3"), linha(4, "10"), linha(5, "2", "11,00"), linha(8, "12")];
  const r = await request.put(`${base ?? ""}/v1/compras-produtos/${compra}`, { headers: cabecalho, data: corpo(b, novo, sits[2].id) });
  expect(r.status(), await r.text()).toBe(409);
  await post("/aprovacoes", { tipo: "compra", alvo_id: compra, alteracao: true, motivo: "Troca de fornecedor porque o anterior não entrega mais nesta região" });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  const fotos = async (nome: string) => {
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await assentar(page);
      await info.attach(`${info.project.name}-${tema}-${nome}`, { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
    }
  };
  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.locator("[data-testid=aprovacao-mudancas]:visible").first()).toBeVisible({ timeout: 30_000 });
  await fotos("fila");
  await page.locator("[data-testid=aprovacao-mudancas]:visible").first().evaluate((e) => { e.scrollTop = e.scrollHeight; e.scrollIntoView({ block: "end" }); });
  await info.attach(`${info.project.name}-fim-fila`, { body: await page.screenshot(), contentType: "image/png" });
  await page.goto(`/estoque/compras-produtos?compra=${compra}`);
  await expect(page.locator("[data-testid=aprovacao-mudancas]:visible").first()).toBeVisible({ timeout: 30_000 });
  await page.locator("[data-testid=aprovacao-mudancas]:visible").first().scrollIntoViewIfNeeded();
  await assentar(page);
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    await assentar(page);
    await info.attach(`${info.project.name}-${tema}-gaveta`, { body: await page.screenshot(), contentType: "image/png" });
  }
  expect("fotos", "falha proposital para subir o relatório").toBe("");
});
