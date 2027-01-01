// api:ok TEST-56: o spec testa o esqueci-a-senha e o cadastro por token usa o e-mail da caixa do Mailpit do teste (destinatarioUnico)
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { destinatarioUnico, emailsPara, esperarSemEmail, textoDoEmail } from "./helpers/mailpit";
import { segurarPedacos } from "./helpers/pedacos";
import { SENHA } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// S-05: "esqueci a senha" de ponta a ponta (a API manda o e-mail ao Mailpit; o spec lê o link por lá).

const NOVA = "senha-nova-e2e-456";
// as chamadas à API usam o contexto `request` (sem os cookies do navegador), senão o cadastro já abriria a sessão no navegador.
// Sem E2E_API_URL, o caminho relativo passa pelo proxy da web, como nos outros specs

/** Espera o e-mail do destinatário no Mailpit e devolve o caminho do link (sem o endereço do app, que varia por pilha). */
async function linkDoEmail(request: APIRequestContext, para: string, n = 1): Promise<string> {
  let corpo = "";
  await expect
    .poll(
      async () => {
        const todas = await emailsPara(request, para);
        const msgs = todas.filter((m) => m.Subject === "Redefinir a senha do Nitrous ERP");
        if (msgs.length < n) return 0;
        corpo = await textoDoEmail(request, msgs[n - 1].ID);
        return msgs.length;
      },
      { timeout: 20_000 },
    )
    .toBeGreaterThanOrEqual(n);
  const m = /(\/redefinir-senha\?token=[\w-]+)/.exec(corpo);
  expect(m, corpo).not.toBeNull();
  return m![1];
}

async function cadastrar(request: APIRequestContext, mail: string) {
  const r = await cadastrarConfirmado(request, base + "/v1/auth/cadastro?modo=token", { data: { empresa: "Esqueci E2E", nome: "Operador Esqueci", email: mail, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
}

test("esqueci a senha: pede o link, redefine, o link vale uma vez e as sessões caem", async ({ browser, request }) => {
  const page = await browser.newPage();
  try {
    const mail = destinatarioUnico("esqueci");
    await cadastrar(request, mail);
    // uma sessão (modo token) que precisa cair depois
    const sessao = await request.post(base + "/v1/auth/login?modo=token", { data: { email: mail, senha: SENHA } });
    expect(sessao.ok()).toBeTruthy();
    const refreshToken = (await sessao.json()).refresh_token as string;

    await page.goto("/login");
    await page.getByRole("link", { name: "Esqueci a senha" }).click();
    await expect(page).toHaveURL(/\/esqueci-senha$/);
    await page.getByLabel("E-mail").fill(mail);
    await page.getByRole("button", { name: "Enviar link" }).click();
    await expect(page.getByRole("status")).toContainText("Se o e-mail estiver cadastrado, enviamos um link");

    const link = await linkDoEmail(request, mail);
    await page.goto(link);
    await expect(page.getByRole("heading", { name: "Nova senha" })).toBeVisible();
    await expect(page).toHaveURL(/\/redefinir-senha$/); // o token sai da barra de endereço

    await page.getByLabel("Nova senha").fill("curta");
    await page.getByLabel("Confirme a senha").fill("curta");
    await page.getByRole("button", { name: "Redefinir senha" }).click();
    await expect(page.getByText("Use pelo menos 8 caracteres.")).toBeVisible();
    await page.getByLabel("Nova senha").fill(NOVA);
    await page.getByLabel("Confirme a senha").fill(NOVA + "x");
    await page.getByRole("button", { name: "Redefinir senha" }).click();
    await expect(page.getByText("As senhas não conferem.")).toBeVisible();
    await page.getByLabel("Confirme a senha").fill(NOVA);
    await page.getByRole("button", { name: "Redefinir senha" }).click();
    await expect(page.getByRole("heading", { name: "Senha redefinida" })).toBeVisible();

    // as sessões antigas caíram
    const refresh = await request.post(base + "/v1/auth/refresh?modo=token", { data: { refresh_token: refreshToken } });
    expect(refresh.status()).toBe(401);

    // a senha antiga não entra mais; a nova entra
    await page.getByRole("link", { name: "Entrar" }).click();
    await page.getByLabel("E-mail").fill(mail);
    await page.getByLabel("Senha", { exact: true }).fill(SENHA);
    await page.getByRole("button", { name: "Entrar", exact: true }).click();
    await expect(page.getByRole("alert")).toContainText("E-mail ou senha incorretos.");
    await page.getByLabel("Senha", { exact: true }).fill(NOVA);
    await page.getByRole("button", { name: "Entrar", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Operador");

    // o mesmo link não vale outra vez
    await page.goto(link);
    await page.getByLabel("Nova senha").fill("outra-senha-789");
    await page.getByLabel("Confirme a senha").fill("outra-senha-789");
    await page.getByRole("button", { name: "Redefinir senha" }).click();
    await expect(page.getByRole("alert")).toContainText("expirou ou já foi usado");
    await expect(page.getByRole("link", { name: "Solicitar novo link" })).toBeVisible();
  } finally {
    await page.close();
  }
});

test("esqueci a senha: e-mail sem cadastro recebe a mesma resposta e nenhum e-mail", async ({ browser, request }) => {
  const page = await browser.newPage();
  try {
    const fantasma = destinatarioUnico("fantasma");
    await page.goto("/esqueci-senha");
    await page.getByLabel("E-mail").fill(fantasma);
    await page.getByRole("button", { name: "Enviar link" }).click();
    await expect(page.getByRole("status")).toContainText("Se o e-mail estiver cadastrado, enviamos um link");
    // o pedido de um e-mail real logo depois prova que o envio já rodou; o fantasma segue sem mensagem
    const real = destinatarioUnico("real");
    await cadastrar(request, real);
    await page.goto("/esqueci-senha");
    await page.getByLabel("E-mail").fill(real);
    await page.getByRole("button", { name: "Enviar link" }).click();
    await linkDoEmail(request, real);
    await esperarSemEmail(request, fantasma);
  } finally {
    await page.close();
  }
});

// A tela nova já vem com a entrada. Se dependesse de um pedaço baixado no clique, o endereço mudaria com o formulário de «Entrar» ainda
// na tela e o e-mail digitado ali se perderia (foi o que derrubou o primeiro teste deste arquivo na CI do lote 35).
test("esqueci a senha: a tela abre no clique, sem baixar mais nada, e o e-mail digitado fica", async ({ browser }) => {
  const page = await browser.newPage();
  try {
    await page.goto("/login");
    const link = page.getByRole("link", { name: "Esqueci a senha" });
    await expect(link).toBeVisible();
    await segurarPedacos(page, "RecuperarSenha"); // nunca solta: a tela tem de vir sem este pedido
    await link.click();
    await expect(page.getByRole("heading", { name: "Esqueci a senha" })).toBeVisible();
    const mail = destinatarioUnico("esqueci-clique");
    await page.getByLabel("E-mail").fill(mail);
    await expect(page.getByLabel("E-mail")).toHaveValue(mail);
  } finally {
    await page.close();
  }
});

test("redefinir a senha sem token ou com token inválido mostra o link inválido", async ({ browser, request }) => {
  const page = await browser.newPage();
  try {
    await page.goto("/redefinir-senha");
    await expect(page.getByRole("heading", { name: "Link inválido" })).toBeVisible();
    await page.goto("/redefinir-senha?token=token-que-nao-existe");
    await page.getByLabel("Nova senha").fill(NOVA);
    await page.getByLabel("Confirme a senha").fill(NOVA);
    await page.getByRole("button", { name: "Redefinir senha" }).click();
    await expect(page.getByRole("alert")).toContainText("expirou ou já foi usado");
  } finally {
    await page.close();
  }
});
