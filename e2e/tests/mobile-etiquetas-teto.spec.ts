import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// UX-23: teto de etiquetas. Cada produto aceita no máximo 999 e a impressão inteira no máximo 5.000; acima disso, aviso e nada é montado.

test("etiquetas: quantidade por produto tem teto de 999 e a impressão aceita no máximo 5.000", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const run = `${Date.now().toString(36)}`;

  // ---- preparo por API: uma empresa nova com 6 produtos (6 × 999 passa de 5.000) ----
  const { email, get, post } = await empresaPorApi(request, { prefixo: "etiquetas-teto", empresa: "Teto Etiquetas E2E", nome: "Dono Teto" }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN");
  for (let i = 1; i <= 6; i++) {
    await post("/produtos", { nome: `Teto Etiqueta ${i} ${run}`, codigo: `TET-${i}-${run}`.toUpperCase(), ncm: "10063021", origem: 0, unidade_id: un.id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] });
  }

  // ---- tela: login, modelo de etiqueta (sem ele o botão de impressão não monta nada) ----
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Dono");

  await page.goto("/itens/etiquetas");
  await page.getByRole("tab", { name: "Modelos" }).click();
  await page.getByTestId("novo-modelo").click();
  await page.getByTestId("nome-modelo").fill("Teto");
  await page.getByTestId("salvar-modelo").click();
  // o botão do modelo salvo vale para a tabela e para os cartões do celular (lá o nome divide o elemento com o rótulo «Nome»)
  await expect(page.getByRole("button", { name: "Editar Teto", exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Gerar etiquetas" }).click();

  const campo = (n: number) => page.getByLabel(`Quantidade de etiquetas de Teto Etiqueta ${n} ${run}`);
  await page.evaluate(() => {
    (window as unknown as { impressoes: number }).impressoes = 0;
    window.print = () => {
      (window as unknown as { impressoes: number }).impressoes++;
      window.dispatchEvent(new Event("afterprint"));
    };
  });

  // teto por produto: 5000 digitado vira 999
  await campo(1).fill("5000");
  await campo(1).blur();
  await expect(campo(1)).toHaveValue("999");

  // 6 × 999 = 5.994 passa do teto da impressão: aviso, e a impressão não abre
  for (let i = 2; i <= 6; i++) await campo(i).fill("999");
  await page.getByTestId("imprimir-etiquetas").click();
  await expect(page.getByText("No máximo 5.000 etiquetas por impressão. Divida em partes.")).toBeVisible();
  await expect(page.getByTestId("imprimir-etiquetas")).toContainText("5994 etiquetas");
  // nada foi montado: sem janela de impressão nem diálogo de escolha (no toque)
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { impressoes: number }).impressoes)).toBe(0);
});

// UX-34: as medidas da etiqueta são campo de texto decimal (sem type="number"): aceita vírgula e não perde «2,» no meio da digitação.
test("etiquetas: a medida aceita «2,5» com vírgula", async ({ page, request, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "etiquetas-medida", empresa: "Medida Etiquetas E2E", nome: "Dono Medida" }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true }); // sem esperar, o `goto` abaixo aborta o login em voo
  await page.goto("/itens/etiquetas");
  await page.getByRole("tab", { name: "Modelos" }).click();
  await page.getByTestId("novo-modelo").click();
  const largura = page.getByRole("textbox", { name: "Largura (mm)", exact: true }).first();
  await largura.fill("2,5");
  await expect(largura).toHaveValue("2,5");
  await largura.fill("3,");
  await expect(largura).toHaveValue("3,"); // a vírgula no meio da digitação não some
  await largura.press("5");
  await expect(largura).toHaveValue("3,5");
  if (isMobile) await expect(largura).toHaveAttribute("inputmode", "decimal");
});
