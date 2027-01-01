// api:ok TEST-56: o cadastro por token usa o e-mail fixo por perfil (dono.<perfil>), que o arquivo da rodada guarda
import { expect, test } from "@playwright/test";
import { cadastrar, conferirLayout, criarDono, entrarNoConsole, irPara, descartarPreenchido } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// SAAS-03: o cartão «Bloqueio de serviços» no console. A chave é do sistema inteiro e a pilha é compartilhada: este spec NUNCA a ativa
// (a ativação, com o código certo, é provada nos testes Go).
const run = Date.now().toString(36);

test("bloqueio de serviços: prévia com isentas e ativação recusada sem o código certo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const empresa = `Bloqueio Console ${info.project.name} ${run}`;
  await cadastrar(request, empresa, `bloqueio.console.${info.project.name}.${run}@nitrous.test`);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Planos$/);

  const cartao = page.getByTestId("bloqueio-servicos");
  await expect(cartao.getByText("Desativado", { exact: true })).toBeVisible();
  await expect(cartao.getByText("Nenhuma empresa é afetada.")).toBeVisible();
  await expect(cartao.getByRole("heading", { name: /^Empresas que serão afetadas na ativação \(\d/ })).toBeVisible();
  // empresa nova está no teste: isenta, com o motivo
  await expect(cartao.getByTestId("bloqueio-isentas").locator("li").filter({ hasText: empresa })).toContainText("Em período de teste");
  await expect(cartao.getByRole("heading", { name: "Usos de serviços fora do plano nos últimos 30 dias" })).toBeVisible();
  await conferirLayout(page, info, "bloqueio-cartao");
  await page.screenshot({ path: info.outputPath("bloqueio-cartao.png"), fullPage: true });

  await cartao.getByRole("button", { name: "Ativar", exact: true }).click();
  const janela = page.getByRole("dialog", { name: "Ativar o bloqueio de serviços" });
  const ativar = janela.getByRole("button", { name: "Ativar bloqueio" });
  await expect(ativar).toBeDisabled();
  await janela.getByRole("checkbox", { name: "A lista de empresas afetadas foi conferida" }).check();
  await expect(ativar).toBeDisabled(); // sem o código não envia
  await janela.getByLabel(/^Motivo/).fill("conferência da tela, sem ativar");
  await janela.getByLabel("Código do aplicativo autenticador").fill("000000");
  await janela.getByLabel("Código do aplicativo autenticador").press("Enter"); // Enter no código não envia
  await expect(janela.getByRole("alert")).toHaveCount(0);
  const resposta = page.waitForResponse((r) => r.url().endsWith("/v1/plataforma/liberacoes/bloqueio/ativar"));
  await ativar.click();
  expect((await resposta).ok()).toBe(false);
  // o código errado volta como erro do próprio campo
  await expect(janela.getByLabel("Código do aplicativo autenticador")).toHaveAttribute("aria-invalid", "true");
  await expect(janela.getByText(/^Código incorreto/)).toBeVisible();
  await conferirLayout(page, info, "bloqueio-ativar");
  await page.screenshot({ path: info.outputPath("bloqueio-ativar.png") });
  await janela.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(janela);
  await expect(janela).toBeHidden();
  await expect(cartao.getByText("Desativado", { exact: true })).toBeVisible();
});
