import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Tela de entrada «Noite» (design/login-preview.html, opção 2): sempre escura, com a marca gigante e o formulário à esquerda.
// Roda no computador (janelas variadas) e em todos os perfis de toque (a janela do perfil).

const NOITE = "rgb(10, 10, 12)";
const TELAS = [
  ["/login", "Entre na sua empresa"],
  ["/cadastro", "Cadastre sua empresa"],
  ["/esqueci-senha", "Esqueci a senha"],
  ["/redefinir-senha", "Link inválido"],
  ["/confirmar-email", "Confirme seu e-mail"],
  ["/cancelar-troca-email", "Link de cancelamento indisponível"],
  ["/contador/entrar", "Portal do contador"],
  ["/contador/aceitar", "Convite indisponível"],
  ["/a", "Pedido de aprovação"],
] as const;
/** Computador: as duas de sempre, a baixa (rola), a alta e estreita e o limite do desenho lado a lado. */
const JANELAS = [[1920, 1080], [1366, 768], [1366, 600], [1000, 1200], [960, 700]] as const;

/** O que a barra laranja da marca pega por baixo no formulário (a tela no topo). Vazio = nada. */
const sobAsBarras = (page: Page) =>
  page.evaluate(() => {
    const barras = [...document.querySelectorAll(".auth-marca .barra")].map((b) => b.getBoundingClientRect());
    const alvos = [...document.querySelectorAll(".auth-card :is(h1, h1 ~ p, .f > span, input, select, button, a, img, .alert)")];
    return alvos
      .filter((el) => {
        const r = el.getBoundingClientRect();
        return r.width > 0 && barras.some((b) => b.left < r.right - 1 && b.right > r.left + 1 && b.top < r.bottom - 1 && b.bottom > r.top + 1);
      })
      .map((el) => el.textContent?.trim().slice(0, 40) || el.tagName);
  });

/** O que os helpers medem nas telas de entrada: no toque, também os campos e os alvos de 44 px. */
const medida = (toque: boolean) => ({ formularios: toque, navegacao: toque ? ".auth .btn, .auth-forgot, .auth-alt a" : ".sem-alvo", conteudo: ".auth-card" });

test("as telas de entrada são escuras nos dois temas, sem rolagem lateral, e a marca não passa por baixo do formulário", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  for (const [rota, titulo] of TELAS) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1, name: titulo })).toBeVisible();
    await expect(page.locator(".auth-marca")).toHaveAttribute("aria-hidden", "true");
    const janelas = toque ? [[page.viewportSize()!.width, page.viewportSize()!.height]] : JANELAS;
    for (const [largura, altura] of janelas) {
      await emTodasAsLarguras(page, async ({ tema }) => {
        const rotulo = `${rota} ${largura}×${altura} ${tema}`;
        await expect(page.locator(".auth"), rotulo).toHaveCSS("background-color", NOITE);
        await expect(page.locator("body"), rotulo).toHaveCSS("background-color", NOITE);
        // o tema da pessoa continua o dela: só a entrada usa os tokens escuros
        await expect(page.locator("html")).toHaveAttribute("data-theme", tema);
        await assentar(page);
        await semRolagemLateral(page, { repetir: true, mensagem: rotulo });
        await verificaLayout(page, medida(toque));
        expect(await sobAsBarras(page), rotulo).toEqual([]);
      }, { larguras: [largura], altura, redimensionar: !toque });
    }
  }
});

test("«Esqueci a senha» fica na linha do rótulo, sem cobrir o campo, e o Tab segue do e-mail à senha", async ({ page }, info) => {
  await page.goto("/login");
  const senha = page.getByLabel("Senha");
  const link = page.getByRole("link", { name: "Esqueci a senha" });
  const rotulo = page.locator(".auth-senha .f > span");
  await expect(link).toBeVisible();
  await assentar(page);
  const [s, l, r] = [(await senha.boundingBox())!, (await link.boundingBox())!, (await rotulo.boundingBox())!];
  expect(l.y + l.height, "o link não entra no campo").toBeLessThanOrEqual(s.y + 1);
  expect(Math.abs(l.y + l.height / 2 - (r.y + r.height / 2)), "na linha do rótulo").toBeLessThan(6);
  expect(Math.abs(l.x + l.width - (s.x + s.width)), "encostado à direita").toBeLessThan(2);
  if (perfil(info).toque) {
    conferirAlturaDeToque(l.height, "Esqueci a senha");
    await expect(senha).toHaveCSS("font-size", "16px");
  }
  await page.getByLabel("E-mail").focus();
  await page.keyboard.press("Tab");
  await expect(senha).toBeFocused();
});

test("enviando e erro: o botão não muda de largura, os campos travam e a mensagem comprida cabe", async ({ page }, info) => {
  const longa = `Não foi possível entrar com ${"nome.muito.comprido".repeat(6)}@nitrous.test. ${"Confira o e-mail e a senha e tente de novo. ".repeat(3)}`.trim();
  let soltar = () => {};
  const preso = new Promise<void>((ok) => (soltar = ok));
  await page.route(/\/v1\/auth\/login$/, async (rota) => {
    await preso;
    await rota.fulfill(respostaProblema(401, "Unauthorized", { detail: longa }));
  });
  await page.goto("/login");
  await page.getByLabel("E-mail").fill("ninguem@nitrous.test");
  await page.getByLabel("Senha").fill("senha-errada-123");
  await assentar(page);
  const botao = page.locator(".auth-form .btn.primary");
  const antes = (await botao.boundingBox())!.width;
  await botao.click();
  await expect(botao).toHaveText("Entrando…");
  await expect(botao).toBeDisabled();
  await expect(botao).toHaveCSS("opacity", "1");
  await expect(page.getByLabel("E-mail")).not.toBeEditable();
  expect((await botao.boundingBox())!.width).toBeCloseTo(antes, 0);
  soltar();
  await expect(page.getByRole("alert")).toHaveText(longa);
  await expect(botao).toHaveText("Entrar");
  await semRolagemLateral(page, { repetir: true, mensagem: "login com erro comprido" });
  await verificaLayout(page, medida(perfil(info).toque));
});

test("com o teclado aberto, o botão de entrar continua ao alcance", async ({ page }, info) => {
  test.skip(!perfil(info).celular, "só no celular");
  await page.goto("/login");
  // o teclado come mais da metade da altura
  await page.setViewportSize({ width: page.viewportSize()!.width, height: 380 });
  await page.getByLabel("Senha").focus();
  await expect(page.getByRole("button", { name: "Entrar", exact: true })).toBeInViewport({ ratio: 1 }); // roteiro:login:ok só confere onde o botão fica, não entra
});

test("a primeira pintura já é escura, antes de o app saber se há sessão", async ({ page }) => {
  let soltar = () => {};
  const preso = new Promise<void>((ok) => (soltar = ok));
  await page.route(/\/v1\/auth\/refresh$/, async (rota) => {
    await preso;
    await rota.continue();
  });
  const pedido = page.waitForRequest(/\/v1\/auth\/refresh$/);
  await page.goto("/login");
  await pedido;
  await expect(page.locator("html")).toHaveAttribute("data-entrada", "");
  await expect(page.locator("html")).toHaveCSS("color-scheme", "dark");
  await expect(page.locator("body")).toHaveCSS("background-color", NOITE);
  soltar();
  await expect(page.getByRole("heading", { level: 1, name: "Entre na sua empresa" })).toBeVisible();
  await expect(page.locator("html")).not.toHaveAttribute("data-entrada");
});

test("depois de entrar, o tema da pessoa e a cor da barra do navegador voltam", async ({ page }, info) => {
  const { email } = await empresaPorApi(page.request, { prefixo: "entrada.noite", empresa: "Entrada Noite E2E", nome: "Admin Noite" }, info);
  const barra = page.locator('meta[name="theme-color"]');
  await page.addInitScript(() => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: "light", density: "comfortable" })));
  await page.context().clearCookies();
  await page.goto("/login");
  await expect(barra).toHaveAttribute("content", "#0a0a0c");
  await entrar(page, email, { aguardarSaida: true });
  await expect(page.locator(".auth")).toHaveCount(0);
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await expect(page.locator("html")).toHaveCSS("color-scheme", "light");
  await expect(page.locator("body")).toHaveCSS("background-color", "rgb(246, 246, 247)");
  await expect(barra).toHaveAttribute("content", "#e0531f");
});

test("as barras sobem uma vez, não de novo ao trocar de tela, e nada se move com movimento reduzido", async ({ page }) => {
  const animacao = () => page.locator(".auth-marca .barra").first().evaluate((el) => getComputedStyle(el).animationName);
  await page.goto("/login");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  expect(await animacao()).toBe("auth-barra");
  await page.getByRole("link", { name: "Esqueci a senha" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Esqueci a senha" })).toBeVisible();
  expect(await animacao()).toBe("none");

  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/login");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  expect(await animacao()).toBe("none");
});

test("«Tamanho da tela» a 150% e 175%: a entrada reorganiza sem rolagem lateral nem corte", async ({ page }, info) => {
  test.skip(perfil(info).toque, "zoom da interface conferido no computador, como em tamanho-tela.spec.ts");
  test.setTimeout(TEMPO.fluxo);
  for (const pct of [150, 175]) {
    await page.goto("/login");
    await page.evaluate((p) => localStorage.setItem("nitrous:tamanho-tela", String(p)), pct);
    for (const [largura, altura] of [[1366, 768], [1920, 1080]] as const) {
      await page.setViewportSize({ width: largura, height: altura });
      for (const rota of ["/login", "/cadastro"]) {
        await page.goto(rota);
        await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
        await expect(page.locator("html")).toHaveAttribute("data-zoom", String(pct));
        await assentar(page);
        await semRolagemLateral(page, { repetir: true, mensagem: `${rota} a ${pct}% em ${largura}` });
        await verificaLayout(page, medida(false));
        expect(await sobAsBarras(page), `${rota} a ${pct}% em ${largura}`).toEqual([]);
      }
    }
  }
});
