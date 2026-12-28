import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { arrastar, centro, dedo, type Ponto } from "./helpers/toque";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// UX-36: arrastar o campo no desenho da etiqueta não prende no toque.
// - o `pointercancel` (o navegador toma o gesto) termina o arrasto e o campo fica onde estava;
// - um movimento depois do cancelamento não mexe mais no campo;
// - sair da tela no meio do gesto não deixa ouvinte vivo nem erro de console.
// Roda no computador e em todos os perfis de toque (nome `mobile-*`); sem asserção amarrada ao nome do perfil.

/** Arrasta o campo `dy` px com o dedo, do início ao `touchEnd` (8 passos). */
const descer = (page: Page, ini: Ponto, dy: number) => arrastar(page, ini, { x: ini.x, y: ini.y + dy }, { passos: 8 });

test("etiquetas: arrastar o campo termina no pointercancel e não prende ao sair da tela", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.medio);
  const { erros } = vigiarErrosDaPagina(page);

  const { email } = await empresaPorApi(request, { prefixo: "etiquetas-arrastar", empresa: "Arrastar Etiquetas E2E", nome: "Dono Arrastar" }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true }); // sem esperar, o `goto` abaixo aborta o login em voo
  // só depois de entrar: a tela de login confere a sessão que ainda não existe e o navegador registra o 401 no console
  page.on("console", (m) => m.type() === "error" && erros.push(m.text()));

  await page.goto("/itens/etiquetas");
  await page.getByRole("tab", { name: "Modelos" }).click();
  await page.getByTestId("novo-modelo").click();

  // O modelo novo traz 3 campos; o primeiro («Nome do produto») está selecionado. A escala (px por mm) depende do tamanho do modelo
  // (`min(8, 320/largura, 220/altura)`), então sai do DOM: largura do desenho ÷ largura do modelo em mm. O resultado esperado segue a regra do app:
  // y + dy/escala, preso entre 0 e (altura do modelo − altura do campo), arredondado a 0,5 mm.
  const campo = page.locator(".eti-edit .eti-campo").first();
  const y = page.getByRole("textbox", { name: "Y (mm)", exact: true });
  await expect(campo).toBeVisible();
  await expect(y).toHaveValue(/^1[.,]5$/);
  // Só o 1º campo fica no desenho: os outros dois, desenhados por cima, o cobrem depois que ele desce, e o dedo pegaria o errado.
  const campos = page.locator(".eti-edit .eti-campo");
  for (const i of [2, 1]) {
    await campos.nth(i).click();
    await page.getByRole("button", { name: "Remover campo" }).click();
  }
  await expect(campos).toHaveCount(1);
  await expect(y).toHaveValue(/^1[.,]5$/);
  // Em tela estreita o «Remover campo» fica embaixo: a página rola até ele e o desenho vai para trás da barra do topo, onde o dedo pegaria a barra.
  await page.locator(".eti-edit").evaluate((el) => el.scrollIntoView({ block: "center" }));
  const mm = async (l: Locator) => parseFloat((await l.inputValue()).replace(",", "."));
  // A medida do modelo é obrigatória: o « *» do CSS entra no nome acessível. Sem ele, «Largura (mm)» é a largura do CAMPO selecionado (60,5).
  const largura = page.getByRole("textbox", { name: "Largura (mm) *", exact: true });
  await expect(largura).toHaveValue(/^63[.,]5$/);
  const larguraModelo = await mm(largura);
  const desenho = (await page.locator(".eti-edit").boundingBox())!;
  const pxPorMm = desenho.width / larguraModelo;
  const esperado = async (y0: number, dy: number) => {
    const maxY = (desenho.height - (await campo.boundingBox())!.height) / pxPorMm;
    return Math.round(Math.min(Math.max(0, y0 + dy / pxPorMm), maxY) * 2) / 2;
  };
  /** O painel mostra o número com vírgula e sem casa decimal quando é inteiro («8» ou «8,5»). */
  const igual = (n: number) => new RegExp(`^${String(n).replace(".", "[.,]")}(?:[.,]0)?$`);
  let atual = await mm(y);
  const confere = async (dy: number) => {
    atual = await esperado(atual, dy);
    await expect(y).toHaveValue(igual(atual));
  };

  // 1) arrasto completo (dedo ou mouse): o y novo aparece no painel e o campo fica onde foi solto.
  if (hasTouch) await descer(page, await centro(campo), 32);
  else {
    const c = await centro(campo);
    await page.mouse.move(c.x, c.y);
    await page.mouse.down();
    await page.mouse.move(c.x, c.y + 32, { steps: 4 });
    await page.mouse.up();
    await page.mouse.move(c.x, c.y + 96, { steps: 4 }); // depois de soltar nada mais segue o mouse
  }
  await confere(32);
  expect(atual).toBeGreaterThan(1.5);

  if (hasTouch) {
    // 2) gesto tomado pelo navegador: o touchCancel vira pointercancel. O campo fica onde estava, o mesmo toque mexendo depois
    // não anda mais com ele e um arrasto novo, logo em seguida, anda exatamente a distância pedida.
    const t = await dedo(page, await centro(campo));
    await t.inicio();
    await t.desce(32);
    await confere(32);
    const parado = atual;
    await t.cancela();
    await t.mexeDepois(96);
    await t.mexeDepois(-64);
    await expect(y).toHaveValue(igual(parado));
    await t.fecha();
    await descer(page, await centro(campo), 32);
    await confere(32);
    expect(atual).toBeGreaterThan(parado);
  }

  // 3) sair da tela no meio do gesto: fecha o editor com o dedo (ou o botão do mouse) ainda no campo, volta e arrasta de novo, sem erro.
  // O «Cancelar» vai pelo teclado: com o botão do mouse preso no campo (ponteiro capturado), um clique nele não existe.
  const p = await centro(campo);
  const toque = hasTouch ? await dedo(page, p) : null;
  if (toque) {
    await toque.inicio();
    await toque.desce(16);
  } else {
    await page.mouse.move(p.x, p.y);
    await page.mouse.down();
    await page.mouse.move(p.x, p.y + 16, { steps: 4 });
  }
  await page.getByRole("button", { name: "Cancelar", exact: true }).press("Enter");
  await expect(page.locator(".eti-edit")).toHaveCount(0);
  if (toque) {
    await toque.solta();
    await toque.fecha();
  } else {
    await page.mouse.up();
  }
  await page.getByTestId("novo-modelo").click();
  const novo = page.locator(".eti-edit .eti-campo").first();
  await expect(y).toHaveValue(/^1[.,]5$/);
  if (hasTouch) await descer(page, await centro(novo), 32);
  else {
    const c = await centro(novo);
    await page.mouse.move(c.x, c.y);
    await page.mouse.down();
    await page.mouse.move(c.x, c.y + 32, { steps: 4 });
    await page.mouse.up();
  }
  atual = 1.5;
  await confere(32);

  expect(erros, erros.join("\n")).toEqual([]);
});
