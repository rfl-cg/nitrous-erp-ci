import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { irPara } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// Sondas da 2ª revisão do TROCA-LOJA-62 (não entram no PR). As de gravação rodam também na base (sem cortina).
const diz = (rotulo: string, v: unknown) => console.log(`  Error SONDA ${rotulo}: ${JSON.stringify(v)}`);
const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

async function preparar(page: Page, request: Parameters<typeof empresaPorApi>[0], info: Parameters<typeof empresaPorApi>[2], prefixo: string) {
  const a = "Matriz Sonda";
  const b = "Zona Sonda";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const nomeDa = (id: string) => lojas.find((l) => l.id === id)?.nome ?? id;
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, nomeDa };
}

test("gravar: conta a pagar digitada na matriz e salva depois de trocar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b, nomeDa } = await preparar(page, request, info, "sondagrava");
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-descricao").fill("Aluguel da matriz");
  await page.getByTestId("lanc-valor").fill("10,00");
  await page.getByTestId("lanc-plano").selectOption({ label: "1.1.1 - Aluguel" });
  await page.getByTestId("lanc-forma").selectOption({ label: "Boleto bancário" });
  await pedirNoTopo(page, b);
  await espera(6000);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  diz("descrição depois da troca", await page.getByTestId("lanc-descricao").inputValue());
  const resposta = page.waitForResponse((r) => r.request().method() === "POST" && /\/v1\/financeiro\/contas-a-pagar/.test(r.url()), { timeout: 15_000 }).catch(() => null);
  await page.getByTestId("salvar-lancamento").click();
  const r = await resposta;
  if (!r) return diz("sem POST", await page.locator("main").innerText().then((t) => t.slice(0, 300)));
  const corpo = await r.json().catch(() => ({}));
  const gravado = Array.isArray(corpo?.items) ? corpo.items[0] : corpo;
  diz("POST", [r.status(), gravado?.loja_id ? `gravado na loja ${nomeDa(gravado.loja_id)}` : JSON.stringify(corpo).slice(0, 300)]);
});

test("pedido pendurado: saída, navegação e Ctrl+S com o conteúdo escondido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api, b } = await preparar(page, request, info, "sondapresa");
  const cli = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente da sonda" });
  await page.goto(`/cadastros/clientes/${cli.id}/editar`);
  const nome = page.locator("main input").filter({ visible: true }).first();
  await expect(page.locator("main")).toContainText("Cliente da sonda");
  const html = page.locator("html");
  // um pedido que não é da tela (o selo do sino) nunca responde
  let presos = 0;
  await page.route("**/v1/notificacoes/nao-lidas*", () => void presos++);
  let puts = 0;
  page.on("request", (r) => { if (r.method() === "PUT" && r.url().includes(`/v1/clientes/${cli.id}`)) puts++; });
  await pedirNoTopo(page, b);
  await espera(20_000);
  diz("20 s depois: [presos, data-carregando, campo visível, cortinas]", [presos, await html.getAttribute("data-carregando"), await nome.isVisible(), await page.getByTestId("cortina-troca").count()]);
  await page.keyboard.press("Control+s");
  await espera(3000);
  diz("Ctrl+S com o conteúdo escondido: PUTs do cliente / ainda escondido", [puts, await html.getAttribute("data-carregando")]);
  await irPara(page, toque, "Cadastros", "Clientes").catch((e) => diz("navegar falhou", String(e).slice(0, 200)));
  await espera(5000);
  diz("outra tela depois de navegar: [url, data-carregando, texto visível]", [new URL(page.url()).pathname, await html.getAttribute("data-carregando"), (await page.locator("main").innerText()).replace(/\s+/g, " ").slice(0, 120)]);
});

test("teclado e menos movimento", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b } = await preparar(page, request, info, "sondatec2");
  const cortina = page.getByTestId("cortina-troca");
  await pedirNoTopo(page, b);
  await expect(cortina).toBeVisible();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Space");
  diz("Enter e Espaço com a cortina: menus / cortinas", [await page.locator(".pop.open, .sheet-overlay:not(.saindo)").count(), await cortina.count()]);
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await espera(300);
  diz("Tab + Enter com a cortina: menus / diálogos / url", [await page.locator(".pop.open").count(), await page.getByRole("dialog").count(), new URL(page.url()).pathname]);
  await expect(cortina).toHaveCount(0, { timeout: 8000 });
  await espera(500);
  diz("foco depois de fechar", await page.evaluate(() => document.activeElement?.getAttribute("data-testid") ?? document.activeElement?.tagName));
  await page.emulateMedia({ reducedMotion: "reduce" });
  await pedirNoTopo(page, a);
  await expect(cortina).toBeVisible();
  diz("menos movimento: nome/duração da animação", await cortina.evaluate((e) => [getComputedStyle(e).animationName, getComputedStyle(e).animationDuration]));
});

test("nomes do pior caso na cortina", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sondanome");
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  const nomes = [
    "J",
    "Distribuidora Zona Sul Atacado e Varejo de Materiais de Construção",
    "Distribuidora Zona Sul Atacado e Varejo de Materiais de Construção Filial Avenida Brasil número 1500 bloco B fundos loja",
    "Benachrichtigungseinstellungen-Benachrichtigungseinstellungen",
    "Đặng Thị Ngọc Hân Materiais 👩🏽‍💻",
    "نور الهدى عبد الرحمن",
    "<b>Loja & Cia</b>",
  ];
  const janelas = info.project.use.hasTouch ? [[390, 844], [360, 740], [844, 390]] : [[1920, 1080], [1366, 768]];
  for (const [w, h] of janelas) {
    await page.setViewportSize({ width: w, height: h });
    for (const [i, n] of nomes.entries()) {
      const r = await page.evaluate((n) => {
        document.querySelector("#sonda")?.remove();
        const d = document.createElement("div");
        d.id = "sonda";
        d.className = "cortina";
        d.innerHTML = '<div class="cortina-pano" style="animation:none"><p style="animation:none">Agora você está na loja</p><span class="cortina-mascara"><b style="animation:none"></b></span></div>';
        const forte = d.querySelector("b")!;
        forte.textContent = n;
        if (n.length > 24) forte.classList.add("longo"); // como a cortina.ts
        document.body.append(d);
        const t = forte.firstChild as Text;
        const linhas: number[] = [];
        let topo = -1e9;
        for (let i = 0; i < t.length; i++) {
          const range = document.createRange();
          range.setStart(t, i);
          range.setEnd(t, i + 1);
          const rc = range.getBoundingClientRect();
          if (rc.width && rc.top > topo + 10) { linhas.push(Math.round(rc.left)); topo = rc.top; }
        }
        const c = forte.getBoundingClientRect();
        const p = d.querySelector("p")!.getBoundingClientRect();
        return { cortado: forte.scrollHeight > forte.clientHeight + 2, esq: linhas.slice(0, 3), sobraX: Math.max(0, Math.round(c.right - innerWidth), Math.round(-c.left), forte.scrollWidth - forte.clientWidth), foraY: Math.max(0, Math.round(c.bottom - innerHeight), Math.round(-p.top)) };
      }, n);
      diz(`nome ${w}x${h} #${i} (${n.length})`, r);
    }
  }
});
