import { empresaPorApi } from "./helpers/api-empresa";
import { configurarEstabelecimento, escolherAdquirente, fecharResultado, fixtureDoAdquirente, importarExtrato } from "./helpers/cartoes";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-01c: conciliação de cartões da Rede. Troca a adquirente no seletor, configura o número do estabelecimento (PV), importa o Extrato
// Eletrônico (EEVC de vendas no crédito, EEVD no débito e EEFI financeiro, os mesmos arquivos sintéticos dos testes Go), vê as vendas e os
// repasses e confere que importar de novo não repete nada e que a Stone continua separada. Nenhuma chamada real. Roda no computador e nos
// perfis de toque (o nome mobile-*.spec.ts liga os cinco); a rolagem lateral é conferida pela largura da janela, não pelo nome do perfil.

const fixture = fixtureDoAdquirente("rede");

test("Cartões Rede: escolher a Rede, importar EEVC, EEVD e EEFI e ver vendas e repasses", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const { email, get } = await empresaPorApi(request, { prefixo: "rede", empresa: "Cartões Rede E2E", nome: "Operador Cartões", cnpj: "11222333000181", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // 1) trocar para a Rede recomeça a tela e muda os textos; a Rede só entra por arquivo
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Conciliação de cartões");
  await escolherAdquirente(page, "rede", "Rede");
  await expect(page.getByTestId("cartoes-sincronizar")).toHaveCount(0);
  if (toque) await semRolagemLateral(page);

  // 2) o número do estabelecimento (PV) da loja
  await configurarEstabelecimento(page, "123456");

  // 3) vendas no crédito: 5 vendas e 8 parcelas; o mesmo arquivo de novo não repete nada
  await importarExtrato(page, { nome: "EEVC_20261117.TXT", buffer: fixture("eevc-credito.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("5 vendas lidas");
  await fecharResultado(page);
  await expect(page.getByTestId("cartoes-linha-parcela")).toHaveCount(8);
  await expect(page.getByTestId("cartoes-linha-parcela").filter({ hasText: "Mastercard" })).toHaveCount(3);
  if (toque) await semRolagemLateral(page);
  await importarExtrato(page, { nome: "de-novo.TXT", buffer: fixture("eevc-credito.txt") });
  await expect(page.getByText("já foi importado antes").first()).toBeVisible();
  await fecharResultado(page);
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=rede&per_page=50")) as { total: number }).total).toBe(8);

  // 4) vendas no débito
  await importarExtrato(page, { nome: "EEVD_20261117.TXT", buffer: fixture("eevd-debito.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("1 venda lida");
  await fecharResultado(page);
  await expect(page.getByTestId("cartoes-linha-parcela")).toHaveCount(9);

  // 5) financeiro: o pagamento por resumo (RV) marca as parcelas e traz dois repasses (o do dia e o da antecipação)
  await importarExtrato(page, { nome: "EEFI_20261215.TXT", buffer: fixture("eefi-creditos.txt") });
  await expect(page.getByTestId("cartoes-resultado")).toContainText("2 repasses novos");
  await fecharResultado(page);
  const pagas = (await get("/financeiro/cartoes/parcelas?adquirente=rede&situacao=paga&per_page=50")) as { total: number };
  expect(pagas.total).toBe(5);
  await page.getByRole("tab", { name: /Repasses/ }).click();
  await expect(page.getByTestId("cartoes-linha-repasse")).toHaveCount(2);
  await expect(page.getByTestId("cartoes-linha-repasse").filter({ hasText: "388,50" })).toHaveCount(1);
  if (toque) await semRolagemLateral(page);

  // 6) a Stone segue separada
  await page.getByTestId("cartoes-adquirente").selectOption("stone");
  await expect(page.getByText(/Arquivo de conciliação da Stone/).first()).toBeVisible();
  expect(((await get("/financeiro/cartoes/parcelas?adquirente=stone")) as { total: number }).total).toBe(0);
});
