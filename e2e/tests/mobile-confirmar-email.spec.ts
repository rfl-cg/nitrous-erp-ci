// api:ok TEST-56: o spec testa o próprio cadastro por token e a confirmação do e-mail (a conta nasce sem e-mail confirmado)
import { expect, test } from "@playwright/test";
import { provarPergunta } from "./helpers/acesso";
import { cadastrarConfirmado, codigoNoMailpit } from "./helpers/confirmacao-email";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { semRolagemLateral, aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { SENHA, entrar } from "./helpers/empresa";


for (const tema of ["light", "dark"] as const) {
  test(`cadastro aguarda código e abre os primeiros passos no tema ${tema}`, async ({ browser, isMobile, hasTouch, viewport }) => {
    const page = await browser.newPage({ isMobile, hasTouch, viewport });
    try {
      if (!hasTouch) await page.setViewportSize({ width: 1920, height: 1080 });
      await page.addInitScript((valor) => {
        // roteiro:tema:ok aplica o tema ANTES da página carregar (addInitScript no DOMContentLoaded); o aplicarTema só vale com a página já aberta
        document.addEventListener("DOMContentLoaded", () => { document.documentElement.dataset.theme = valor; });
      }, tema);
      const email = destinatarioUnico("e11-codigo");
      // cadastro:ok testa a tela de confirmação do e-mail (código, reenvio, tema): para no código, não completa o cadastro
      await page.goto("/cadastro");
      await page.getByLabel("Nome da empresa").fill("Loja E-11");
      await page.getByLabel("Seu nome").fill("Pessoa E-11");
      await page.getByLabel("E-mail", { exact: true }).fill(email);
      await page.getByLabel(/^Senha/).fill(SENHA);
      await page.getByRole("button", { name: "Criar conta" }).click();
      await expect(page.getByRole("heading", { name: "Confirme seu e-mail" })).toBeVisible();
      const codigo = page.getByLabel("Código de 6 dígitos");
      await expect(codigo).toHaveAttribute("autocomplete", "one-time-code");
      await expect(codigo).toHaveAttribute("inputmode", "numeric");
      await expect(page.getByRole("button", { name: /Reenviar em/ })).toBeDisabled();
      const conferirTela = async () => {
        await expect(page.locator(".confirmacao-casas > span")).toHaveCount(6);
        await semRolagemLateral(page, { referencia: "dispositivo" });
        await expect(page.locator("html")).toHaveAttribute("data-theme", tema);
      };
      await conferirTela();
      if (!hasTouch) {
        await page.setViewportSize({ width: 1366, height: 768 });
        await conferirTela();
      }
      await page.goto("/");
      await expect(page).toHaveURL(/\/confirmar-email$/);
      await codigo.fill(await codigoNoMailpit(page.request, email));
      // o código certo leva direto à tela «Olá» da configuração, sem passar pelo Painel
      await expect(page.getByTestId("cfg-continuar")).toBeVisible({ timeout: 30_000 });
      await expect(page).toHaveURL(/\/configurar/);
    } finally {
      await page.close();
    }
  });
}

test("o botão do e-mail aguarda um POST e só funciona uma vez", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    const email = destinatarioUnico("e11-link");
    const cadastro = await page.request.post("/v1/auth/cadastro?modo=token", {
      data: { empresa: "Link E-11", nome: "Pessoa E-11", email, senha: SENHA },
    });
    expect(cadastro.ok()).toBeTruthy();
    const tk = await cadastro.json();
    const headers = { Authorization: `Bearer ${tk.access_token}` };
    await codigoNoMailpit(page.request, email);
    const [msg] = await emailsPara(page.request, email);
    const corpo = await textoDoEmail(page.request, msg.ID);
    const link = corpo.match(/\/confirmar-email\?token=[\w.-]+/)?.[0];
    expect(link).toBeTruthy();
    await page.goto(link!);
    await expect(page.getByRole("button", { name: "Confirmar e-mail", exact: true })).toBeVisible();
    await expect(page).toHaveURL(/\/confirmar-email$/);
    const antes = await page.request.get("/v1/auth/me", { headers });
    expect(antes.status()).toBe(403);
    expect((await antes.json()).type).toBe("/problemas/email-nao-confirmado");
    await page.getByRole("button", { name: "Confirmar e-mail", exact: true }).click();
    await expect(page.getByRole("heading", { name: "E-mail confirmado" })).toBeVisible();
    await page.goto(link!);
    await page.getByRole("button", { name: "Confirmar e-mail", exact: true }).click();
    await expect(page.getByRole("alert")).toContainText("expirou ou já foi usado");
  } finally {
    await page.close();
  }
});

test("a ficha aguarda o funcionário confirmar o novo endereço", async ({ browser, isMobile, hasTouch, viewport }) => {
  const admin = await browser.newPage({ isMobile, hasTouch, viewport });
  const pessoa = await browser.newPage({ isMobile, hasTouch, viewport });
  try {
    const emailAdmin = destinatarioUnico("e11-admin");
    const empresa = await cadastrarConfirmado(admin.request, "/v1/auth/cadastro", {
      data: { empresa: "Equipe E-11", nome: "Admin E-11", email: emailAdmin, senha: SENHA },
    });
    expect(empresa.ok()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await empresa.json()).access_token}` };
    const me = await (await admin.request.get("/v1/auth/me", { headers })).json();
    const grupos = await (await admin.request.get("/v1/grupos-acesso", { headers })).json();
    const antigo = destinatarioUnico("e11-funcionario");
    const novo = destinatarioUnico("e11-novo");
    const criada = await admin.request.post("/v1/funcionarios", { headers, data: {
      nome: "Pessoa da Equipe", email: antigo, lojas: [me.loja_atual.id],
      acesso: { permitir: true, grupo_id: grupos.find((g: { nome: string }) => g.nome === "Vendedor").id, senha: SENHA },
    } });
    expect(criada.ok(), await criada.text()).toBeTruthy();
    const ficha = `/cadastros/funcionarios/${(await criada.json()).id}`;
    await admin.goto(ficha);
    const email = admin.getByTestId("func-email");
    await expect(email).toHaveValue(antigo);
    await email.fill(novo);
    // no celular, alterar o e-mail de acesso de outra pessoa pergunta antes; «Cancelar» não grava
    await provarPergunta(admin, () => admin.getByTestId("salvar").click(), "Alterar acesso",
      async () => (await admin.request.get(`/v1${ficha.replace("/cadastros", "")}`, { headers })).json(), novo);
    const pendente = admin.getByRole("status").filter({ hasText: "Aguardando confirmação do novo e-mail" });
    await expect(pendente).toContainText(novo);
    await expect(pendente.getByRole("button", { name: "Reenviar código" })).toBeVisible();
    await expect(pendente.getByRole("button", { name: "Cancelar alteração" })).toBeVisible();
    const larguras = hasTouch ? [admin.viewportSize()!.width] : [1920, 1366];
    await emTodasAsLarguras(admin, async ({ width: largura }) => {
      const caixa = await pendente.boundingBox();
      expect(caixa && caixa.x >= 0 && caixa.x + caixa.width <= largura).toBeTruthy();
    }, { larguras, altura: "atual" });

    await entrar(pessoa, antigo, { exato: true });
    await expect(pessoa.getByRole("heading", { name: "Confirme seu novo e-mail" })).toBeVisible();
    await pessoa.getByLabel("Código de 6 dígitos").fill(await codigoNoMailpit(pessoa.request, novo));
    await expect(pessoa.getByRole("heading", { name: "Novo e-mail confirmado" })).toBeVisible();
    await pessoa.getByRole("button", { name: "Continuar", exact: true }).click();
    const largura = pessoa.viewportSize()!.width;
    const abreModoVendedor = largura < 768 || ((isMobile || hasTouch) && largura <= 1366);
    await expect(pessoa).toHaveURL(abreModoVendedor ? /\/campo\/?$/ : /\/$/);
    await admin.reload();
    await expect(email).toHaveValue(novo);
    await expect(pendente).toHaveCount(0);

    const equipe = await (await admin.request.get("/v1/funcionarios", { headers })).json();
    const propria = equipe.items.find((f: { nome: string }) => f.nome === "Admin E-11");
    await admin.goto(`/cadastros/funcionarios/${propria.id}`);
    const iniciarTroca = async (destino: string) => {
      await email.fill(destino);
      await admin.getByTestId("salvar").click();
      const senhaDialog = admin.getByRole("dialog", { name: "Confirme sua senha" });
      await senhaDialog.getByLabel("Senha atual").fill(SENHA);
      await senhaDialog.getByRole("button", { name: "Enviar código" }).click();
    };
    const cancelarEmail = destinatarioUnico("e11-cancelar");
    await iniciarTroca(cancelarEmail);
    await codigoNoMailpit(admin.request, cancelarEmail);
    const [aviso] = await emailsPara(admin.request, emailAdmin);
    const texto = await textoDoEmail(admin.request, aviso.ID);
    const cancelamento = texto.match(/\/cancelar-troca-email\?token=[\w.-]+/)?.[0];
    expect(cancelamento).toBeTruthy();
    await pessoa.goto(cancelamento!);
    await expect(pessoa).toHaveURL(/\/cancelar-troca-email$/);
    await pessoa.getByRole("button", { name: "Cancelar alteração", exact: true }).click();
    await expect(pessoa.getByRole("heading", { name: "Alteração de e-mail cancelada" })).toBeVisible();
    await admin.reload();
    await expect(email).toHaveValue(emailAdmin);

    const proprioEmail = destinatarioUnico("e11-proprio");
    await iniciarTroca(proprioEmail);
    const janela = admin.getByRole("dialog", { name: "Confirme seu novo e-mail" });
    await expect(janela).toBeVisible();
    await janela.getByLabel("Código de 6 dígitos").fill(await codigoNoMailpit(admin.request, proprioEmail));
    const confirmado = admin.getByRole("dialog", { name: "Novo e-mail confirmado" });
    await confirmado.getByRole("button", { name: "Continuar", exact: true }).click();
    await expect(email).toHaveValue(proprioEmail);
  } finally {
    await Promise.all([admin.close(), pessoa.close()]);
  }
});
