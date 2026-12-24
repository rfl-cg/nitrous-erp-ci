import { test, expect } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

for (const tema of ["light", "dark"] as const) {
  test(`R-08: compras na tela única (${tema})`, async ({ browser }, testInfo) => {
    test.setTimeout(TEMPO.fluxoLongo);
    const page = await browser.newPage({ colorScheme: tema });
    await page.addInitScript((theme) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme })), tema);
    const run = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    await cadastrarEmpresa(page, `Compras ${run}`, `compras.${run}@nitrous.test`, { nome: "Administrador", titulo: "Administrador", tempoTitulo: 60_000 });
    const login = await page.request.post("/v1/auth/login", { data: { email: `compras.${run}@nitrous.test`, senha: SENHA } });
    expect(login.ok()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    for (const [id, titulo] of [["compras", "Compras"], ["produtos-comprados", "Produtos comprados"], ["servicos-contratados", "Serviços contratados"]]) {
      await page.goto(`/relatorios/estoque/${id}`);
      await expect(page.getByRole("heading", { level: 1 })).toHaveText(titulo, { timeout: 60_000 });
      await expect(page.getByText("Erro ao carregar")).toHaveCount(0);
      const arquivo = await page.request.get(`/v1/relatorios/${id}/exportar?formato=csv`, { headers });
      expect(arquivo.ok()).toBeTruthy();
      expect(arquivo.headers()["content-type"]).toContain("text/csv");
      const larguras = perfil(testInfo).larguras;
      for (const width of larguras) {
        if (!perfil(testInfo).toque) await page.setViewportSize({ width, height: 1080 });
        await semRolagemLateral(page, { referencia: "janela" });
        await page.screenshot({ path: testInfo.outputPath(`${id}-${tema}-${width}.png`), fullPage: true });
      }
    }
    await page.close();
  });
}
