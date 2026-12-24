import { expect, test } from "@playwright/test";
import { prepararCargaIdempotente } from "./helpers/entregas";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// ROB-48: «Montar carga» e «Criar cargas do dia» guardam a Idempotency-Key da intenção (useIntencao, ROB-19). A primeira resposta
// chega ao servidor e se perde na volta (route.fetch + route.abort); o segundo toque manda a mesma chave e o servidor devolve a
// resposta original: uma carga só. Roda no desktop e nos perfis de toque (o fluxo é o mesmo; sem rolagem lateral).

test("«Montar carga» tocado de novo depois de a resposta se perder não monta outra carga", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const { get } = await prepararCargaIdempotente(page, "montar");
  const chaves = await perderPrimeiraResposta(page, "/v1/entregas");

  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-nova-carga").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(2);
  await page.getByTestId("entregas-grupo").filter({ hasText: "Barra" }).getByTestId("entregas-grupo-todas").check();
  await expect(page.getByTestId("entregas-montar")).toContainText("(2)");
  await page.getByTestId("entregas-entregador").selectOption({ label: "Diego Idem" });
  await page.getByTestId("entregas-montar").click();
  await expect.poll(() => chaves.length).toBe(1);
  await expect(page.getByTestId("entregas-montar")).toBeEnabled(); // a tela ficou aberta, com a mesma seleção
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  await page.getByTestId("entregas-montar").click(); // o segundo toque
  await expect(page.getByTestId("entrega-detalhe")).toBeVisible();
  await expect(page.getByTestId("entrega-parada")).toHaveCount(2);
  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  const cargas = ((await get("/entregas")) as { items: { paradas: number }[] }).items;
  expect(cargas).toHaveLength(1);
  expect(cargas[0]!.paradas).toBe(2);
});

test("«Criar cargas do dia» tocado de novo depois de a resposta se perder não cria as cargas de novo", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const { get, post, entregador } = await prepararCargaIdempotente(page, "dia");
  await post("/entregas/veiculos", { placa: "IDM1A23", descricao: "Fiorino idempotente", entregador_id: entregador });
  const chaves = await perderPrimeiraResposta(page, "/v1/entregas/cargas-do-dia");

  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-montar-dia").click();
  await expect(page.getByTestId("cargas-dia-quadro")).toBeVisible();
  await expect(page.getByTestId("cargas-dia-resumo")).toContainText("2 vendas em 1 carga");
  await page.getByTestId("cargas-dia-criar").click();
  await expect.poll(() => chaves.length).toBe(1);
  await expect(page.getByTestId("cargas-dia-quadro")).toBeVisible(); // a tela ficou aberta, com as mesmas cargas
  await expect(page.getByTestId("cargas-dia-criar")).toBeEnabled();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  await page.getByTestId("cargas-dia-criar").click(); // o segundo toque
  await expect(page.getByTestId("cargas-dia-quadro")).toBeHidden();
  await expect(page.getByTestId("entrega-linha")).toHaveCount(1);
  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  const cargas = ((await get("/entregas")) as { items: { veiculo_placa: string; paradas: number }[] }).items;
  expect(cargas).toHaveLength(1);
  expect(cargas[0]!.paradas).toBe(2);
});
