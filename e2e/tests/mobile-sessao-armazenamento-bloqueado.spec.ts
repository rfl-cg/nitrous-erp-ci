import { expect, test, type Page } from "@playwright/test";
import { cadastrarConfirmado, confirmarCadastroNaTela } from "./helpers/confirmacao-email";
import { entrar, SENHA } from "./helpers/empresa";
import { destinatarioUnico } from "./helpers/mailpit";

// ROB-52: com o `sessionStorage` bloqueado (aba privada, política da empresa), entrar e confirmar o e-mail
// seguem sem a tela de erro (a compra XML tem o próprio spec: mobile-compra-xml-armazenamento-bloqueado, DUP-84). Vale em qualquer largura (sem depender do nome do perfil).

const ERRO = "Esta tela encontrou um erro";

/** Só o `sessionStorage` quebra: o acesso à propriedade lança, como no Chrome com «bloquear dados de sites». */
async function bloquearSessionStorage(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(window, "sessionStorage", { configurable: true, get() { throw new DOMException("bloqueado", "SecurityError"); } });
  });
}

test("entrar com o sessionStorage bloqueado termina o login e vai para o início", async ({ page, request }) => {
  const email = destinatarioUnico("rob52-login");
  const r = await cadastrarConfirmado(request, "/v1/auth/cadastro", { data: { email, empresa: "Sessão Bloq", nome: "Admin Sessão Bloq", senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await bloquearSessionStorage(page);
  await entrar(page, email, { aguardarSaida: true });
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  await expect(page.getByText(ERRO)).toHaveCount(0);
});

test("cadastrar e confirmar o e-mail com o sessionStorage bloqueado não derruba a tela", async ({ page }) => {
  await bloquearSessionStorage(page);
  const email = destinatarioUnico("rob52-confirmar");
  // cadastro:ok testa o próprio cadastro com o sessionStorage bloqueado (confirmação só em memória)
  await page.goto("/cadastro");
  await page.getByLabel("Nome da empresa").fill("Confirmar Bloq");
  await page.getByLabel("Seu nome").fill("Admin Confirmar Bloq");
  await page.getByLabel("E-mail", { exact: true }).fill(email);
  await page.getByLabel(/^Senha/).fill(SENHA);
  await page.getByRole("button", { name: "Criar conta", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Confirme seu e-mail" })).toBeVisible();
  await expect(page.getByText(ERRO)).toHaveCount(0);
  await confirmarCadastroNaTela(page, email); // o código certo leva à configuração, com a confirmação só em memória
  await expect(page.getByText(ERRO)).toHaveCount(0);
});
