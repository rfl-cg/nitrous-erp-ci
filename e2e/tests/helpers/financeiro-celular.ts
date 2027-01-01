// Contas a pagar e a receber no celular (CEL-13A): a lista tem «Filtros» em folha, «Mais ações» em folha,
// seleção ativada por «Selecionar», página da conta com seções recolhíveis e aprovações em tela própria.
// No computador e no tablet continuam a tabela, a barra de filtros, as abas e os menus do cabeçalho.
import { expect, type Page, type TestInfo } from "@playwright/test";
import { perfil } from "./perfil";

export const ehCelularFin = (info: TestInfo) => perfil(info).celular;

/** Abre uma seção da página da conta: aba no computador/tablet, seção recolhível no celular (não fecha se já aberta). */
export async function abrirSecaoFin(page: Page, info: TestInfo, nome: string | RegExp) {
  if (!ehCelularFin(info)) return page.getByRole("tab", { name: nome }).click();
  const detalhe = page.locator("details.fin-recolhivel").filter({ has: page.locator("summary", { hasText: nome }) }).first();
  if ((await detalhe.getAttribute("open")) === null) await detalhe.locator("summary").click();
}

/** Item de «Mais ações» na página da conta: identificador no computador/tablet, rótulo exato na folha do celular. */
export const itemAcaoFin = (page: Page, info: TestInfo, testid: string, nome: string) =>
  ehCelularFin(info) ? page.getByRole("button", { name: nome, exact: true }) : page.getByTestId(testid);

/** Abre os filtros da lista de contas: «Busca avançada» no computador/tablet, «Filtros» no celular. */
export const abrirFiltrosFin = (page: Page, info: TestInfo) =>
  page.getByRole("button", { name: ehCelularFin(info) ? /^Filtros/ : "Busca avançada", exact: !ehCelularFin(info) }).click();

/** Abre uma ação da lista: botão direto no computador/tablet, «Mais ações» → rótulo no celular. */
export async function abrirAcaoListaFin(page: Page, info: TestInfo, testid: string, nome: string) {
  if (!ehCelularFin(info)) return page.getByTestId(testid).click();
  await page.getByRole("button", { name: "Mais ações", exact: true }).click();
  await page.getByRole("button", { name: nome, exact: true }).click();
}

/** Abre a seção recolhível de juros/multa/tarifa dentro da folha de baixa no celular (no computador já fica à vista). */
export async function abrirEncargosBaixaFin(page: Page, info: TestInfo) {
  if (!ehCelularFin(info)) return;
  const detalhe = page.locator("details.fin-recolhivel").filter({ hasText: "Juros, multa, desconto e tarifa" }).first();
  if ((await detalhe.getAttribute("open")) === null) await detalhe.locator("summary").click();
}

/** Abre a seção «Mais opções» do formulário de lançamento no celular (no computador os campos já estão à vista). */
export async function abrirMaisOpcoesFormFin(page: Page, info: TestInfo) {
  if (!ehCelularFin(info)) return;
  const detalhe = page.locator("details.fin-recolhivel").filter({ hasText: "Mais opções" }).first();
  if ((await detalhe.getAttribute("open")) === null) await detalhe.locator("summary").click();
}

/** Abre o Pix / link de pagamento de uma conta a receber a partir da lista (no celular abre a conta e toca em «Mais ações» → «Gerar Pix»). */
export async function abrirPixDaContaFin(page: Page, info: TestInfo, descricao: string) {
  await page.goto("/financeiro/contas-a-receber");
  const linha = page.getByTestId("linha-lancamento").filter({ hasText: descricao }).first();
  if (ehCelularFin(info)) {
    await linha.click();
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Gerar Pix", exact: true }).click();
    return;
  }
  await linha.getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
}

/** No celular, ações que saem do sistema (Pix, link, maquininha) pedem confirmação protegida antes de enviar. */
export async function confirmarEnvioCelular(page: Page, info: TestInfo, botao: string) {
  if (!ehCelularFin(info)) return;
  const bt = page.getByRole("dialog").last().getByRole("button", { name: botao, exact: true });
  await expect(bt).not.toHaveAttribute("aria-disabled", "true");
  await bt.click();
}

/** Toca no botão de baixa depois que a proteção contra toque duplo do rodapé libera (instantâneo no computador/tablet). */
export async function clicarBaixarFin(page: Page) {
  const bt = page.getByTestId("baixar");
  await expect(bt).not.toHaveAttribute("aria-disabled", "true");
  await bt.click();
}
