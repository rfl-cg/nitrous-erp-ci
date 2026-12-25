import { expect, test } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR, somarDias } from "./datas";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Agenda (AG-09b): as camadas «Fiscal» e «Marketing» aparecem na lista de camadas, ligam e desligam (também no toque, pela gaveta de
// filtros) e a escolha vale na API. Sem dados fiscais, as camadas ficam vazias, mas «ok» para o administrador.
// Usa isMobile/largura da janela, nunca o nome do perfil.

const run = Date.now().toString(36);

test("agenda: camadas Fiscal e Marketing ligam e desligam", async ({ browser, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const page = await browser.newPage();
  const largura = page.viewportSize()?.width ?? 1280;
  const toque = isMobile || largura < 1100;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("agenda.fiscal", info);
  await cadastrarEmpresa(page, `Agenda Fiscal E2E ${largura} ${run}`, email, { nome: "Admin Agenda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const hoje = hojeBR();
  const visao = async (camadas: string) =>
    (await (await page.request.get(`/v1/agenda?de=${hoje}&ate=${somarDias(hoje, 30)}&camadas=${camadas}`, { headers })).json()) as { camadas: { chave: string; estado: string }[] };

  // A API conhece as camadas novas e o administrador as vê.
  const v = await visao("fiscal,marketing");
  for (const chave of ["fiscal", "marketing"]) expect(v.camadas.find((c) => c.chave === chave)?.estado).toBe("ok");

  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await page.getByTestId("agenda-visao-lista").click();
  await expect(page.getByTestId("agenda-lista")).toBeVisible();
  // espera a folha «Camadas» assentar (entra deslizando): sob carga o clique caía onde o checkbox já não estava (mesma causa de mobile-agenda.spec.ts)
  const abrir = async () => { if (toque) { await page.getByTestId("agenda-filtros").click(); await assentar(page); } };
  const fechar = async () => { if (toque) await page.keyboard.press("Escape"); };

  for (const chave of ["fiscal", "marketing"]) {
    await abrir();
    const caixa = page.getByTestId(`agenda-camada-${chave}`);
    await expect(caixa).toBeVisible();
    await expect(caixa).toBeChecked();
    await caixa.setChecked(false);
    await expect(caixa).not.toBeChecked();
    await fechar();
    // a escolha é gravada depois do clique: a API é consultada até responder com ela
    const ocultas = async () => (await (await page.request.get("/v1/agenda/preferencias", { headers })).json()).camadas_ocultas;
    await expect.poll(ocultas).toContain(chave);
    await abrir();
    await page.getByTestId(`agenda-camada-${chave}`).setChecked(true);
    await fechar();
    await expect.poll(ocultas).not.toContain(chave);
  }
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.close();
});
