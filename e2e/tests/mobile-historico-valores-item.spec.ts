import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { medirLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// IT-01: aba «Histórico» da ficha do item mostra o preço por tabela e o custo ao longo do tempo (linha do tempo + curva),
// com quem mudou e de onde veio. Computador e perfis de toque (o que muda vem de `perfil(info).toque`).

test("histórico de valores na ficha do produto", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "histval", empresa: "Histórico Valores E2E", nome: "Dona Histórico", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const corpo = (valor: string, custo: string) => ({ nome: "Arroz Tipo 1 5 kg", codigo: "ARZ-001", unidade_id: unidade, custo, despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }], precos: [{ tabela_id: tabela, valor }] });
  const item = await post("/produtos", corpo("20,00", "10,00"));
  await put(`/produtos/${item.id}`, corpo("22,00", "10,00"));
  await put(`/produtos/${item.id}`, corpo("25,00", "11,00"));

  await entrar(page, email, { exato: true, titulo: "Dona" });

  await page.goto(`/itens/produtos/${item.id}`);
  if (perfil(info).celular) await page.locator("summary", { hasText: "Histórico" }).click();
  else await page.getByRole("tab", { name: "Histórico", exact: true }).click();
  const bloco = page.getByTestId("historico-valores");
  await expect(bloco).toBeVisible();
  const preco = bloco.getByTestId("hv-serie").first();
  // do mais recente para o mais antigo: 25 (edição), 22 (edição), 20 (cadastro inicial)
  const pontos = preco.getByTestId("hv-ponto");
  await expect(pontos).toHaveCount(3);
  await expect(pontos.nth(0)).toContainText("25,00");
  await expect(pontos.nth(0)).toContainText("Edição do cadastro");
  await expect(pontos.nth(0)).toContainText("Dona Histórico");
  await expect(pontos.nth(2)).toContainText("Cadastro inicial");
  await expect(preco.locator("svg[role=img]")).toBeVisible();

  await bloco.getByRole("tab", { name: "Custo", exact: true }).click();
  const custo = bloco.getByTestId("hv-serie").first();
  await expect(custo.getByTestId("hv-ponto").first()).toContainText("11,00");

  // sem rolagem lateral em nenhum tamanho; cartões no toque
  const problemas = await medirLayout(page, {});
  expect(problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  if (perfil(info).toque) expect(problemas).toEqual([]);
});
