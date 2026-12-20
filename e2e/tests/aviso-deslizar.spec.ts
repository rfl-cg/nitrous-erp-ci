import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";

// Aviso com pavio: deslizar para baixo fecha, soltar antes do limite volta ao lugar, Esc fecha o mais novo;
// aviso de notificação nova do sino (só quando a contagem sobe) e a preferência «Mostrar aviso quando chegar notificação».
// Sem nome de perfil: o gesto usa o ponteiro (mouse no computador, toque no celular, o mesmo código de pointer events).

const run = Date.now().toString(36);
const email = `aviso.${run}@nitrous.test`;
let naoLidas = 0;

async function aviso(page: Page) {
  // o menu da conta mostra «Atalhos de teclado» como aviso, sem gravar nada
  await page.getByTestId("menu-conta").click();
  await page.getByRole("button", { name: "Atalhos de teclado" }).click();
  return page.getByRole("status").filter({ hasText: "Ctrl+K busca" });
}

test.describe.serial("Aviso deslizante", () => {
  let page: Page;

  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage();
    await page.clock.install();
    await page.route("**/v1/notificacoes/nao-lidas", (r) => r.fulfill({ json: { nao_lidas: naoLidas } }));
    await page.route(/\/v1\/notificacoes\?/, (r) => r.fulfill({ json: { items: [{ id: "n1", aviso: "x", categoria: "sistema", importancia: "info", lida: false, link: "/", ocorrida_em: new Date().toISOString(), texto: "t", titulo: "Pedido 1043 aprovado" }], nao_lidas: naoLidas, page: 1, per_page: 1, total: 1 } }));
    await cadastrarEmpresa(page, `Aviso ${run}`, email, { nome: "Admin Aviso" });
  });
  test.afterAll(async () => {
    await page.close();
  });

  test("tem o pavio e o texto de sempre; deslizar para baixo fecha", async () => {
    const t = await aviso(page);
    await expect(t).toBeVisible();
    await expect(t.locator(".toast-pavio")).toHaveCount(1);
    const b = (await t.boundingBox())!;
    const x = b.x + 20, y = b.y + b.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x, y + 30, { steps: 4 });
    await page.mouse.move(x, y + 70, { steps: 4 });
    await page.mouse.up();
    await expect(t).toBeHidden();
  });

  test("soltar antes do limite volta ao lugar", async () => {
    const t = await aviso(page);
    await expect(t).toBeVisible();
    const b = (await t.boundingBox())!;
    const x = b.x + 20, y = b.y + b.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x, y + 12, { steps: 3 });
    await page.mouse.up();
    await page.clock.runFor(600);
    await expect(t).toBeVisible();
  });

  test("Esc fecha o aviso mais novo quando nada está aberto", async () => {
    const t = page.getByRole("status").filter({ hasText: "Ctrl+K busca" });
    await page.mouse.move(5, 5);
    await page.keyboard.press("Escape");
    await expect(t).toBeHidden();
  });

  test("aviso que nasce sob o mouse parado ainda some pelo tempo", async () => {
    // o mouse fica onde o aviso vai aparecer (canto inferior direito) e não se mexe; o aviso nasce por teclado
    const v = page.viewportSize()!;
    await page.mouse.move(v.width - 120, v.height - 40);
    await page.getByTestId("menu-conta").focus();
    await page.keyboard.press("Enter");
    await page.getByRole("button", { name: "Atalhos de teclado" }).focus();
    await page.keyboard.press("Enter");
    const t = page.getByRole("status").filter({ hasText: "Ctrl+K busca" });
    await expect(t).toBeVisible();
    await page.clock.runFor(3500);
    await expect(t).toBeHidden();
  });

  test("notificação nova: só quando a contagem sobe, com «Ver» abrindo o painel; a preferência desliga", async () => {
    // primeira carga e contagem igual: nenhum aviso
    await page.clock.fastForward(61_000);
    await expect(page.getByRole("status").filter({ hasText: "Pedido 1043 aprovado" })).toHaveCount(0);
    naoLidas = 1;
    await page.clock.fastForward(61_000);
    const t = page.getByRole("status").filter({ hasText: "Pedido 1043 aprovado" });
    await expect(t).toBeVisible();
    await t.getByRole("button", { name: "Ver" }).click();
    await expect(page.getByTestId("sino-painel")).toBeVisible();
    await page.keyboard.press("Escape");
    // vários de uma vez: um aviso agrupado
    naoLidas = 4;
    await page.clock.fastForward(61_000);
    await expect(page.getByRole("status").filter({ hasText: "3 novos avisos" })).toBeVisible();
    // desligado na conta: o selo muda, o aviso não aparece
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("aviso-notificacao").uncheck();
    await page.keyboard.press("Escape");
    naoLidas = 6;
    await page.clock.fastForward(61_000);
    await expect(page.getByRole("status").filter({ hasText: "2 novos avisos" })).toHaveCount(0);
  });
});
