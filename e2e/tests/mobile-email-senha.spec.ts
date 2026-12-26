import { expect, test, type Locator, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { moduloSentry, simularSentry } from "./helpers/sentry";

// EMAIL-63 · campo de e-mail (domínios depois do @, aviso de erro de digitação) e olho da senha, no login e no cadastro.
// Roda no computador e nos cinco perfis de toque, nos temas claro e escuro.

const ENTRADAS = ["/login", "/cadastro"] as const;
const lista = (page: Page) => page.getByRole("listbox", { name: "Domínios sugeridos" });

/** A tela de entrada com a lista ou o aviso abertos: sem rolagem lateral e, no toque, alvos de 44 px nos dois temas. */
async function conferirEntrada(page: Page, toque: boolean, rotulo: string) {
  await emTodasAsLarguras(page, async ({ tema }) => {
    await semRolagemLateral(page, { repetir: true, mensagem: `${rotulo} ${tema}` });
    if (toque) await verificaLayout(page, { formularios: true, navegacao: ".auth .btn, .senha-olho, .email-dica button, .lista-sugestoes button", conteudo: ".auth-card" });
  }, { larguras: [page.viewportSize()!.width], redimensionar: false });
}

for (const rota of ENTRADAS) {
  test(`${rota}: domínios depois do @ por toque, clique e teclado`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    const email = page.getByLabel("E-mail", { exact: true });
    await email.click();
    await email.pressSequentially("maria@");
    await expect(lista(page).getByRole("option")).toHaveCount(9);
    await expect(lista(page).getByRole("option").first()).toHaveText("@gmail.com");

    await email.pressSequentially("ho");
    const opcao = lista(page).getByRole("option");
    await expect(opcao).toHaveText(["@hotmail.com"]);
    if (toque) conferirAlturaDeToque((await opcao.boundingBox())!.height, "opção da lista");
    await conferirEntrada(page, toque, `${rota} com a lista`);
    if (toque) await opcao.tap(); else await opcao.click();
    await expect(email).toHaveValue("maria@hotmail.com");
    await expect(lista(page)).toBeHidden();
    await expect(email, "escolher não tira o foco do campo").toBeFocused();

    // Enter escolhe o destacado e não envia o formulário
    await email.fill("maria@g");
    await expect(lista(page)).toBeVisible();
    await email.press("Enter");
    await expect(email).toHaveValue("maria@gmail.com");
    await expect(page).toHaveURL(new RegExp(`${rota}$`));

    // setas e Tab
    await email.fill("maria@");
    await expect(lista(page)).toBeVisible();
    await email.press("ArrowDown");
    await expect(lista(page).getByRole("option").nth(1)).toHaveAttribute("aria-selected", "true");
    await email.press("Tab");
    await expect(email).toHaveValue("maria@hotmail.com");
    await expect(email).not.toBeFocused();

    // Escape fecha a lista e o que foi digitado fica
    await email.fill("maria@");
    await expect(lista(page)).toBeVisible();
    await email.press("Escape");
    await expect(lista(page)).toBeHidden();
    await expect(email).toHaveValue("maria@");
  });

  test(`${rota}: domínio digitado errado é apontado, e só muda se a pessoa pedir`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    const email = page.getByLabel("E-mail", { exact: true });
    const dica = page.getByTestId("email-dica");

    await email.fill("maria@gmial.com");
    await expect(dica).toContainText("Domínio sugerido: gmail.com");
    await email.press("Tab");
    await expect(email, "sair do campo não troca nada").toHaveValue("maria@gmial.com");
    await conferirEntrada(page, toque, `${rota} com o aviso`);
    await dica.getByRole("button", { name: "Usar gmail.com" }).click();
    await expect(email).toHaveValue("maria@gmail.com");
    await expect(dica).toBeHidden();

    // um domínio que ainda está sendo digitado não é trocado pelo Tab
    await email.fill("maria@gmail.co");
    await expect(lista(page)).toBeVisible();
    await email.press("Tab");
    await expect(email).toHaveValue("maria@gmail.co");

    await email.fill("maria@loja.nitrous.test");
    await expect(dica).toBeHidden();
    await expect(lista(page)).toBeHidden();
  });

  test(`${rota}: o olho mostra e oculta a senha sem tirar o foco nem o cursor`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    // o nome «Senha» continua apontando só para o campo, mesmo com o botão junto
    await expect(page.getByLabel("Senha")).toHaveCount(1);
    const senha = page.getByLabel("Senha", { exact: true });
    const olho = page.locator(".senha-olho");
    await expect(senha).toHaveAttribute("type", "password");
    await expect(senha).toHaveAttribute("autocomplete", rota === "/login" ? "current-password" : "new-password");
    await senha.fill("segredo-de-teste-1");
    await senha.evaluate((el: HTMLInputElement) => el.setSelectionRange(3, 3));

    const mostrar = page.getByRole("button", { name: "Mostrar senha" });
    await expect(mostrar).toHaveAttribute("aria-pressed", "false");
    if (toque) await mostrar.tap(); else await mostrar.click();
    await expect(senha).toHaveAttribute("type", "text");
    await expect(senha).toHaveValue("segredo-de-teste-1");
    await expect(senha).toBeFocused();
    await expect(senha).toHaveAttribute("autocapitalize", "none");
    await expect(senha).toHaveAttribute("spellcheck", "false");
    expect(await senha.evaluate((el: HTMLInputElement) => el.selectionStart), "o cursor fica onde estava").toBe(3);
    await dentroDoCampo(senha, olho, toque);
    await conferirEntrada(page, toque, `${rota} com a senha visível`);

    const ocultar = page.getByRole("button", { name: "Ocultar senha" });
    await expect(ocultar).toHaveAttribute("aria-pressed", "true");
    await ocultar.click();
    await expect(senha).toHaveAttribute("type", "password");
    await expect(senha).toHaveValue("segredo-de-teste-1");
  });
}

/** O botão fica dentro do campo, à direita, e o texto não passa por baixo dele. */
async function dentroDoCampo(campo: Locator, botao: Locator, toque: boolean) {
  const [c, b] = [(await campo.boundingBox())!, (await botao.boundingBox())!];
  expect(Math.abs(b.x + b.width - (c.x + c.width)), "encostado à direita").toBeLessThan(2);
  expect(b.y, "não sai por cima").toBeGreaterThanOrEqual(c.y - 1);
  expect(b.y + b.height, "não sai por baixo").toBeLessThanOrEqual(c.y + c.height + 1);
  expect(await campo.evaluate((el) => parseFloat(getComputedStyle(el).paddingRight)), "recuo do texto").toBeGreaterThanOrEqual(b.width - 1);
  if (toque) {
    conferirAlturaDeToque(b.height, "altura do olho");
    conferirAlturaDeToque(b.width, "largura do olho");
  }
}

test("no login, enviar volta a esconder a senha e o Enter continua entrando", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "olho", empresa: "Loja do Olho", nome: "Dona do Olho" }, info);
  await page.context().clearCookies();
  await page.goto("/login");
  await page.getByLabel("E-mail").fill(email);
  const senha = page.getByLabel("Senha");
  await senha.fill("senha-errada-de-teste");
  await page.getByRole("button", { name: "Mostrar senha" }).click();
  await senha.press("Enter");
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(senha).toHaveAttribute("type", "password");
  await senha.fill(SENHA);
  await senha.press("Enter");
  await expect(page).not.toHaveURL(/login/);
});

test("dentro do ERP o domínio da empresa vem primeiro, e a lista funciona no cadastro", async ({ page, request }, info) => {
  const { email: dono } = await empresaPorApi(request, { prefixo: "dominio", empresa: "Loja do Domínio", nome: "Dona do Domínio" }, info);
  await entrar(page, dono, { aguardarSaida: true });
  await page.goto("/cadastros/clientes/novo?completo=1");
  const email = page.getByLabel("E-mail", { exact: true }).first();
  await email.fill("cliente@");
  await expect(lista(page).getByRole("option").first()).toHaveText("@nitrous.test");
  await email.press("Enter");
  await expect(email).toHaveValue("cliente@nitrous.test");
  await expect(lista(page)).toBeHidden();
  await semRolagemLateral(page, { repetir: true });
});

test("o replay de erro não leva a senha mostrada na tela", async ({ page, baseURL }) => {
  await simularSentry(page, baseURL!, 1);
  const sdk = page.waitForResponse((res) => moduloSentry.test(new URL(res.url()).pathname));
  await page.goto("/login");
  await sdk;
  const replay = page.waitForRequest((req) => new URL(req.url()).pathname === "/api/4/envelope/" && !!req.postData()?.includes('"type":"replay_recording"'));
  const senha = page.getByLabel("Senha");
  await senha.fill("segredo-do-replay-1");
  await page.getByRole("button", { name: "Mostrar senha" }).click();
  await expect(senha).toHaveAttribute("type", "text");
  await senha.pressSequentially("-visivel");
  // Repete até o SDK instalar os listeners globais após o download.
  await page.evaluate(() => {
    let tentativas = 0;
    const timer = setInterval(() => {
      if (++tentativas >= 10) clearInterval(timer);
      throw new TypeError("erro de teste com a senha à vista");
    }, 100);
  });
  expect((await replay).postData()).not.toMatch(/segredo-do-replay|-visivel/);
});
