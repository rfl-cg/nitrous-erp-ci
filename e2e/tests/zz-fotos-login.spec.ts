// TEMPORÁRIO (não entra no branch): fotografa as telas de entrada e falha de propósito para o relatório subir como artefato.
// toque:ok captura temporária, roda só no perfil desktop
// api:ok captura temporária, e-mail de tela não é cadastro
// roteiro:senha:ok captura temporária
// roteiro:login:ok captura temporária
import { createHash } from "node:crypto";
import { expect, test, type Browser, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { empresaPorApi } from "./helpers/api-empresa";
import { assentar } from "./helpers/esperas";
import { respostaProblema } from "./helpers/falhar-rota";

test.use({ screenshot: "off", trace: "off" });

type Janela = { w: number; h: number; toque?: boolean };
const J: Record<string, Janela> = {
  "1920": { w: 1920, h: 1080 }, "1366": { w: 1366, h: 768 }, "1366x600": { w: 1366, h: 600 },
  "1180": { w: 1180, h: 820, toque: true }, "1024": { w: 1024, h: 768, toque: true }, "820": { w: 820, h: 1180, toque: true },
  "390": { w: 390, h: 844, toque: true }, "360": { w: 360, h: 740, toque: true },
};
async function abrir(browser: Browser, info: TestInfo, j: Janela, tema = "light") {
  const c = await browser.newContext({ baseURL: info.project.use.baseURL, viewport: { width: j.w, height: j.h }, hasTouch: !!j.toque, isMobile: !!j.toque && j.w < 1000, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  await c.addInitScript((t) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: t, density: "comfortable" })), tema);
  return c.newPage();
}
const foto = async (page: Page, info: TestInfo, nome: string, fullPage = false) => {
  await assentar(page);
  await info.attach(nome, { body: await page.screenshot({ fullPage }), contentType: "image/png" });
};
const fim = () => expect(false, "captura de telas: falha de propósito para subir o relatório").toBe(true);
const pronto = (page: Page) => expect(page.getByRole("heading", { level: 1 })).toBeVisible();

test("login em todos os tamanhos", async ({ browser }, info) => {
  for (const [n, j] of Object.entries(J)) {
    const page = await abrir(browser, info, j);
    await page.goto("/login"); await pronto(page);
    await foto(page, info, `login-${n}-claro`);
    await page.context().close();
  }
  const d = await abrir(browser, info, J["1366"], "dark");
  await d.goto("/login"); await pronto(d);
  await foto(d, info, "login-1366-escuro");
  fim();
});

test("erro, enviando, teclado e zoom", async ({ browser }, info) => {
  for (const n of ["1366", "390"]) {
    const page = await abrir(browser, info, J[n]);
    let soltar = () => {};
    const preso = new Promise<void>((ok) => (soltar = ok));
    await page.route(/\/v1\/auth\/login$/, async (r) => { await preso; await r.fulfill(respostaProblema(401, "Unauthorized", { detail: "E-mail ou senha incorretos." })); });
    await page.goto("/login"); await pronto(page);
    await page.getByLabel("E-mail").fill("voce@nitrous.test");
    await page.getByLabel("Senha").fill("12345678");
    await page.locator(".auth-form .btn.primary").click();
    await foto(page, info, `entrando-${n}`);
    soltar();
    await expect(page.getByRole("alert")).toBeVisible();
    await foto(page, info, `erro-${n}`);
    await page.context().close();
  }
  const t = await abrir(browser, info, J["390"]);
  await t.goto("/login"); await pronto(t);
  await t.setViewportSize({ width: 390, height: 420 });
  await t.getByLabel("Senha").focus();
  await foto(t, info, "teclado-390");
  for (const pct of [150, 175]) {
    const z = await abrir(browser, info, J["1366"]);
    await z.addInitScript((p) => localStorage.setItem("nitrous:tamanho-tela", String(p)), pct);
    await z.goto("/login"); await pronto(z);
    await foto(z, info, `zoom-${pct}`);
  }
  fim();
});

test("cadastro, senha, links e contador", async ({ browser }, info) => {
  const rotas = [["cadastro", "/cadastro"], ["esqueci", "/esqueci-senha"], ["nova-senha", "/redefinir-senha?token=abcdefghijklmnop"], ["link-invalido", "/redefinir-senha"], ["cancelar-troca", "/cancelar-troca-email"], ["confirmar-link", "/confirmar-email?token=abcdefghijklmnop"], ["contador-entrar", "/contador/entrar"], ["convite", "/contador/aceitar"], ["aprovacao", "/a"]] as const;
  for (const n of ["1366", "390", "360"]) {
    const page = await abrir(browser, info, J[n]);
    for (const [nome, rota] of rotas) {
      await page.goto(rota); await pronto(page);
      await foto(page, info, `${nome}-${n}`, nome === "cadastro");
    }
    await page.context().close();
  }
  for (const n of ["1366x600", "820", "1024"]) {
    const page = await abrir(browser, info, J[n]);
    await page.goto("/cadastro"); await pronto(page);
    await foto(page, info, `cadastro-${n}`, true);
  }
  const f = await abrir(browser, info, J["1366"]);
  await f.route(/\/v1\/auth\/opcoes$/, (r) => r.fulfill({ json: { cadastro_aberto: false } }));
  await f.goto("/cadastro"); await pronto(f);
  await foto(f, info, "cadastro-fechado-1366");
  fim();
});

test("confirmar e-mail por código", async ({ browser }, info) => {
  for (const n of ["1366", "390"]) {
    const page = await abrir(browser, info, J[n]);
    await page.goto("/cadastro");
    await page.getByLabel("Nome da empresa").fill("Comércio de Materiais de Construção e Acabamentos Irmãos Vasconcelos");
    await page.getByLabel("Seu nome").fill("Admin Fotos");
    await page.getByLabel("E-mail").fill(`fotos.codigo.${info.project.name}.${n}.${Date.now()}@nitrous.test`); // api:ok captura temporária
    await page.getByLabel("Senha").fill("senha-e2e-123"); // roteiro:senha:ok captura temporária
    await page.getByRole("button", { name: "Criar conta" }).click();
    await expect(page.getByLabel("Código de 6 dígitos")).toBeVisible();
    await foto(page, info, `codigo-email-${n}`, true);
    await page.context().close();
  }
  fim();
});

test("duas etapas (respostas simuladas)", async ({ browser }, info) => {
  for (const n of ["1366", "390", "360", "1366x600"]) {
    for (const tipo of ["codigo", "configurar"]) {
      const page = await abrir(browser, info, J[n]);
      await page.route(/\/v1\/auth\/login$/, (r) => r.fulfill({ json: { verificacao: { tipo, desafio: "desafio-de-teste", email: "gerente.com.um.email.bem.comprido@nitrous.test", grupo: "Gerentes de loja e conferentes de estoque", metodos: ["app"] } } }));
      await page.route(/\/v1\/auth\/2fa\/configurar$/, (r) => r.fulfill({ json: { uri: "otpauth://totp/Nitrous:gerente@nitrous.test?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Nitrous", segredo_formatado: "JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP", conta: "gerente@nitrous.test" } }));
      await page.route(/\/v1\/auth\/2fa\/configurar\/confirmar$/, (r) => r.fulfill({ json: { codigos_recuperacao: ["AB2C-DE3F", "GH4J-KL5M", "NP6Q-RS7T", "UV8W-XY9Z", "BC2D-EF3G", "HJ4K-LM5N", "PQ6R-ST7U", "VW8X-YZ9A", "CD2E-FG3H", "JK4L-MN5P"] } }));
      await page.goto("/login"); await pronto(page);
      await page.getByLabel("E-mail").fill("gerente@nitrous.test");
      await page.getByLabel("Senha").fill("senha-e2e-123"); // roteiro:senha:ok captura temporária
      await page.getByRole("button", { name: "Entrar", exact: true }).click(); // roteiro:login:ok captura temporária
      await expect(page.getByTestId("dfa-codigo")).toBeVisible();
      await foto(page, info, `2fa-${tipo}-${n}`, true);
      if (tipo === "configurar") {
        await page.getByTestId("dfa-codigo").fill("123456");
        await expect(page.getByTestId("dfa-entrada-codigos")).toBeVisible();
        await foto(page, info, `2fa-codigos-${n}`, true);
      }
      await page.context().close();
    }
  }
  fim();
});

test("permitir (OAuth)", async ({ browser }, info) => {
  for (const n of ["1366", "390"]) {
    const page = await abrir(browser, info, J[n]);
    const api = await apiUrl(page.request);
    const { email } = await empresaPorApi(page.request, { prefixo: "fotos.oauth", empresa: "Fotos OAuth Materiais de Construção Ltda", nome: "Operador Fotos", base: api }, info);
    const r = await page.request.post(api + "/oauth/register", { data: { client_name: "Agente Leitor de Relatórios", redirect_uris: ["http://127.0.0.1:43219/cb"] } });
    const q = new URLSearchParams({ client_id: (await r.json()).client_id, redirect_uri: "http://127.0.0.1:43219/cb", response_type: "code", code_challenge: createHash("sha256").update("a".repeat(43)).digest("base64url"), code_challenge_method: "S256", resource: api + "/mcp", state: "x", scope: "mcp:read mcp:write" });
    await page.context().clearCookies();
    await page.goto(api + "/oauth/authorize?" + q);
    await page.getByLabel("E-mail").fill(email);
    await page.getByLabel("Senha").fill("senha-e2e-123"); // roteiro:senha:ok captura temporária
    await page.getByRole("button", { name: "Entrar", exact: true }).click(); // roteiro:login:ok captura temporária
    await expect(page.getByRole("combobox", { name: "Loja" })).toBeVisible();
    await foto(page, info, `permitir-${n}`, true);
  }
  fim();
});

test("janela baixa (teclado aberto)", async ({ browser }, info) => {
  for (const [n, w, h] of [["390x380", 390, 380], ["360x380", 360, 380], ["740x360", 740, 360]] as const) {
    const page = await abrir(browser, info, { w, h, toque: true });
    for (const [nome, rota] of [["login", "/login"], ["esqueci", "/esqueci-senha"], ["cadastro", "/cadastro"], ["nova-senha", "/redefinir-senha?token=abcdefghijklmnop"]] as const) {
      await page.goto(rota); await pronto(page);
      await foto(page, info, `baixa-${nome}-${n}`);
    }
    await page.context().close();
  }
  fim();
});
