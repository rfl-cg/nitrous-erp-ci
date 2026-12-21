import { expect, test, type Locator, type Page } from "@playwright/test";
import { medirLayout } from "./helpers/layout";
import { cadastrarEmpresa } from "./helpers/empresa";
import { arrastar, centro } from "./helpers/toque";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// YT-11: horários de acesso em grade de meia hora, pintada com o mouse (computador) ou com o dedo (toque: segurar e arrastar;
// tocar marca uma faixa) e também pelo teclado. Roda no computador e em todos os perfis de toque.

const celula = (p: Page, d: number, f: number) => p.locator(`[data-d="${d}"][data-f="${f}"]`);
const ligada = async (l: Locator) => (await l.getAttribute("aria-selected")) === "true";

/** Pinta de (d1,f1) a (d2,f2) com o mouse (arrastando) ou com o dedo (segurar e arrastar, pelo protocolo do navegador). */
async function pintar(p: Page, toque: boolean, a: [number, number], b: [number, number]) {
  await celula(p, ...a).evaluate((el) => el.scrollIntoView({ block: "center" })); // os dois pontos precisam caber na janela, sem rolar no meio do gesto
  const ini = await centro(celula(p, ...a));
  const fim = await centro(celula(p, ...b));
  if (!toque) {
    await p.mouse.move(ini.x, ini.y);
    await p.mouse.down();
    await p.mouse.move(fim.x, fim.y, { steps: 12 });
    await p.mouse.up();
    return;
  }
  await arrastar(p, ini, fim, { passos: 12, seguraMs: 400 }); // segurar: depois de 250 ms o dedo passa a pintar
}

test("funcionario: horarios de acesso em grade de meia hora", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresa(p, `Grade ${Date.now()}`, `grade.${info.project.name}.${Date.now()}@nitrous.test`);
  await p.goto("/cadastros/funcionarios/novo?completo=1");
  await p.getByTestId("func-nome").fill("Ana Grade");
  const grade = p.getByRole("grid", { name: /Horários de acesso/ });
  await grade.scrollIntoViewIfNeeded();
  await expect(grade).toBeVisible();
  // novo funcionário nasce com «sempre»
  await expect(p.getByTestId("gh-resumo")).toContainText("Acesso a qualquer hora");
  await expect(celula(p, 3, 0)).toHaveAttribute("aria-selected", "true");

  // limpar e pintar a segunda-feira, 08:30 às 12:00 (faixas 17 a 23)
  await p.locator('[data-preset="limpar"]').click();
  await expect(p.getByTestId("gh-resumo")).toContainText("Nenhuma hora marcada");
  await expect(p.getByTestId("gh-vazio")).toBeVisible();
  await pintar(p, toque, [1, 17], [1, 23]);
  for (let f = 16; f <= 24; f++) expect(await ligada(celula(p, 1, f)), `faixa ${f}`).toBe(f >= 17 && f <= 23);
  await expect(p.getByTestId("gh-resumo")).toContainText("Seg");
  await expect(p.getByTestId("gh-resumo")).toContainText("08:30 às 12:00");
  await expect(p.getByTestId("gh-vazio")).toHaveCount(0);

  // o primeiro quadrado decide: arrastar a partir de uma faixa marcada desmarca
  await pintar(p, toque, [1, 23], [1, 20]);
  expect(await ligada(celula(p, 1, 20))).toBe(false);
  expect(await ligada(celula(p, 1, 19))).toBe(true);

  // marcar uma faixa só: clique (mouse) ou toque curto; depois, o teclado
  await celula(p, 2, 30)[toque ? "tap" : "click"]();
  expect(await ligada(celula(p, 2, 30))).toBe(true);
  await celula(p, 2, 30).focus();
  await p.keyboard.press("Space");
  expect(await ligada(celula(p, 2, 30))).toBe(false);

  // dia inteiro pelo cabeçalho
  await p.getByRole("rowheader", { name: /Marcar quarta inteiro/ }).or(p.getByRole("columnheader", { name: /Marcar quarta inteiro/ })).click();
  expect(await ligada(celula(p, 3, 0))).toBe(true);
  expect(await ligada(celula(p, 3, 47))).toBe(true);
  await p.locator('[data-preset="limpar"]').click();
  await pintar(p, toque, [1, 17], [1, 23]);

  // encerrar sessões fora do horário
  await p.getByRole("switch", { name: "Encerrar sessões fora do horário" }).click();
  await expect(p.getByText("Aviso na tela 10 minutos antes")).toBeVisible();

  // layout: sem rolagem lateral e sem nada fora da tela
  const ruins = await medirLayout(p, { navegacao: ".asst-nao-existe", formularios: toque });
  expect(ruins, ruins.join(" | ")).toEqual([]);

  await p.getByTestId("salvar").click();
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Ana Grade");
  await p.reload();
  const g2 = p.getByRole("grid", { name: /Horários de acesso/ });
  await g2.scrollIntoViewIfNeeded();
  for (const f of [16, 17, 23, 24]) expect(await ligada(celula(p, 1, f)), `depois de salvar, faixa ${f}`).toBe(f >= 17 && f <= 23);
  const mostrarMad = p.getByRole("button", { name: /^Mostrar 00:00/ });
  if (await mostrarMad.count()) await mostrarMad.click(); // no celular a madrugada sem faixa marcada fica escondida
  expect(await ligada(celula(p, 3, 0))).toBe(false);
  await expect(p.getByRole("switch", { name: "Encerrar sessões fora do horário" })).toHaveAttribute("aria-checked", "true");
  await expect(p.getByTestId("gh-resumo")).toContainText("08:30 às 12:00");
  await ctx.close();
});
