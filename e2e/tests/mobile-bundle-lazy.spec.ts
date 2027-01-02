import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// BND-01: a casca (paleta, sino, opções do dock) saiu do JS inicial e carrega em pedaços. A paleta, o sino e as opções do dock
// continuam abrindo na hora, em todos os perfis (opções do dock só onde há dock: no toque a navegação é a gaveta).

test("paleta, sino e opções do dock abrem depois da casca em pedaços", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Casca em pedaços", emailUnico("casca", info), { nome: "Admin Casca" });
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  const toque = !!info.project.use.isMobile || (info.project.use.viewport?.width ?? 1920) < 1180;

  // paleta: pelo botão (toque) ou por Ctrl+K (computador); fecha com Esc
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  if (toque) await page.getByTestId("busca-global").click();
  else await page.keyboard.press("Control+k");
  await expect(paleta).toBeVisible({ timeout: 2_000 });
  await expect(paleta.getByLabel("Busca global")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(paleta).toBeHidden();

  // sino
  const sino = page.getByTestId("sino");
  await sino.click();
  await expect(sino).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByTestId("sino-painel")).toBeVisible();
  await page.keyboard.press("Escape");

  // opções do dock (só no computador)
  if (!toque) {
    await page.getByTestId("dock-opcoes").click();
    await expect(page.locator(".dock-cfg")).toBeVisible();
  }
});

// Chunk da casca que sumiu (deploy com a aba aberta): uma recarga automática e a tela abre.
test("chunk da casca que falha na primeira vez recarrega sozinho uma vez", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  let falhou = 0;
  await page.route(/\/assets\/Shell-[^/]+\.js/, (rota) => {
    if (falhou++ === 0) return rota.abort();
    return rota.continue();
  });
  await cadastrarEmpresa(page, "Casca chunk", emailUnico("chunk", info), { nome: "Admin Chunk" });
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible({ timeout: 20_000 });
  expect(falhou).toBeGreaterThanOrEqual(2);
});

// BND-03: os carregadores das telas da casca vêm num pedaço próprio (`telas-app`), baixado junto com a casca; se ele sumir, vale a mesma recarga.
test("pedaço das telas que falha na primeira vez recarrega sozinho uma vez", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  let falhou = 0;
  await page.route(/\/assets\/telas-app-[\w-]+\.js/, (rota) => {
    if (falhou++ === 0) return rota.abort();
    return rota.continue();
  });
  await cadastrarEmpresa(page, "Telas chunk", emailUnico("telaschunk", info), { nome: "Admin Telas" });
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible({ timeout: 20_000 });
  expect(falhou).toBeGreaterThanOrEqual(2);
});
