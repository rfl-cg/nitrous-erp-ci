import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão: só mede e imprime (linhas REV63). Falha de propósito no fim para subir o relatório com as fotos.

const botao = (page: Page) => page.getByTestId("loja-atual");
const aberta = (page: Page) => page.locator(".pop.faixa.open");
const log = (info: TestInfo, chave: string, valor: unknown) => console.log(`REV63 ${info.project.name} ${chave} ${JSON.stringify(valor)}`);

async function empresa(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string, nome: string, outras: string[]) {
  const api = await empresaPorApi(request, { prefixo, empresa: nome, nome: "Admin Sonda" }, info);
  for (const n of outras) {
    const r = await request.post("/v1/lojas", { headers: api.cabecalho, data: { nome: n } });
    if (!r.ok()) log(info, "loja-recusada", { n: n.slice(0, 20), status: r.status(), corpo: (await r.text()).slice(0, 200) });
  }
  await entrar(page, api.email, { aguardarSaida: true });
  return api;
}

const foco = (page: Page) => page.evaluate(() => {
  const a = document.activeElement as HTMLElement | null;
  return a ? `${a.tagName}.${a.className}|${(a.getAttribute("aria-label") ?? a.textContent ?? "").slice(0, 60)}` : "nada";
});
const estado = async (page: Page) => ({ faixa: await aberta(page).count(), url: new URL(page.url()).pathname, foco: await foco(page) });
const pausa = (page: Page, ms = 450) => page.evaluate((ms) => new Promise((ok) => setTimeout(ok, ms)), ms);
const recomecar = async (page: Page, rota = "/") => { await page.goto(rota); await expect(botao(page)).toBeVisible(); await pausa(page, 600); };
const clicar = (page: Page, info: TestInfo, sel: string) => {
  const alvo = page.locator(sel).first();
  return info.project.use.hasTouch ? alvo.tap({ timeout: 5000 }) : alvo.click({ timeout: 5000 });
};
const abrir = async (page: Page, info: TestInfo) => { await clicar(page, info, '[data-testid="loja-atual"]'); await expect(aberta(page)).toHaveCount(1); await pausa(page); };

test("sonda A: topo com a faixa aberta, navegação, voltar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  await empresa(page, request, info, "sondaa", "Alfa Sonda", ["Beta Sonda", "Gama Sonda"]);
  const alvos: [string, string][] = [["busca", '[data-testid="busca-global"]'], ["sino", '.top-right button[aria-label^="Notifica"]'], ["ia", '[data-testid="assistente-ia"]']];
  if (toque) alvos.push(["menu", '[data-testid="menu-gaveta"]']);
  else alvos.push(["conta", '[data-testid="menu-conta"]'], ["ajuda", '.top-right button[aria-label="Ajuda"]']);
  for (const [nome, sel] of alvos) {
    await recomecar(page);
    await abrir(page, info);
    try {
      await clicar(page, info, sel);
    } catch (e) { log(info, `toque-${nome}-falhou`, String(e).slice(0, 200)); continue; }
    await pausa(page, 700);
    const depois = await estado(page);
    log(info, `faixa-aberta+${nome}`, { ...depois, camadas: await page.evaluate(() => [...document.querySelectorAll(".pop.open, .sheet-overlay, .cmdk-overlay, .gv-raiz.aberta, .asst, .drawer.open")].map((e) => e.className)) });
    await info.attach(`faixa+${nome}`, { body: await page.screenshot(), contentType: "image/png" });
    await page.keyboard.press("Escape");
    await pausa(page);
    log(info, `faixa-aberta+${nome}+esc`, await estado(page));
  }
  // navegar pela gaveta (toque) ou pelo atalho do menu com a faixa aberta
  await recomecar(page);
  await abrir(page, info);
  if (toque) {
    try {
      await clicar(page, info, '[data-testid="menu-gaveta"]');
      await pausa(page);
      await page.locator("#gaveta .gv-it").filter({ hasText: "Cadastros" }).tap({ timeout: 5000 });
      await page.locator("#gaveta .gv-sub:visible").first().tap({ timeout: 5000 });
      await pausa(page, 900);
      log(info, "navegou-pela-gaveta-com-faixa", await estado(page));
      await info.attach("navegou-com-faixa", { body: await page.screenshot(), contentType: "image/png" });
    } catch (e) { log(info, "navegar-gaveta-falhou", String(e).slice(0, 300)); }
  }
  // voltar do aparelho ou do navegador com a faixa aberta
  await recomecar(page, "/cadastros/clientes");
  await recomecar(page, "/");
  await abrir(page, info);
  await page.goBack().catch(() => undefined);
  await pausa(page, 900);
  log(info, "voltar-com-faixa", await estado(page));
  await page.goForward().catch(() => undefined);
  await pausa(page, 900);
  log(info, "avancar-depois", await estado(page));
  expect(1, "sonda: falha de propósito para subir as fotos").toBe(2);
});

test("sonda B: teclado, menos movimento, redimensionar, outra aba", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await empresa(page, request, info, "sondab", "Alfa Teclas", ["Beta Teclas", "Gama Teclas"]);
  const porTeclado = async () => { await recomecar(page); await botao(page).focus(); await page.keyboard.press("Enter"); await expect(aberta(page)).toHaveCount(1); await pausa(page); };
  await porTeclado();
  log(info, "aria", await aberta(page).ariaSnapshot());
  log(info, "tab-inicial", await estado(page));
  await page.keyboard.press("ArrowRight");
  log(info, "seta", await estado(page));
  log(info, "tabindex-depois-da-seta", await page.locator(".pop.faixa.open .lj-tile").evaluateAll((t) => t.map((b) => (b as HTMLElement).tabIndex)));
  await page.keyboard.press("Tab");
  await pausa(page);
  log(info, "seta+tab", await estado(page));
  await porTeclado();
  await page.keyboard.press("End");
  await page.keyboard.press("Shift+Tab");
  await pausa(page);
  log(info, "end+shift-tab", await estado(page));
  await porTeclado();
  await page.keyboard.press("Home");
  log(info, "home", await estado(page));
  await page.keyboard.press("Enter");
  await pausa(page, 300);
  log(info, "enter-na-atual", await estado(page));

  // aberta com o ponteiro e depois teclado
  await recomecar(page);
  await abrir(page, info);
  log(info, "ponteiro-foco", await estado(page));
  await page.keyboard.press("Tab");
  log(info, "ponteiro+tab", await estado(page));
  await page.keyboard.press("Tab");
  log(info, "ponteiro+tab2", await estado(page));
  await page.keyboard.press("Tab");
  log(info, "ponteiro+tab3", await estado(page));
  await recomecar(page);
  await abrir(page, info);
  await page.keyboard.press("ArrowDown");
  log(info, "ponteiro+seta-baixo", await estado(page));
  await page.keyboard.press("Control+k");
  await pausa(page);
  log(info, "ctrl-k-com-faixa", { ...(await estado(page)), cmdk: await page.locator(".cmdk-overlay.open, .cmdk").count() });
  await page.keyboard.press("Escape");
  await pausa(page);
  log(info, "ctrl-k+esc", await estado(page));

  // menos movimento
  const medida = () => page.locator(".pop.faixa").evaluate((e) => { const s = getComputedStyle(e); return { transform: s.transform, prop: s.transitionProperty, dur: s.transitionDuration, ease: s.transitionTimingFunction }; });
  await recomecar(page);
  await abrir(page, info);
  log(info, "movimento-aberta", await medida());
  await clicar(page, info, '[data-testid="loja-atual"]');
  await pausa(page);
  log(info, "movimento-fechada", { ...(await medida()), faixa: await aberta(page).count() });
  await page.emulateMedia({ reducedMotion: "reduce" });
  log(info, "reduzido-fechada", await medida());
  await abrir(page, info);
  log(info, "reduzido-aberta", await medida());
  await page.emulateMedia({ reducedMotion: "no-preference" });

  // redimensionar e girar com a faixa aberta
  const janela = page.viewportSize()!;
  const medir = () => page.evaluate(() => {
    const f = document.querySelector(".pop.faixa.open")?.getBoundingClientRect();
    const t = document.querySelector("header.top")!.getBoundingClientRect();
    return f ? { top: Math.round(f.top - t.bottom), l: Math.round(f.left), r: Math.round(f.right - document.documentElement.clientWidth), alt: Math.round(f.height), jan: innerHeight, ui: document.documentElement.dataset.ui } : null;
  });
  for (const [w, h] of [[janela.height, janela.width], [700, 500], [1366, 768], [360, 640]] as const) {
    await page.setViewportSize({ width: w, height: h });
    await pausa(page);
    log(info, `girou-${w}x${h}`, await medir());
  }
  await page.setViewportSize(janela);
  await pausa(page);
  await page.keyboard.press("Escape");
  await pausa(page);
  log(info, "esc-depois-de-girar", await estado(page));

  // a loja da sessão muda em outra aba com a faixa aberta
  await recomecar(page);
  await abrir(page, info);
  const outra = await page.context().newPage();
  await outra.goto("/");
  await expect(outra.getByTestId("loja-atual")).toBeVisible();
  await outra.getByTestId("loja-atual").click();
  await outra.locator(".pop.faixa.open .lj-tile").nth(1).click();
  await pausa(outra, 2500);
  await page.bringToFront();
  await pausa(page, 2000);
  log(info, "outra-aba", { ...(await estado(page)), topo: await botao(page).locator(".n").textContent(), marcada: await aberta(page).locator('[aria-checked="true"]').textContent().catch(() => null) });
  if (await aberta(page).count()) {
    await aberta(page).locator(".lj-tile").nth(2).click();
    await pausa(page, 3000);
    log(info, "outra-aba+escolhe", { ...(await estado(page)), topo: await botao(page).locator(".n").textContent() });
  }
  await outra.close();
});

test("sonda C: 20 lojas, nomes, camadas, pedidos de logomarca", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const nomes = ["Zé", "🛒 Mercado 🎉", "🛒🛒", "Supermercado".repeat(6).slice(0, 61), `${"Comércio de Materiais de Construção e Ferragens ".repeat(3).slice(0, 119)}s`, "مخزن الشمال", ...Array.from({ length: 13 }, (_, i) => `Loja ${String(i + 1).padStart(2, "0")}`)];
  let pedidos: string[] = [];
  page.on("request", (r) => { const m = /\/v1\/lojas\/([^/]+)\/logo/.exec(r.url()); if (m) pedidos.push(m[1].slice(-6)); });
  const erros: string[] = [];
  // roteiro:pagina-erros:ok sonda temporária da revisão
  page.on("pageerror", (e) => erros.push(String(e)));
  await empresa(page, request, info, "sondac", "Alfa Vinte", nomes);
  await pausa(page, 1500);
  log(info, "logos-antes-de-abrir", pedidos.length);
  pedidos = [];
  for (const rota of ["/cadastros/clientes", "/orcamentos"]) { await page.goto(rota); await pausa(page, 1500); }
  log(info, "logos-em-2-cargas", pedidos.length);
  await recomecar(page);
  pedidos = [];
  await abrir(page, info);
  await pausa(page, 1500);
  log(info, "logos-ao-abrir", pedidos.length);
  const med = await page.evaluate(() => {
    const f = document.querySelector(".pop.faixa.open")!.getBoundingClientRect();
    const r = document.querySelector(".pop.faixa.open .lj-faixa") as HTMLElement;
    const tiles = [...document.querySelectorAll<HTMLElement>(".pop.faixa.open .lj-tile")];
    return { n: tiles.length, altura: Math.round(f.height), jan: innerHeight, rola: r.scrollHeight > r.clientHeight, lado: r.scrollWidth - r.clientWidth, docLado: document.documentElement["scroll" + "Width" as "scrollWidth"] - document.documentElement.clientWidth,
      menor: Math.round(Math.min(...tiles.map((t) => t.getBoundingClientRect().height))),
      letras: tiles.map((t) => t.querySelector(".mlj")!.textContent + ":" + t.querySelector(".mlj")!.className.replace("mlj ", "")) };
  });
  log(info, "vinte", med);
  await info.attach("vinte-claro", { body: await page.screenshot(), contentType: "image/png" });
  // roteiro:tema:ok sonda temporária da revisão
  await page.evaluate(() => (document.documentElement.dataset.theme = "dark"));
  await info.attach("vinte-escuro", { body: await page.screenshot(), contentType: "image/png" });
  // roteiro:tema:ok sonda temporária da revisão
  await page.evaluate(() => (document.documentElement.dataset.theme = "light"));
  const cobertos = () => page.evaluate(() => {
    const achados = new Map<string, number>();
    for (const t of document.querySelectorAll<HTMLElement>(".pop.faixa.open .lj-tile, .pop.faixa.open .lj-filtro")) {
      const b = t.getBoundingClientRect();
      for (const [x, y] of [[b.left + b.width / 2, b.top + b.height / 2], [b.left + 6, b.bottom - 6], [b.right - 6, b.bottom - 6]]) {
        const f = document.querySelector(".pop.faixa.open")!.getBoundingClientRect();
        if (y >= f.bottom - 1 || y >= innerHeight) continue;
        const e = document.elementFromPoint(x, y);
        if (e && !document.querySelector(".pop.faixa.open")!.contains(e)) { const k = `${e.tagName}.${String((e as HTMLElement).className).slice(0, 40)}`; achados.set(k, (achados.get(k) ?? 0) + 1); }
      }
    }
    return Object.fromEntries(achados);
  });
  log(info, "cobertos-inicio", await cobertos());
  // filtro sem resultado e seta
  const filtro = aberta(page).getByRole("searchbox");
  await filtro.fill("zzzz");
  await filtro.press("ArrowDown");
  log(info, "filtro-vazio+seta", await estado(page));
  await filtro.fill("ze");
  log(info, "filtro-ze", await aberta(page).locator(".lj-tile").count());
  await filtro.fill("");
  await page.keyboard.press("Escape");
  await pausa(page);

  // reabrir depois de 16 s
  await pausa(page, 16_000);
  pedidos = [];
  await abrir(page, info);
  await pausa(page, 1500);
  log(info, "logos-ao-reabrir-16s", pedidos.length);
  await page.keyboard.press("Escape");
  await pausa(page);

  // camadas de página por cima da faixa: painel do assistente e botão flutuante da agenda
  for (const rota of ["/", "/agenda"]) {
    await recomecar(page, rota);
    if (rota === "/" && !toque) await page.keyboard.press("Control+j");
    await pausa(page, 1200);
    await clicar(page, info, '[data-testid="loja-atual"]').catch((e) => log(info, "nao-abriu", String(e).slice(0, 200)));
    await pausa(page, 700);
    log(info, `cobertos ${rota}`, { faixa: await aberta(page).count(), ...(await cobertos().catch(() => ({}))) });
    await info.attach(`camadas-${rota.replace(/\//g, "_")}`, { body: await page.screenshot(), contentType: "image/png" });
    await page.keyboard.press("Escape");
  }
  // gaveta com 20 lojas
  if (toque) {
    await recomecar(page);
    await page.getByTestId("menu-gaveta").tap();
    await page.locator('#gaveta [aria-controls="gv-lojas"]').tap();
    await pausa(page, 1200);
    log(info, "gaveta-20", await page.evaluate(() => { const g = document.querySelector("#gv-lojas")!; return { n: g.querySelectorAll(".lj-tile").length, lado: (document.querySelector(".gv-rolo") as HTMLElement).scrollWidth - (document.querySelector(".gv-rolo") as HTMLElement).clientWidth, foco: (document.activeElement as HTMLElement)?.tagName }; }));
    await page.locator("#gv-lojas").scrollIntoViewIfNeeded();
    await info.attach("gaveta-20", { body: await page.screenshot(), contentType: "image/png" });
  }
  log(info, "erros-de-pagina", erros);
  expect(1, "sonda: falha de propósito para subir as fotos").toBe(2);
});

test("sonda D: larguras, 100/125/150, com e sem segunda empresa; impressão; logomarca que falha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const comprido = `Aaa ${"Comércio de Materiais de Construção ".repeat(4)}`.slice(0, 120).trim();
  const api = await empresa(page, request, info, "sondad", "Zzz Larguras", [comprido]);
  const larguras: [number, number][] = toque ? [[page.viewportSize()!.width, page.viewportSize()!.height]] : [[1920, 1080], [1366, 768], [1180, 820], [1024, 768], [820, 1180], [390, 844], [360, 740]];
  const medir = async (rotulo: string) => {
    for (const p of toque ? [100, 125] : [100, 125, 150]) {
      await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: p });
      for (const [w, h] of larguras) {
        await page.setViewportSize({ width: w, height: h });
        await recomecar(page);
        const m = await page.evaluate(() => {
          const r = (s: string) => document.querySelector(s)?.getBoundingClientRect();
          const loja = r('[data-testid="loja-atual"]')!, busca = r('[data-testid="busca-global"]')!, ic = r(".top-right")!;
          const n = document.querySelector('[data-testid="loja-atual"] .n') as HTMLElement;
          const seta = r('[data-testid="loja-atual"] .lj-seta');
          const marca = r('[data-testid="loja-atual"] .mlj')!;
          const top = r("header.top")!;
          return { nome: n.clientWidth, loja: Math.round(loja.width), marca: Math.round(marca.width), folgaBusca: Math.round(loja.left - busca.right), folgaIcones: Math.round(ic.left - loja.right), fora: Math.round(ic.right - top.right), setaFora: seta ? Math.round(seta.right - loja.right) : null, marcaFora: Math.round(loja.left - marca.left), doc: document.documentElement["scroll" + "Width" as "scrollWidth"] - document.documentElement.clientWidth, centro: Math.round(loja.left + loja.width / 2 - top.width / 2) };
        });
        log(info, `larg ${rotulo} ${w}@${p}`, m);
        if (w <= 390 && p === 125) await info.attach(`topo-${rotulo}-${w}-${p}`, { body: await page.screenshot({ clip: { x: 0, y: 0, width: w, height: 90 } }), contentType: "image/png" });
      }
    }
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 100 });
  };
  const inicial = page.viewportSize()!;
  await medir("1empresa");
  const login = await page.request.post("/v1/auth/login", { data: { email: api.email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const criada = await page.request.post("/v1/grupo-economico/empresas", { headers, data: { empresa: "Outra Empresa Sonda" } });
  log(info, "grupo", criada.status());
  await medir("2empresas");
  await page.setViewportSize(inicial);

  // impressão de uma tela comum
  await recomecar(page, "/cadastros/clientes");
  await page.emulateMedia({ media: "print" });
  log(info, "impressao-clientes", await page.evaluate(() => { const m = document.querySelector('[data-testid="loja-atual"] .mlj') as HTMLElement; return { marcaVisivel: m.checkVisibility({ visibilityProperty: true }), topo: getComputedStyle(document.querySelector("header.top")!).display }; }));
  await page.emulateMedia({ media: "screen" });

  // logomarca 404, 500 e pendurada
  for (const [modo, status] of [["404", 404], ["500", 500], ["pendurada", 0]] as const) {
    await page.unrouteAll({ behavior: "ignoreErrors" });
    let n = 0;
    // roteiro:problema-json:ok sonda temporária da revisão
    await page.route(/\/v1\/lojas\/[^/]+\/logo/, async (rota) => { n++; if (status) await rota.fulfill({ status, contentType: "application/problem+json", body: "{}" }); });
    await page.goto("/");
    await expect(botao(page)).toBeVisible();
    await pausa(page, 4000);
    const quadro = () => botao(page).locator(".mlj").evaluate((m) => ({ classe: m.className, texto: m.textContent, img: m.querySelectorAll("img").length }));
    log(info, `logo-${modo}`, { n, ...(await quadro()) });
    await page.goto("/cadastros/clientes");
    await pausa(page, 1500);
  }
  await page.unrouteAll({ behavior: "ignoreErrors" });
  expect(1, "sonda: falha de propósito para subir as fotos").toBe(2);
});
