import { expect, type Locator } from "@playwright/test";

// Listas suspensas. Com mais de dez opções é o `ui/SelectBusca` (campo no computador, botão e folha no toque); com até dez segue
// um `<select>`. Estes ajudantes valem para os dois.

/** Espera as opções chegarem: antes disso a lista longa ainda é um `<select>` só com a opção vazia. */
const carregada = (controle: Locator) => expect.poll(() => controle.evaluate((el) => !(el instanceof HTMLSelectElement) || el.options.length > 1)).toBe(true);

/** O mesmo que `selectOption`: pelo valor, pelo rótulo ou pela posição (a opção vazia é a primeira). */
export async function escolherDaLista(controle: Locator, opcao: string | { label: string } | { index: number }) {
  await carregada(controle);
  if (await controle.evaluate((el) => el instanceof HTMLSelectElement)) {
    await controle.selectOption(opcao);
    return;
  }
  await controle.click();
  const page = controle.page();
  const opcoes = page.getByRole("option").filter({ has: page.locator(".sel-op") });
  const alvo = typeof opcao === "string"
    ? page.locator(`[role="option"]:has(> .sel-op[data-valor="${opcao}"])`)
    : "label" in opcao ? page.getByRole("option", { name: opcao.label, exact: true }) : opcoes.nth(opcao.index);
  await alvo.click();
  await expect(opcoes).toHaveCount(0);
}

/** O valor enviado (`value` do `<select>`). */
export const valorDe = (controle: Locator) => controle.evaluate((el) => (el instanceof HTMLSelectElement ? el.value : (el as HTMLElement).dataset.valor ?? ""));

export const expectValor = (controle: Locator, valor: string) => expect.poll(() => valorDe(controle)).toBe(valor);

/** O rótulo da opção escolhida. */
export const rotuloDe = (controle: Locator) => controle.evaluate((el) =>
  el instanceof HTMLSelectElement ? el.selectedOptions[0]?.text ?? "" : el instanceof HTMLInputElement ? el.value : el.textContent ?? "");

export const expectEscolhida = (controle: Locator, trecho: string) => expect.poll(() => rotuloDe(controle)).toContain(trecho);

/** O meio e as quatro bordas do elemento são dele mesmo: nada por cima (barra de salvar, cabeçalho) e nada cortado. */
export const aVista = (alvo: Locator) => alvo.evaluate((el) => {
  const r = el.getBoundingClientRect();
  const [x, y] = [r.x + r.width / 2, r.y + r.height / 2];
  return [[x, y], [x, r.top + 2], [x, r.bottom - 2], [r.left + 2, y], [r.right - 2, y]].every(([px, py]) => el.contains(document.elementFromPoint(px, py)));
});

/** A primeira e a última opção aparecem de verdade; só a própria lista rola para chegar à última. */
export async function opcoesAVista(caixa: Locator, onde: string) {
  const opcoes = caixa.getByRole("option");
  for (const [qual, opcao, topo] of [["primeira", opcoes.first(), true], ["última", opcoes.last(), false]] as const) {
    await expect.poll(async () => {
      await caixa.evaluate((el, ini) => { el.scrollTop = ini ? 0 : el.scrollHeight; }, topo);
      return aVista(opcao);
    }, { message: `${qual} opção à vista (${onde})` }).toBe(true);
  }
}
