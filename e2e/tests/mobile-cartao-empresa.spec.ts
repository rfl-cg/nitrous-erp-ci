import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista } from "./helpers/listas";

// FIN-04: cartão de crédito da empresa. Cadastro do cartão, compra à vista e parcelada, estorno, fechar a fatura (vira UMA conta a pagar),
// pagar a fatura e o limite disponível. Datas em março de 2020 (sem depender do relógio). Roda no computador, no celular e no tablet.

async function lancar(page: Page, minimo: number, o: { data: string; valor: string; descricao: string; parcelas?: string }) {
  await page.getByTestId("lancar-compra").click();
  await verificaLayout(page, { minimo, formularios: true }); // formulário da compra: sem rolagem lateral, campos e botões com alvo de toque
  await page.getByLabel("Data da compra").fill(o.data);
  await page.getByTestId("compra-valor").fill(o.valor);
  if (o.parcelas) await page.getByTestId("compra-parcelas").fill(o.parcelas);
  await page.getByTestId("compra-descricao").fill(o.descricao);
  await escolherDaLista(page.getByTestId("compra-plano"), { label: "1.1.1 - Aluguel" });
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByTestId("salvar-compra")).toHaveCount(0);
}

test("cartão da empresa: lançar, fechar a fatura e pagar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque, celular } = perfil(info);
  const minimo = toque ? 44 : 0; // alvo de 44 px só no toque
  const abrirUltimaFatura = () => (celular ? page.getByTestId("linha-fatura").last() : page.getByTestId("linha-fatura").last().getByTestId("abrir-fatura")).click();
  const api = await empresaPorApi(request, { prefixo: "cartao", empresa: "Cartão E2E", nome: "Dono Cartão", base }, info);

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/financeiro/cartoes");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Cartões de crédito");
  await expect(page.getByTestId("cartao-card")).toHaveCount(0);

  // cadastrar o cartão pela tela
  await page.getByTestId("novo-cartao").click();
  await page.getByTestId("cartao-nome").fill("Visa Empresa");
  await page.getByTestId("cartao-fecha").fill("10");
  await page.getByTestId("cartao-vence").fill("20");
  await page.getByTestId("cartao-limite").fill("5000,00");
  await page.getByTestId("salvar-cartao").click();
  await expect(page.getByTestId("cartao-card")).toHaveCount(1);
  await expect(page.getByTestId("limite-disponivel")).toContainText("5.000,00");
  await verificaLayout(page, { minimo, formularios: true }); // lista com o cartão: cabe na largura, em qualquer perfil

  // compra à vista, compra parcelada em 3x e estorno
  await lancar(page, minimo, { data: "2020-03-05", valor: "300,00", descricao: "Material de escritório" });
  await lancar(page, minimo, { data: "2020-03-08", valor: "100,00", descricao: "Cadeira", parcelas: "3" });
  await expect(page.getByTestId("limite-disponivel")).toContainText("4.600,00");
  await expect(page.getByTestId("linha-fatura")).toHaveCount(3); // março, abril e maio (as parcelas); da mais nova para a mais antiga

  // estorno parcial da compra de março (R$ 50,00), pela própria fatura
  await abrirUltimaFatura();
  await page.getByTestId("item-fatura").filter({ hasText: "Material de escritório" }).getByTestId("estornar-item").click();
  await page.getByTestId("estorno-valor").fill("50,00");
  await page.getByLabel("Data do estorno").fill("2020-03-09");
  await page.getByTestId("confirmar-estorno").click();
  await expect(page.getByTestId("item-fatura")).toHaveCount(3);
  await page.getByRole("button", { name: "Fechar janela" }).click();
  await expect(page.getByTestId("limite-disponivel")).toContainText("4.650,00");

  // a fatura de março: 300 + 33,33 - 50 = 283,33; fecha e vira uma conta a pagar
  await abrirUltimaFatura();
  await expect(page.getByTestId("item-fatura")).toHaveCount(3);
  await expect(page.getByTestId("total-fatura")).toContainText("283,33");
  await page.getByTestId("fechar-fatura").click();
  await expect(page.getByTestId("pagar-fatura")).toBeVisible();
  const lista = await api.get("/financeiro/contas-a-pagar?origem=fatura_cartao");
  expect(lista.items).toHaveLength(1);
  expect(lista.items[0].valor).toBe("283.33");

  // pagar a fatura inteira
  await page.getByTestId("pagar-fatura").click();
  await page.getByTestId("pagar-data").fill("2020-03-20");
  await page.getByTestId("confirmar-pagamento").click();
  await expect(page.getByTestId("pagar-fatura")).toHaveCount(0);
  await expect(page.getByText("Paga", { exact: true }).first()).toBeVisible();

  // o limite devolve o que foi pago: sobram 33,33 + 33,34 em aberto nas faturas seguintes
  await page.getByRole("button", { name: "Fechar janela" }).click();
  await expect(page.getByTestId("limite-disponivel")).toContainText("4.933,33");
});
