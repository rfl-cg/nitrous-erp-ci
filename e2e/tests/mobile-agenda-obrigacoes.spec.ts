import { expect, test } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR, somarDias } from "./datas";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Agenda (FIS-03): a camada «Obrigações» aparece na lista de camadas, ligam e desligam (também no toque, pela gaveta de
// filtros) e a escolha vale na API. Sem dados fiscais, as camadas ficam vazias, mas «ok» para o administrador.
// Usa isMobile/largura da janela, nunca o nome do perfil.

const run = Date.now().toString(36);

test("agenda: camada Obrigações ligam e desligam", async ({ browser, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const page = await browser.newPage();
  const largura = page.viewportSize()?.width ?? 1280;
  const toque = isMobile || largura < 1100;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("agenda.obrig", info);
  await cadastrarEmpresa(page, `Agenda Obrig E2E ${largura} ${run}`, email, { nome: "Admin Agenda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const hoje = hojeBR();
  const visao = async (camadas: string) =>
    (await (await page.request.get(`/v1/agenda?de=${hoje}&ate=${somarDias(hoje, 30)}&camadas=${camadas}`, { headers })).json()) as { camadas: { chave: string; estado: string }[] };

  // A API conhece a camada nova e o administrador as vê.
  const v = await visao("obrigacoes");
  for (const chave of ["obrigacoes"]) expect(v.camadas.find((c) => c.chave === chave)?.estado).toBe("ok");

  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await page.getByTestId("agenda-visao-lista").click();
  await expect(page.getByTestId("agenda-lista")).toBeVisible();
  // espera a folha «Camadas» assentar (entra deslizando): sob carga o clique caía onde o checkbox já não estava (mesma causa de mobile-agenda.spec.ts)
  const abrir = async () => { if (toque) { await page.getByTestId("agenda-filtros").click(); await assentar(page); } };
  const fechar = async () => { if (toque) await page.keyboard.press("Escape"); };

  for (const chave of ["obrigacoes"]) {
    await abrir();
    const caixa = page.getByTestId(`agenda-camada-${chave}`);
    await expect(caixa).toBeVisible();
    await expect(caixa).toBeChecked();
    // a gravação é assíncrona (no computador a lista fica aberta, sem folha que feche): espera o PUT voltar antes de ler a API
    const gravou = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/agenda/preferencias"));
    await caixa.setChecked(false);
    await expect(caixa).not.toBeChecked();
    await fechar();
    await gravou;
    const prefs = await (await page.request.get("/v1/agenda/preferencias", { headers })).json();
    expect(prefs.camadas_ocultas).toContain(chave);
    await abrir();
    await page.getByTestId(`agenda-camada-${chave}`).setChecked(true);
    await fechar();
    await expect.poll(async () => (await (await page.request.get("/v1/agenda/preferencias", { headers })).json()).camadas_ocultas).not.toContain(chave);
  }
  // O cartão «Próximas obrigações» existe no catálogo do Painel (só leitura; as datas vêm do calendário do servidor).
  const catalogo = await page.request.get("/v1/painel/catalogo", { headers });
  expect(catalogo.ok()).toBeTruthy();
  expect(JSON.stringify(await catalogo.json())).toContain("obrigacoes_proximas");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.close();
});

// FIS-05: o regime de lucro da loja (Configurações > Fiscal, só no regime normal) decide as datas de IRPJ e CSLL no calendário:
// Presumido só em jan, abr, jul e out; Real todo mês. Troca o seletor, salva, e a obrigação some ou volta na API da agenda.
test("agenda: regime de lucro da loja decide IRPJ e CSLL", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  try {
    const page = await ctx.newPage();
    const largura = page.viewportSize()?.width ?? 1280;
    const email = emailUnico("agenda.lucro", info);
    await cadastrarEmpresa(page, `Agenda Lucro E2E ${largura} ${run}`, email, { nome: "Admin Lucro" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const titulos = async (de: string, ate: string) =>
      ((await (await page.request.get(`/v1/agenda?de=${de}&ate=${ate}&camadas=obrigacoes`, { headers })).json()).itens as { titulo: string }[]).map((i) => i.titulo);

    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    const crt = page.getByLabel("Regime tributário", { exact: true });
    const lucro = page.getByLabel("Lucro presumido ou real", { exact: true });
    await crt.selectOption("1");
    await expect(lucro).toHaveCount(0); // só no regime normal
    await crt.selectOption("3");
    await expect(lucro).toHaveValue("");
    const salvar = async (valor: string) => {
      await lucro.selectOption(valor);
      const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT");
      await page.getByTestId("salvar-config-fiscal").click();
      const r = await resposta;
      expect(r.status(), await r.text()).toBe(200);
      expect(await r.json()).toHaveProperty("regime_lucro", valor);
      await page.reload();
      await expect(page.getByLabel("Lucro presumido ou real", { exact: true })).toHaveValue(valor);
    };

    // Sem informar: IRPJ e CSLL todo mês, como antes (fevereiro de 2027 tem os dois). O calendário lê a config salva da loja
    // (a empresa nova nasce no Simples), então o regime normal sem o lucro informado é salvo antes de conferir.
    {
      const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT");
      await page.getByTestId("salvar-config-fiscal").click();
      const r = await resposta;
      expect(r.status(), await r.text()).toBe(200);
      expect((await r.json()).regime_lucro ?? "").toBe("");
      await page.reload();
      await expect(page.getByLabel("Lucro presumido ou real", { exact: true })).toHaveValue("");
    }
    expect(await titulos("2027-02-01", "2027-02-28")).toEqual(expect.arrayContaining(["IRPJ vence", "CSLL vence"]));
    await salvar("presumido");
    expect(await titulos("2027-02-01", "2027-02-28")).not.toEqual(expect.arrayContaining(["IRPJ vence"]));
    expect(await titulos("2027-02-01", "2027-02-28")).not.toEqual(expect.arrayContaining(["CSLL vence"]));
    expect(await titulos("2027-04-01", "2027-04-30")).toEqual(expect.arrayContaining(["IRPJ vence", "CSLL vence"]));
    await salvar("real");
    expect(await titulos("2027-02-01", "2027-02-28")).toEqual(expect.arrayContaining(["IRPJ vence", "CSLL vence"]));

    await page.reload();
    await semRolagemLateral(page);
    if (isMobile || hasTouch) {
      const box = await page.getByLabel("Lucro presumido ou real", { exact: true }).boundingBox();
      conferirAlturaDeToque(box!.height);
    }
  } finally {
    await ctx.close();
  }
});
