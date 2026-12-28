import { expect, test, type Page } from "@playwright/test";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { barraDoCampo, ehCelular } from "./helpers/navegacao";

// DUP-52: «menos movimento» vem de lib/midia.ts (`reduzMovimento`, lido a cada uso). A folha (Sheet) do toque, ao ser solta antes
// do limite de fechar, volta ao lugar com uma transição de 180 ms; com `prefers-reduced-motion: reduce` ela volta de uma vez, sem deslizar.
// Só o toque tem folha (no computador o mesmo componente é uma janela centrada), então o computador não roda este spec.

const run = Date.now().toString(36);

/** Arrasta a alça da folha 40 px para baixo (abaixo do limite de 80 px) e devolve a `transition` inline logo após soltar. */
async function soltarCedo(page: Page, folha: string): Promise<string> {
  const alca = page.getByRole("dialog", { name: folha }).getByRole("button", { name: "Arrastar para fechar" });
  await alca.hover(); // espera a folha terminar de subir antes de medir
  const caixa = (await alca.boundingBox())!;
  const x = caixa.x + caixa.width / 2;
  const y = caixa.y + caixa.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x, y + 40, { steps: 6 });
  await page.mouse.up();
  return page.getByRole("dialog", { name: folha }).evaluate((el) => (el as HTMLElement).style.transition);
}

test("folha do toque: com movimento reduzido ela volta ao lugar sem deslizar", async ({ browser }, info) => {
  test.skip(!perfil(info).toque, "a folha deslizante só existe no toque");
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  const sufixo = info.project.name;
  await cadastrarEmpresa(page, `Movimento ${run} ${sufixo}`, emailUnico("movimento", info), { nome: "Admin Movimento" });
  await page.goto("/campo");

  await page.emulateMedia({ reducedMotion: "no-preference" });
  // no celular a folha «Mais» não existe mais (CEL-01): a mesma folha é conferida pela leitura de código do catálogo
  await expect(barraDoCampo(page)).toBeVisible();
  const [botao, folha] = (await ehCelular(page)) ? ["campo-leitor", "Ler código"] : ["campo-mais", "Mais"];
  await page.getByTestId(botao).click();
  await expect(page.getByRole("dialog", { name: folha })).toBeVisible();
  expect(await soltarCedo(page, folha)).toContain("transform");

  await page.emulateMedia({ reducedMotion: "reduce" });
  await soltarCedo(page, folha).then((t) => expect(t).toBe(""));
  await expect(page.getByRole("dialog", { name: folha })).toHaveCSS("transform", "none");
  await ctx.close();
});
