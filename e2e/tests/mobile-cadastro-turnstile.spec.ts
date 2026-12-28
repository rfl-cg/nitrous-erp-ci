import { expect, test } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { verificaLayout } from "./helpers/layout";

// EMP-01 — Turnstile no cadastro: o desafio só aparece quando /auth/opcoes informa a chave pública. A Cloudflare nunca é
// chamada: o script e a resposta de /auth/opcoes são simulados. Sem chave, o cadastro de sempre (coberto pelos outros testes).

const scriptFalso = `window.turnstile = {
  render(el, o) { el.setAttribute("data-sitekey", o.sitekey); el.innerHTML = '<div style="width:300px;height:65px"></div>'; setTimeout(() => o.callback("token-e2e"), 50); return "w1"; },
  reset() {}, remove() {},
};`;

test("com chave do Turnstile: o botão espera o desafio e o token vai no cadastro", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, turnstile_site_key: "chave-e2e" } }));
  await page.route("https://challenges.cloudflare.com/**", (r) => r.fulfill({ contentType: "application/javascript", body: scriptFalso }));
  let corpo: Record<string, unknown> = {};
  await page.route("**/v1/auth/cadastro**", (r) => {
    corpo = r.request().postDataJSON();
    return r.fulfill(respostaProblema(422, "Invalid", { detail: "Teste", errors: [{ location: "body.email", message: "Já usado." }] }));
  });
  await page.goto("/cadastro");
  await expect(page.getByTestId("turnstile")).toHaveAttribute("data-sitekey", "chave-e2e");
  await verificaLayout(page); // o widget da Cloudflare tem 300 px de largura fixa: tem de caber também em 360 px
  await page.getByLabel("Nome da empresa").fill("Empresa Turnstile");
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill("turnstile@nitrous.test");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect.poll(() => corpo.turnstile_token).toBe("token-e2e");
});

test("script da Cloudflare bloqueado: a tela explica e «Tentar de novo» traz o desafio", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, turnstile_site_key: "chave-e2e" } }));
  let bloqueado = true;
  await page.route("https://challenges.cloudflare.com/**", (r) => (bloqueado ? r.abort() : r.fulfill({ contentType: "application/javascript", body: scriptFalso })));
  await page.goto("/cadastro");
  const aviso = page.getByTestId("turnstile-falhou");
  await expect(aviso).toContainText("verificação de segurança");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeDisabled();
  await verificaLayout(page);
  bloqueado = false;
  await aviso.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByTestId("turnstile")).toHaveAttribute("data-sitekey", "chave-e2e");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeEnabled();
});

test("sem chave: nenhum desafio na tela e nenhum script da Cloudflare", async ({ page }) => {
  let pediuScript = false;
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true } }));
  await page.route("https://challenges.cloudflare.com/**", (r) => {
    pediuScript = true;
    return r.abort();
  });
  await page.goto("/cadastro");
  await expect(page.getByLabel("Nome da empresa")).toBeVisible();
  await expect(page.getByTestId("turnstile")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeEnabled();
  expect(pediuScript).toBe(false);
});
