import type { Page } from "@playwright/test";

// CEL-15A: no celular (janela abaixo de 768 px) a nota troca de forma — o formulário é dividido em partes, as abas viram
// seções recolhíveis, o item abre numa folha e a emissão pergunta antes. Cada função faz o passo nas duas vistas; no
// computador e no tablet é o passo de sempre.

export const notaNoCelular = (page: Page) => (page.viewportSize()?.width ?? 1280) < 768;

/** Abre a parte do formulário da nota («Geral», «Destinatário», «Produtos», «Transporte», «Pagamento», «Totais»). Só no celular. */
export async function parteDaNota(page: Page, parte: "Geral" | "Destinatário" | "Produtos" | "Transporte" | "Pagamento" | "Totais") {
  if (notaNoCelular(page)) await page.getByRole("tab", { name: new RegExp(`^${parte}`) }).click();
}

/** A aba da página da nota; no celular, a seção recolhível de mesmo nome (aberta, não se toca de novo). */
export async function abaDaNota(page: Page, aba: "Produtos" | "Destinatário" | "Transporte" | "Detalhes" | "Envios" | "Histórico") {
  if (!notaNoCelular(page)) return page.getByRole("tab", { name: aba }).click();
  const secao = page.locator("details", { has: page.locator("summary", { hasText: new RegExp(`^${aba}`) }) });
  await secao.waitFor();
  if ((await secao.getAttribute("open")) === null) await secao.locator("summary").click();
}

/** Onde a situação da nota aparece: ao lado do título no computador; nos selos, no alto, no celular. */
export const situacaoDaNota = (page: Page) => (notaNoCelular(page) ? page.getByTestId("situacao-nota") : page.getByRole("heading", { level: 1 }));

/** «Emitir nota» (ou «Reenviar à Sefaz») na página da nota; o celular pergunta antes de enviar. */
export async function emitirNota(page: Page) {
  await page.getByTestId("emitir-nota").click();
  await confirmarEnvioNoCelular(page);
}

/** A pergunta que o celular faz antes de qualquer envio à Sefaz pela página da nota; no computador não há pergunta. */
export async function confirmarEnvioNoCelular(page: Page) {
  if (notaNoCelular(page)) await page.getByRole("dialog").getByRole("button", { name: /^(Emitir nota|Reenviar à Sefaz)$/ }).click();
}

/** «Compartilhar» da nota; no celular, o da nota ainda não autorizada fica em «Mais ações». */
export async function compartilharNota(page: Page) {
  if (!notaNoCelular(page)) return page.getByRole("button", { name: /Compartilhar/ }).click();
  const botao = page.getByTestId("compartilhar-nota");
  const menu = page.getByTestId("menu-editar");
  await botao.or(menu).first().waitFor();
  if (!(await botao.isVisible())) await menu.click();
  await botao.click();
}

/** «Conferir antes de emitir»: no celular fica em «Mais ações». */
export async function conferirNota(page: Page) {
  if (notaNoCelular(page)) await page.getByTestId("menu-editar").click();
  await page.getByTestId("conferir-nota").click();
}

/** No formulário do celular, os campos de um item ficam na folha que a linha do produto abre. */
export async function abrirItemDaNota(page: Page, n: number) {
  if (!notaNoCelular(page)) return;
  await parteDaNota(page, "Produtos");
  await page.getByRole("button", { name: new RegExp(`^Editar item ${n}:`) }).click();
}

/** A janela de tributação de um item. */
export async function tributacaoDoItem(page: Page, n: number) {
  await abrirItemDaNota(page, n);
  await page.getByLabel(`Tributação do item ${n}`, { exact: true }).click();
}
