import { test, expect } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";

// ROB-12: portal, cotação e descadastro abrem sem o cookie da sessão e, mesmo com um 401, não tentam renovar nem levam à tela de entrada.
const TOKEN = "AAAAAAAAAAAAAAAAAAAAAA";
const paginas = [
  { nome: "portal", caminho: `/portal/${TOKEN}`, api: `**/v1/publico/portal/${TOKEN}`, texto: "Página não encontrada" },
  { nome: "cotação", caminho: `/cotacao/${TOKEN}`, api: `**/v1/publico/cotacoes/${TOKEN}`, texto: "Este link não existe mais ou venceu. Solicite um novo à loja." },
  { nome: "descadastro", caminho: `/d/${TOKEN}`, api: `**/v1/publico/descadastro/${TOKEN}`, texto: "Este link é inválido ou expirou." },
];

for (const p of paginas) {
  test(`${p.nome}: a chamada pública sai sem cookie e um 401 não renova nem leva à entrada`, async ({ browser }, testInfo) => {
    const page = await browser.newPage();
    try {
      // um cookie de sessão no navegador do dono: a chamada pública não pode levá-lo
      await page.context().addCookies([{ name: "sessao_teste", value: "x", url: process.env.E2E_WEB_URL ?? testInfo.project.use.baseURL ?? "http://localhost:5173" }]);
      let chamadas = 0;
      let renovacoes = 0;
      let cookieEnviado: string | undefined;
      let authEnviado: string | undefined;
      page.on("request", (r) => {
        if (r.url().includes("/v1/auth/refresh")) renovacoes++;
      });
      await page.route(p.api, async (route) => {
        chamadas++;
        const h = await route.request().allHeaders();
        cookieEnviado = h["cookie"];
        authEnviado = h["authorization"];
        await route.fulfill(respostaProblema(401, null, { type: null, detail: null }));
      });
      await page.goto(p.caminho);
      await expect(page.getByText(p.texto)).toBeVisible();
      expect(chamadas).toBeGreaterThanOrEqual(1); // o handler rodou: a ausência do cookie não passa por vazio
      expect(cookieEnviado).toBeUndefined();
      expect(authEnviado).toBeUndefined();
      expect(renovacoes).toBe(0);
      expect(new URL(page.url()).pathname).toBe(p.caminho);
    } finally {
      await page.close();
    }
  });
}
