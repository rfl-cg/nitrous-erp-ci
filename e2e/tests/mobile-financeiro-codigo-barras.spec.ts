import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista } from "./helpers/listas";

// FIN-03: colar a linha digitável na conta a pagar preenche vencimento e valor, confere os dígitos e guarda o código.
// Vetores gerados por cnab.CodigoBarras (banco 341, 15/03/2027, R$ 1.234,56) e por barrasConvenio (energia, valor efetivo, mod 10).
const BARRAS = "34194175100001234560000123456789012345678901";
const LINHA = "34190.00017 23456.789017 23456.789017 4 17510000123456";
const LINHA_ERRADA = "34190.00018 23456.789017 23456.789017 4 17510000123456"; // dígito do campo 1 trocado
const CONVENIO = "836000000015 234500001230 456789012345 567890000001";

test("conta a pagar: linha digitável preenche vencimento e valor e valida os dígitos", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  await cadastrarEmpresa(page, "Barras FIN03", emailUnico("fin03", info), { nome: "Admin FIN03" });

  await page.goto("/financeiro/contas-a-pagar/novo");
  const campo = page.getByTestId("lanc-codigo-barras");
  await expect(campo).toBeVisible();
  if (touch) expect(await campo.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))).toBeGreaterThanOrEqual(16);

  // dígito errado: mensagem do servidor, nada é preenchido
  await campo.fill(LINHA_ERRADA);
  await expect(page.getByText(/campo 1 da linha digitável não confere/)).toBeVisible();
  await expect(page.getByTestId("lanc-valor")).toHaveValue("");

  // linha correta: preenche
  await campo.fill(LINHA);
  await expect(page.getByTestId("lanc-codigo-resumo")).toContainText("341");
  await expect(page.getByTestId("lanc-valor")).toHaveValue("1.234,56");
  await expect(page.getByTestId("lanc-vencimento")).toHaveValue("2027-03-15");
  await expect(page.getByTestId("lanc-descricao")).toHaveValue(/^Boleto /);

  // convênio: valor sem vencimento (o vencimento anterior fica)
  await campo.fill(CONVENIO);
  await expect(page.getByTestId("lanc-valor")).toHaveValue("123,45");
  await expect(page.getByTestId("lanc-vencimento")).toHaveValue("2027-03-15");

  // volta ao boleto, escolhe plano e salva: o código fica guardado
  await campo.fill(LINHA);
  await expect(page.getByTestId("lanc-valor")).toHaveValue("1.234,56");
  await page.getByTestId("lanc-descricao").fill("Aluguel do galpão");
  await escolherDaLista(page.getByTestId("lanc-plano"), { index: 1 });
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/contas-a-pagar\/[0-9a-f-]{36}$/);
  const id = page.url().split("/").pop()!;

  await page.goto(`/financeiro/contas-a-pagar/${id}/editar`);
  await expect(page.getByTestId("lanc-codigo-barras")).toHaveValue(BARRAS);
  // passar pelo campo sem digitar não refaz o preenchimento: o valor e o vencimento editados ficam
  await expect(page.getByTestId("lanc-descricao")).toHaveValue("Aluguel do galpão");
  await page.getByTestId("lanc-valor").fill("999,00");
  await page.getByTestId("lanc-vencimento").fill("2027-04-20");
  await page.getByTestId("lanc-codigo-barras").focus();
  await page.keyboard.press("Tab");
  await page.waitForTimeout(500);
  await expect(page.getByTestId("lanc-valor")).toHaveValue("999,00");
  await expect(page.getByTestId("lanc-vencimento")).toHaveValue("2027-04-20");
  // conta aberta com o mesmo código: novo lançamento avisa
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-codigo-barras").fill(LINHA);
  await expect(page.getByTestId("lanc-codigo-repetido")).toContainText("Aluguel do galpão");
  await page.goto(`/financeiro/contas-a-pagar/${id}/editar`);
  if (touch) await verificaLayout(page);
  // conta a receber não tem o campo
  await page.goto("/financeiro/contas-a-receber/novo");
  await expect(page.getByTestId("lanc-descricao")).toBeVisible();
  await expect(page.getByTestId("lanc-codigo-barras")).toHaveCount(0);
});
