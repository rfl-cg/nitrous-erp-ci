import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// I-21: aba «Conectar pela API» da migração do GestãoClick. Os tokens são fictícios e a pilha de E2E aponta o GestãoClick para
// uma porta fechada (scripts/ci-local.sh): o teste da conexão falha na hora, sem falar com o GestãoClick de verdade.
// Roda no desktop e nos perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

test("guarda os tokens sem nunca mostrá-los de volta e mostra o resultado do teste da conexão", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = emailUnico("i21", testInfo);
  await cadastrarEmpresa(page, "Empresa I21", email, { nome: "Admin I21" });

  await page.goto("/configuracoes/migracao-gestaoclick");
  await expect(page.getByRole("heading", { name: "Migrar do GestãoClick", level: 1 })).toBeVisible();
  // a aba de planilhas continua sendo a primeira, como sempre
  await expect(page.getByRole("tab", { name: "Planilhas" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("heading", { name: "O que você vai trazer agora?" })).toBeVisible();

  await page.getByRole("tab", { name: "Conectar pela API" }).click();
  await expect(page).toHaveURL(/aba=api/);
  await expect(page.getByRole("heading", { name: "Tokens da API" })).toBeVisible();
  await expect(page.getByText("Meus aplicativos")).toBeVisible();
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  const access = `acesso-e2e-${Date.now()}-AbCd`;
  const secret = `segredo-e2e-${Date.now()}-XyZ9`;
  const salvar = page.getByTestId("gc-salvar-tokens");
  await expect(salvar).toBeDisabled();
  await page.getByTestId("gc-access").fill(access);
  await page.getByTestId("gc-secret").fill(secret);
  await expect(page.getByTestId("gc-access")).toHaveAttribute("type", "password");
  await salvar.click();

  // guardado: o formulário some, só o final do access-token aparece, e o teste da conexão diz que falhou
  await expect(page.getByTestId("gc-status-conexao")).toHaveText("Falha na conexão", { timeout: 30_000 });
  await expect(page.getByText("(final …AbCd)")).toBeVisible();
  await expect(page.getByText("O GestãoClick não respondeu")).toBeVisible();
  await expect(page.getByTestId("gc-access")).toHaveCount(0);
  const html = await page.content();
  expect(html).not.toContain(access);
  expect(html).not.toContain(secret);
  // sem teste bem-sucedido, nada de prévia nem de migrar
  await expect(page.getByTestId("gc-previa")).toHaveCount(0);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  // a API também nunca devolve os tokens
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const r = await page.request.get("/v1/migracao-gestaoclick/api/conexao", { headers: h });
  expect(r.ok()).toBeTruthy();
  const corpo = await r.text();
  expect(corpo).not.toContain(access);
  expect(corpo).not.toContain(secret);
  expect(JSON.parse(corpo).final_access).toBe("AbCd");

  // ao recarregar, a aba da API continua aberta e os tokens seguem só como «final …»
  await page.reload();
  await expect(page.getByRole("tab", { name: "Conectar pela API" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("(final …AbCd)")).toBeVisible();

  // voltar para as planilhas mostra o assistente de sempre
  await page.getByRole("tab", { name: "Planilhas" }).click();
  await expect(page.getByRole("heading", { name: "O que você vai trazer agora?" })).toBeVisible();
  await context.close();
});
