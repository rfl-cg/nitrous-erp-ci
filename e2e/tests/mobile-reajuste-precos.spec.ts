import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { medirLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// PRC-01: «Reajustar preços» (Itens › Mais): filtro e regra, prévia linha a linha (cartões no toque), aplicar e «Desfazer o reajuste».
// Computador e perfis de toque; o que muda vem de `perfil(info)` (nunca do nome do projeto).

test("reajuste de preços: prévia, aplicar e desfazer", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const p = perfil(info);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "reajuste", empresa: "Reajuste Preços E2E", nome: "Dona Reajuste", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const criar = async (nome: string, custo: string, valor: string) => {
    const x = await post("/produtos", { nome, unidade_id: unidade, custo, despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }], precos: [{ tabela_id: tabela, valor }] });
    return x.id as string;
  };
  const a = await criar("Arroz Reajuste 5 kg", "10,00", "20,00");
  const b = await criar("Feijão Reajuste 1 kg", "5,00", "9,00");
  const c = await criar("Café Reajuste 500 g", "8,00", "15,00");
  const preco = async (id: string) => ((await get(`/produtos/${id}`)).precos[0].valor as string);

  await entrar(page, email, { exato: true, titulo: "Dona" });

  // entrada pelo menu Mais da lista de produtos
  await page.goto("/itens/produtos");
  await page.getByRole("button", { name: "Mais", exact: true }).click();
  await page.getByRole(p.celular ? "button" : "link", { name: "Reajustar preços" }).click();
  // o celular segue o desenho aprovado (reajuste.webp): o título é o assunto, não o verbo
  await expect(page.getByRole("heading", { level: 1, name: p.celular ? "Reajuste de preços" : "Reajustar preços" })).toBeVisible();

  // regra: +10% com preço terminando em ,90
  await page.getByTestId("reajuste-valor").fill("10");
  await page.getByLabel("Arredondar o preço de venda").selectOption("90");
  await page.getByTestId("reajuste-ver-previa").click();
  await expect(page.getByTestId("reajuste-afetados")).toHaveText("3");
  const linhas = page.getByTestId("reajuste-linha"); // celular: linha de produto; demais: tabela
  await expect(linhas).toHaveCount(3);
  await expect(linhas.filter({ hasText: "Arroz Reajuste" })).toContainText("21,90"); // 22,00 → 21,90 (o ,90 mais próximo)
  await expect(linhas.filter({ hasText: "Feijão Reajuste" })).toContainText("9,90");

  // celular: a prévia vira cartões, sem tabela e sem rolagem lateral; todos os tamanhos: nada estoura
  if (p.celular) await expect(page.locator("table.reaj-tabela")).toHaveCount(0);
  const problemas = await medirLayout(page, { formularios: true });
  expect(problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  if (p.toque) expect(problemas).toEqual([]);
  expect(await preco(a)).toBe("20.00"); // a prévia não grava

  // aplicar (a confirmação abre um diálogo)
  await page.getByTestId("reajuste-aplicar").click();
  await page.getByRole("dialog").getByRole("button", { name: "Aplicar reajuste" }).click();
  await expect(page.getByTestId("reajuste-resultado")).toContainText("3 produtos reajustados");
  expect(await preco(a)).toBe("21.90");
  expect(await preco(b)).toBe("9.90");
  expect(await preco(c)).toBe("16.90");

  // histórico: ver o reajuste e desfazer
  await page.getByRole("tab", { name: "Histórico" }).click();
  await expect(page.getByTestId("reajuste-historico")).toBeVisible();
  const linhaHist = p.celular ? page.locator(".lista-cartao").first() : page.getByTestId("reajuste-hist-linha").first();
  await expect(linhaHist).toContainText("Aplicado");
  await linhaHist.getByTestId("reajuste-ver").click();
  await expect(page.getByRole("dialog")).toContainText("Arroz Reajuste");
  expect((await medirLayout(page, {})).filter((x) => x.startsWith("rolagem"))).toEqual([]);
  await page.getByTestId("reajuste-desfazer").click();
  await page.getByRole("dialog").getByRole("button", { name: "Desfazer reajuste" }).click();
  await expect(page.getByTestId("reajuste-desfeito")).toContainText("3 produtos voltaram");
  expect(await preco(a)).toBe("20.00");
  expect(await preco(b)).toBe("9.00");
  expect(await preco(c)).toBe("15.00");
  // desfeito uma vez só: o botão some
  await expect(page.getByTestId("reajuste-desfazer")).toHaveCount(0);
});
