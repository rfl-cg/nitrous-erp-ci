import { empresaPorApi } from "./helpers/api-empresa";
import { configurarEstabelecimento, escolherAdquirente, fecharResultado, fixtureDoAdquirente, importarExtrato } from "./helpers/cartoes";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-01e: conciliação de cartões da Getnet. Troca a adquirente no seletor, configura o código do estabelecimento, importa o Extrato
// Eletrônico V10 (vendas e pagamento consolidado, os mesmos arquivos sintéticos dos testes Go), vê as vendas e os
// repasses e confere que importar de novo não repete nada e que a Stone continua separada. Nenhuma chamada real. Roda no computador e nos
// perfis de toque (o nome mobile-*.spec.ts liga os cinco); a rolagem lateral é conferida pela largura da janela, não pelo nome do perfil.

const fixture = fixtureDoAdquirente("getnet");

test("Cartões Getnet: escolher a Getnet, importar vendas e o pagamento consolidado e ver vendas e repasses", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const { email, get } = await empresaPorApi(request, { prefixo: "getnet", empresa: "Cartões Getnet E2E", nome: "Operador Cartões", cnpj: "11222333000181", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // 1) trocar para a Getnet recomeça a tela e muda os textos; a Getnet só entra por arquivo
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Conciliação de cartões");
  await escolherAdquirente(page, "getnet", "Getnet");
  await expect(page.getByTestId("cartoes-sincronizar")).toHaveCount(0);
  if (toque) await semRolagemLateral(page);

  // 2) o código do estabelecimento da loja
  await configurarEstabelecimento(page, "123456789");

  // 3) vendas (PF): 4 vendas e 6 parcelas; o mesmo arquivo de novo não repete nada
  await importarExtrato(page, { nome: "EXTRATO_20261117.TXT", buffer: fixture("extrato-vendas.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("4 vendas lidas");
  await fecharResultado(page);
  await expect(page.getByTestId("cartoes-linha-parcela")).toHaveCount(6);
  await expect(page.getByTestId("cartoes-linha-parcela").filter({ hasText: "Mastercard" })).toHaveCount(3);
  if (toque) await semRolagemLateral(page);
  await importarExtrato(page, { nome: "de-novo.TXT", buffer: fixture("extrato-vendas.txt") });
  await expect(page.getByText("já foi importado antes").first()).toBeVisible();
  await fecharResultado(page);
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=getnet&per_page=50")) as { total: number }).total).toBe(6);

  // 4) pagamento consolidado: o RV e a parcela marcam as parcelas e trazem dois repasses (o do dia e o da antecipação)
  await importarExtrato(page, { nome: "EXTRATO_20261216.TXT", buffer: fixture("extrato-consolidado.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("2 repasses novos");
  await fecharResultado(page);
  const pagas = (await get("/financeiro/cartoes/parcelas?adquirente=getnet&situacao=paga&per_page=50")) as { total: number };
  expect(pagas.total).toBe(3);
  await page.getByRole("tab", { name: /Repasses/ }).click();
  await expect(page.getByTestId("cartoes-linha-repasse")).toHaveCount(2);
  await expect(page.getByTestId("cartoes-linha-repasse").filter({ hasText: "195,00" })).toHaveCount(1);
  await expect(page.getByTestId("cartoes-linha-repasse").filter({ hasText: "95,80" })).toHaveCount(1);
  if (toque) await semRolagemLateral(page);

  // 5) a Stone segue separada
  await page.getByTestId("cartoes-adquirente").selectOption("stone");
  await expect(page.getByText(/Arquivo de conciliação da Stone/).first()).toBeVisible();
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=stone")) as { total: number }).total).toBe(0);
});
