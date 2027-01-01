import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral, TEMAS } from "./helpers/layout";
import { guardado, noCelular } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ALT-01b: no catálogo do campo, o produto sem saldo (ou a quantidade acima dele) oferece o chip «Alternativas com saldo»; «Ver» abre a
// folha do substituto. Sem a resposta do servidor, o chip sai do catálogo guardado no aparelho. Lote vencido: teste Go e de unidade.
test("catálogo do campo: chip de alternativas na linha e na folha, com e sem sinal", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = perfil(info).toque;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "altcampo", empresa: "Alternativo Campo", nome: "Dono Campo", base }, info);
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const produto = (nome: string, atual: string) => post("/produtos", { nome, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10,00" }], lojas: [{ loja_id: lojaId, atual }] });
  const lavanda = await produto("Lavanda Esgotada", "0");
  const rosas = await produto("Rosas Cheia", "20");
  const limao = await produto("Limao Pouco", "2");
  await post(`/produtos/${lavanda.id}/alternativos`, { alternativo_id: rosas.id, observacao: "mesma linha" });
  await post(`/produtos/${limao.id}/alternativos`, { alternativo_id: rosas.id });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/campo");
  const linha = page.getByTestId("campo-produto").filter({ hasText: "Lavanda Esgotada" });
  const chip = linha.getByTestId("alt-chip");
  await expect(chip).toContainText("Alternativas com saldo (1)");
  await expect(page.getByTestId("alt-chip")).toHaveCount(1); // Limao tem saldo: sem chip na linha
  if (toque) conferirAlturaDeToque((await chip.boundingBox())!.height);
  await chip.click();
  await expect(linha.getByTestId("alt-da-linha")).toContainText("mesma linha");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page);
  }
  await linha.getByRole("button", { name: "Ver Rosas Cheia" }).click();
  const folhaRosas = page.getByRole("dialog", { name: "Rosas Cheia" });
  await expect(folhaRosas.getByTestId("campo-folha-estoque")).toContainText("20");
  await page.keyboard.press("Escape");
  await expect(folhaRosas).toBeHidden();

  // folha: quantidade acima do saldo
  await page.getByRole("button", { name: "Abrir Limao Pouco" }).click();
  const folhaLimao = page.getByRole("dialog", { name: "Limao Pouco" });
  await expect(folhaLimao.getByTestId("alt-chip")).toHaveCount(0);
  // no celular a folha não tem atalho de quantidade (CEL-05): cinco toques no «+»
  if (noCelular(page)) for (let i = 0; i < 5; i++) await folhaLimao.getByRole("button", { name: "Mais Limao Pouco" }).click();
  else await folhaLimao.getByRole("button", { name: "Mais 5" }).click();
  await expect(folhaLimao.getByTestId("alt-chip")).toContainText("Alternativas com saldo (1)");
  await semRolagemLateral(page);
  await page.keyboard.press("Escape");
  await expect(folhaLimao).toBeHidden();

  // sem a resposta do servidor (como sem sinal), o chip sai do catálogo do aparelho
  await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(3);
  let cortadas = 0;
  await page.route(/\/v1\/produtos\/[^/]+\/alternativas-com-saldo/, (route) => (cortadas++, route.abort("internetdisconnected")));
  await page.reload();
  await expect(chip).toContainText("Alternativas com saldo (1)");
  await chip.click();
  await expect(linha.getByRole("button", { name: "Ver Rosas Cheia" })).toBeVisible();
  expect(cortadas).toBeGreaterThan(0);
});
