import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão: largura do nome da loja no topo antigo (main), para comparar com o novo.
test("sonda: nome da loja no topo antigo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondav", empresa: "Zzz Larguras", nome: "Admin Sonda" }, info);
  await entrar(page, api.email, { aguardarSaida: true });
  const medir = async (rotulo: string) => {
    for (const p of [100, 125]) {
      await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: p });
      await page.goto("/");
      await expect(page.getByTestId("loja-atual")).toBeVisible();
      await page.evaluate(() => new Promise((ok) => setTimeout(ok, 1200)));
      const m = await page.evaluate(() => {
        const l = document.querySelector('[data-testid="loja-atual"]')!;
        const n = l.querySelector(".n") as HTMLElement;
        return { nome: n.clientWidth, texto: n.textContent, loja: Math.round(l.getBoundingClientRect().width), janela: window.innerWidth };
      });
      console.log(`REV63V ${info.project.name} ${rotulo} @${p} ${JSON.stringify(m)}`);
    }
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 100 });
  };
  await medir("1empresa");
  const login = await page.request.post("/v1/auth/login", { data: { email: api.email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const criada = await page.request.post("/v1/grupo-economico/empresas", { headers, data: { empresa: "Outra Empresa Sonda" } });
  expect(criada.status()).toBe(201);
  await medir("2empresas");
});
