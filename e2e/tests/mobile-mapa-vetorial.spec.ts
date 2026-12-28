import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { lerBrutoDoRepo } from "./helpers/arquivos";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { assentar } from "./helpers/esperas";

// MAPA-01: o mapa vetorial (MapLibre + PMTiles). Sem NITROUS_PMTILES_URL a tela usa o mapa raster de sempre (caminho que a CI e a produção
// seguem hoje); com o endereço do PMTiles (aqui um recorte pequeno de Salvador, e2e/fixtures/mapa-teste.pmtiles, dados © OpenStreetMap)
// usa o vetorial. A tela é o passo «local» da nova prospecção, que sempre desenha o mapa.

const PMTILES = lerBrutoDoRepo("e2e", "fixtures", "mapa-teste.pmtiles");
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const CENTRO = { latitude: -12.9725, longitude: -38.5025, accuracy: 9 };

/** Serve o arquivo PMTiles com suporte a Range (é assim que o pmtiles lê só os pedaços de que precisa). */
async function servirPMTiles(contexto: BrowserContext) {
  await contexto.route("**/e2e-mapa-teste.pmtiles", (route) => {
    const faixa = /bytes=(\d+)-(\d*)/.exec(route.request().headers()["range"] ?? "");
    if (!faixa) return route.fulfill({ status: 200, contentType: "application/octet-stream", headers: { "accept-ranges": "bytes" }, body: PMTILES });
    const ini = Number(faixa[1]);
    const fim = Math.min(faixa[2] ? Number(faixa[2]) : PMTILES.length - 1, PMTILES.length - 1);
    return route.fulfill({
      status: 206,
      contentType: "application/octet-stream",
      headers: { "accept-ranges": "bytes", "content-range": `bytes ${ini}-${fim}/${PMTILES.length}` },
      body: PMTILES.subarray(ini, fim + 1),
    });
  });
}

/** Cria a empresa e abre a nova prospecção no passo do mapa. `pmtiles` liga o mapa vetorial (a config da tela passa a trazer o endereço). */
async function abrirMapa(page: Page, contexto: BrowserContext, pmtiles: boolean) {
  await contexto.route("**/tile.openstreetmap.org/**", (route) => route.fulfill({ contentType: "image/png", body: PNG }));
  if (pmtiles) {
    await servirPMTiles(contexto);
    await contexto.route("**/prospeccoes/mapa", async (route) => {
      const resposta = await route.fetch();
      const corpo = await resposta.json();
      await route.fulfill({ response: resposta, json: { ...corpo, pmtiles_url: new URL("/e2e-mapa-teste.pmtiles", page.url()).toString() } });
    });
  }
  await cadastrarEmpresa(page, "Mapa vetorial " + Date.now().toString(36), emailUnico("mapa-vetor", test.info()), { nome: "Admin Mapa" });
  await page.goto("/campo/prospeccao");
  await page.getByRole("button", { name: "Nova prospecção" }).click();
  await page.getByLabel("Nome da fachada").fill("Mercadinho do Mapa");
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
}

const contextoDoMapa = (browser: import("@playwright/test").Browser, info: import("@playwright/test").TestInfo) =>
  contextoDoPerfil(browser, info, { geolocation: CENTRO, permissions: ["geolocation"], viewportPadrao: { width: 1920, height: 1080 } });

test("sem PMTiles configurado a tela segue com o mapa raster de sempre", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const contexto = await contextoDoMapa(browser, info);
  const page = await contexto.newPage();
  try {
    await abrirMapa(page, contexto, false);
    const mapa = page.getByTestId("mapa");
    await expect(mapa).toBeVisible();
    await expect(mapa).not.toHaveAttribute("data-motor", "vetor");
    await expect(mapa.locator(".mapa-pecas img").first()).toBeAttached();
    await expect(mapa.locator(".mapa-attr")).toContainText("OpenStreetMap");
    await expect(page.locator(".maplibregl-canvas")).toHaveCount(0);
  } finally {
    await contexto.close();
  }
});

test("com PMTiles o mapa vetorial abre, marca o ponto ao clicar e mostra o crédito do OpenStreetMap", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const contexto = await contextoDoMapa(browser, info);
  const page = await contexto.newPage();
  try {
    await abrirMapa(page, contexto, true);
    const mapa = page.getByTestId("mapa");
    await expect(mapa).toBeVisible();
    const temWebGL = await page.evaluate(() => !!document.createElement("canvas").getContext("webgl2"));
    test.skip(!temWebGL, "navegador sem WebGL 2: o app cai no mapa raster (coberto pelo teste acima)");
    await expect(mapa).toHaveAttribute("data-motor", "vetor", { timeout: 30_000 });
    await expect(mapa.locator(".maplibregl-canvas")).toBeVisible();
    await expect(mapa.locator(".maplibregl-ctrl-attrib")).toContainText("OpenStreetMap");
    await expect(page.getByRole("button", { name: "Aproximar" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Afastar" })).toBeVisible();

    // o crédito e os botões cabem na tela; nenhuma rolagem lateral (tema claro e escuro)
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await expect(mapa).toHaveAttribute("data-motor", "vetor");
      await verificaLayout(page, { navegacao: ".cp-top, .mapa-ctl button", minimo: info.project.use.hasTouch ? 44 : 28 });
    }

    // o botão Aproximar muda o zoom informado pelo mapa (mesma escala do raster)
    const antes = Number(await mapa.getAttribute("data-zoom"));
    await page.getByRole("button", { name: "Aproximar" }).click();
    await expect.poll(async () => Number(await mapa.getAttribute("data-zoom")), { timeout: 10_000 }).toBeGreaterThan(antes);

    // clicar no mapa marca o ponto (a tela escreve as coordenadas e põe o pino)
    const caixa = (await mapa.boundingBox())!;
    await mapa.locator(".maplibregl-canvas").click({ position: { x: caixa.width / 2, y: caixa.height / 2 } });
    await expect(page.getByText(/-12\.\d{5}, -38\.\d{5}/)).toBeVisible();
    await expect(mapa.locator(".mapa-pino")).toHaveCount(1);
  } finally {
    await contexto.close();
  }
});

// A-01 (Tamanho da tela) aplica `zoom` no <html>: o ponteiro vem em px da tela e o mapa em px de CSS. O pino marcado ao clicar tem de cair
// exatamente onde se clicou, com a interface a 100% e ampliada a 150%.
test("o clique marca o pino no ponto clicado, também com a interface ampliada (zoom do tamanho da tela)", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  test.skip(!!info.project.use.hasTouch, "o tamanho da tela é do computador; o toque usa o mesmo cálculo de ponteiro");
  const contexto = await contextoDoMapa(browser, info);
  const page = await contexto.newPage();
  try {
    await abrirMapa(page, contexto, true);
    const mapa = page.getByTestId("mapa");
    const temWebGL = await page.evaluate(() => !!document.createElement("canvas").getContext("webgl2"));
    test.skip(!temWebGL, "navegador sem WebGL 2");
    await expect(mapa).toHaveAttribute("data-motor", "vetor", { timeout: 30_000 });
    for (const zoom of [1, 1.5]) {
      await page.evaluate((z) => { document.documentElement.style.zoom = String(z); window.dispatchEvent(new Event("resize")); }, zoom);
      const canvas = mapa.locator(".maplibregl-canvas");
      await expect(canvas).toBeVisible();
      // O mapa refaz o tamanho do canvas no `resize`: espera a caixa parar de mudar entre duas leituras (sem espera fixa).
      let anterior = "";
      await expect.poll(async () => { const b = JSON.stringify(await canvas.boundingBox()); const igual = b === anterior; anterior = b; return igual; }).toBe(true);
      await assentar(page);
      const caixa = (await canvas.boundingBox())!;
      const alvo = { x: caixa.width * 0.3, y: caixa.height * 0.65 };
      await canvas.click({ position: alvo });
      await expect(mapa.locator(".mapa-pino")).toHaveCount(1);
      const ponta = await mapa.locator(".mapa-pino-w").evaluate((el) => { const r = el.getBoundingClientRect(); return { x: r.left, y: r.top }; });
      expect(Math.abs(ponta.x - (caixa.x + alvo.x)), `zoom ${zoom}: pino fora do clique no eixo x`).toBeLessThan(4);
      expect(Math.abs(ponta.y - (caixa.y + alvo.y)), `zoom ${zoom}: pino fora do clique no eixo y`).toBeLessThan(4);
    }
  } finally {
    await contexto.close();
  }
});

test("movimento reduzido: o mapa vetorial não anima o enquadramento", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const contexto = await contextoDoMapa(browser, info);
  const page = await contexto.newPage();
  try {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await abrirMapa(page, contexto, true);
    const mapa = page.getByTestId("mapa");
    const temWebGL = await page.evaluate(() => !!document.createElement("canvas").getContext("webgl2"));
    test.skip(!temWebGL, "navegador sem WebGL 2");
    await expect(mapa).toHaveAttribute("data-motor", "vetor", { timeout: 30_000 });
    // com movimento reduzido o zoom dos botões chega ao destino na hora (sem os 250 ms da animação)
    const antes = Number(await mapa.getAttribute("data-zoom"));
    await page.getByRole("button", { name: "Aproximar" }).click();
    await expect.poll(async () => Number(await mapa.getAttribute("data-zoom")), { timeout: 2_000 }).toBeGreaterThan(antes);
  } finally {
    await contexto.close();
  }
});
