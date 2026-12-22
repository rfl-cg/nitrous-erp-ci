import { empresaPorApi } from "./helpers/api-empresa";
import { configurarEstabelecimento, escolherAdquirente, fecharResultado, fixtureDoAdquirente, importarExtrato } from "./helpers/cartoes";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-01b: conciliação de cartões da Cielo. Troca a adquirente no seletor da tela, configura o número do estabelecimento (EC), importa o
// Extrato Eletrônico (versão 15: captura e pagamento, os mesmos arquivos sintéticos dos testes Go), vê as vendas e os repasses e confere
// que importar de novo não repete nada e que a Stone continua separada. Nenhuma chamada real. Roda no computador e nos perfis de toque
// (o nome mobile-*.spec.ts liga os cinco).

const fixture = fixtureDoAdquirente("cielo");

test("Cartões Cielo: escolher a Cielo, importar o extrato (captura e pagamento) e ver vendas e repasses", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const { email, get } = await empresaPorApi(request, { prefixo: "cielo", empresa: "Cartões Cielo E2E", nome: "Operador Cartões", cnpj: "11222333000181", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // 1) a tela começa na Stone; trocar para a Cielo recomeça a tela e muda os textos
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Conciliação de cartões");
  await expect(page.getByTestId("cartoes-adquirente")).toHaveValue("stone");
  await escolherAdquirente(page, "cielo", "Cielo");
  await expect(page.getByTestId("cartoes-sincronizar")).toHaveCount(0); // a Cielo só entra por arquivo
  if (toque) await semRolagemLateral(page);

  // 2) o número do estabelecimento (EC) da loja
  await configurarEstabelecimento(page, "1234567890");

  // 3) captura: 3 vendas, 5 parcelas; o mesmo arquivo de novo não repete nada
  await importarExtrato(page, { nome: "CIELO03_20261116.TXT", buffer: fixture("captura-03.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("3 vendas lidas");
  await fecharResultado(page);
  await expect(page.getByTestId("cartoes-linha-parcela")).toHaveCount(5);
  await expect(page.getByTestId("cartoes-linha-parcela").filter({ hasText: "Visa" })).toHaveCount(1);
  await expect(page.getByTestId("cartoes-linha-parcela").filter({ hasText: "Mastercard" })).toHaveCount(3);
  if (toque) await semRolagemLateral(page);
  await importarExtrato(page, { nome: "de-novo.TXT", buffer: fixture("captura-03.txt") });
  await expect(page.getByText("já foi importado antes").first()).toBeVisible();
  await fecharResultado(page);
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=cielo&per_page=50")) as { total: number }).total).toBe(5);

  // 4) pagamento: três repasses (Visa, Mastercard e Elo)
  await importarExtrato(page, { nome: "CIELO04_20261217.TXT", buffer: fixture("liquidacao-04.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("3 vendas lidas");
  await fecharResultado(page);
  await page.getByRole("tab", { name: /Repasses/ }).click();
  await expect(page.getByTestId("cartoes-linha-repasse")).toHaveCount(3);
  await expect(page.getByTestId("cartoes-linha-repasse").filter({ hasText: "Visa Crédito" })).toHaveCount(1);
  if (toque) await semRolagemLateral(page);

  // 5) a Stone segue separada: voltar para ela mostra a tela vazia
  await page.getByTestId("cartoes-adquirente").selectOption("stone");
  await expect(page.getByText(/Arquivo de conciliação da Stone/).first()).toBeVisible();
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=stone")) as { total: number }).total).toBe(0);
});
