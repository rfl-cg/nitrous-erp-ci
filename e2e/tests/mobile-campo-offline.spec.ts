import { expect, request as playwrightRequest, test, type BrowserContext, type Page } from "@playwright/test";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { noCelular, rodapeDoPedido } from "./helpers/pedido-passos";

// LX-00a: PWA do Modo vendedor. Abre /campo online, fica sem sinal (context.setOffline), recarrega: a casca vem do service worker, o
// catálogo vem do IndexedDB e o ícone do topo mostra «sem sinal»; ao voltar o sinal, o delta chega sozinho.
// Precisa do BUILD de produção servido (service worker só existe nele): `vite build` + `vite preview` apontando para a API, e
// E2E_PWA_URL com o endereço do preview (o scripts/ci-local.sh faz isso). Sem E2E_PWA_URL, o spec é pulado.

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
// PNG de 1×1 pixel: basta para a miniatura ser gerada pelo servidor
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

/** Itens do catálogo guardados no IndexedDB (leitura direta: o build de produção não expõe os módulos). */
const itensNoAparelho = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<number>((ok) => {
        const o = indexedDB.open("nitrous-campo");
        o.onerror = () => ok(-1);
        o.onsuccess = () => {
          const db = o.result;
          if (!db.objectStoreNames.contains("catalogo")) return ok(-1);
          const c = db.transaction("catalogo").objectStore("catalogo").count();
          c.onsuccess = () => (db.close(), ok(c.result));
          c.onerror = () => ok(-1);
        };
      }),
  );

test.describe.serial("Modo vendedor: PWA e sem sinal (LX-00a)", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let h: Record<string, string>;
  let lojaId = "";
  const produto = `Arroz Offline ${run}`;
  const novo = `Feijão Offline ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    page = await ctx.newPage();
    const sufixo = info.project.name;
    const email = emailUnico("offline", info);
    await cadastrarEmpresa(page, `Offline ${run} ${sufixo}`, email, { nome: "Admin Offline" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const p = await page.request.post("/v1/produtos", { headers: h, data: { nome: produto, custo: "10,00", lojas: [{ loja_id: lojaId, atual: "8" }] } });
    expect(p.ok(), await p.text()).toBeTruthy();
    const f = await page.request.post(`/v1/produtos/${(await p.json()).id}/fotos`, { headers: h, multipart: { arquivo: { name: "arroz.png", mimeType: "image/png", buffer: PNG } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("instalável: manifesto aponta para /campo e o service worker cobre só o /campo", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    const manifesto = await (await page.request.get("/manifest.webmanifest")).json();
    expect(manifesto).toMatchObject({ start_url: "/campo", display: "standalone", theme_color: "#e0531f" });
    expect(manifesto.icons.map((i: { sizes: string }) => i.sizes)).toEqual(expect.arrayContaining(["192x192", "512x512"]));
    await expect(page.locator('link[rel="manifest"]')).toHaveAttribute("href", "/manifest.webmanifest");
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    const escopos = await page.evaluate(async () => ({ campo: !!(await navigator.serviceWorker.getRegistration("/campo")), erp: !!(await navigator.serviceWorker.getRegistration("/clientes")) }));
    expect(escopos).toEqual({ campo: true, erp: false }); // o ERP no computador nunca passa pelo service worker
  });

  test("online: o catálogo sobe para o aparelho e o ícone do topo mostra «sincronizado»", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-atualizar")).toHaveAttribute("data-rede", "online");
    await expect.poll(() => itensNoAparelho(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(1);
    // a miniatura é buscada uma vez (cache-first no service worker)
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(produto);
    await expect(page.getByTestId("campo-produto").filter({ hasText: produto }).locator(".cp-foto img")).toBeVisible();
  });

  test("o service worker guarda a casca e as miniaturas, e NUNCA o JSON da API", async () => {
    const urls = await page.evaluate(async () => {
      const out: Record<string, string[]> = {};
      for (const nome of await caches.keys()) out[nome] = (await (await caches.open(nome)).keys()).map((r) => new URL(r.url).pathname);
      return out;
    });
    const casca = Object.entries(urls).find(([n]) => n.startsWith("nitrous-casca-"))?.[1] ?? [];
    expect(casca).toEqual(expect.arrayContaining(["/index.html", "/manifest.webmanifest"]));
    expect(casca.some((u) => /\/assets\/(Layout|Catalogo)-.*\.js$/.test(u))).toBe(true); // os chunks do /campo
    const todas = Object.values(urls).flat();
    expect(todas.filter((u) => u.startsWith("/v1/") && !u.startsWith("/v1/campo/foto/"))).toEqual([]); // nada de /v1/auth nem JSON
    expect(urls["nitrous-fotos-v1"]?.some((u) => u.startsWith("/v1/campo/foto/"))).toBe(true);
  });

  test("sem sinal: recarregar abre a casca pelo service worker, o catálogo vem do aparelho e o topo avisa", async () => {
    await ctx.setOffline(true);
    const resposta = await page.reload();
    expect(resposta?.fromServiceWorker()).toBe(true);
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect(page.getByTestId("campo-sem-sinal")).toContainText("Sem conexão");
    await expect(page.getByTestId("campo-atualizar")).toHaveAttribute("data-rede", "offline");
    // o catálogo e a miniatura saem do IndexedDB e do cache do service worker
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill("arroz offline");
    const linha = page.getByTestId("campo-produto").filter({ hasText: produto });
    await expect(linha).toHaveCount(1);
    await expect(linha.locator(".cp-foto img")).toBeVisible();
    // montar pedido continua funcionando
    await linha.getByRole("button", { name: `Adicionar ${produto}` }).click();
    if (noCelular(page)) await expect(rodapeDoPedido(page)).toContainText("1 item");
    else await expect(page.getByTestId("campo-barra-itens")).toHaveText("1 item · 1 un");
    // tocar no ícone explica, sem travar
    await page.getByTestId("campo-atualizar").click();
    await expect(page.getByText(/Sem conexão: usando o catálogo de \d\d:\d\d/)).toBeVisible();
  });

  test("volta o sinal: o delta chega sozinho (com `desde`) e o produto novo aparece", async () => {
    // cria o produto novo por fora do navegador (que está sem sinal)
    const api = await playwrightRequest.newContext({ baseURL: PWA });
    const criado = await api.post("/v1/produtos", { headers: h, data: { nome: novo, custo: "10,00", lojas: [{ loja_id: lojaId, atual: "3" }] } });
    expect(criado.ok(), await criado.text()).toBeTruthy();
    await api.dispose();
    const pedidos: string[] = [];
    page.on("request", (r) => r.url().includes("/v1/campo/catalogo") && pedidos.push(r.url()));
    await ctx.setOffline(false);
    await expect(page.getByTestId("campo-atualizar")).toHaveAttribute("data-rede", "online", { timeout: 20_000 });
    await expect.poll(() => pedidos.some((u) => u.includes("desde=")), { timeout: 20_000 }).toBe(true);
    await expect(page.getByTestId("campo-sem-sinal")).toHaveCount(0);
    // o pedido que estava em andamento sobreviveu ao ciclo
    if (noCelular(page)) await expect(rodapeDoPedido(page)).toContainText("1 item");
    else await expect(page.getByTestId("campo-barra-itens")).toHaveText("1 item · 1 un");
    await expect.poll(() => itensNoAparelho(page)).toBeGreaterThanOrEqual(2);
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill("feijao offline");
    await expect(page.getByTestId("campo-produto").filter({ hasText: novo })).toHaveCount(1);
  });

  test("o ERP continua sem service worker (computador, regra 11)", async () => {
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    expect(await page.evaluate(() => navigator.serviceWorker.controller === null)).toBe(true);
  });

  test.use({ serviceWorkers: "allow" });
});
