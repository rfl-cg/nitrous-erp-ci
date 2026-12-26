import { expect, test, type Locator, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão (não vai para o pacote): onde o foco cai depois de cada fechamento da faixa, o Esc da busca e o painel a 100%.

const dorme = (page: Page, ms = 800) => page.evaluate((m) => new Promise((ok) => setTimeout(ok, m)), ms);
const estado = (page: Page) =>
  page.evaluate(() => {
    const a = document.activeElement as HTMLElement | null;
    const foco = !a ? "null" : a === document.body ? "body"
      : `${a.tagName.toLowerCase()}${a.dataset.testid ? "#" + a.dataset.testid : ""}.${String(a.className).trim().split(/\s+/).join(".")}[${(a.getAttribute("aria-label") ?? a.textContent ?? "").trim().slice(0, 30)}]${a.closest("[inert]") ? " INERT" : ""}${a.getClientRects().length && getComputedStyle(a).visibility !== "hidden" ? "" : " HIDDEN"}`;
    const visivel = (e: Element) => e.getClientRects().length > 0 && getComputedStyle(e).visibility !== "hidden" && !e.closest("[inert]");
    return { faixa: document.querySelectorAll(".pop.faixa.open").length, foco, url: location.pathname, dialogos: [...document.querySelectorAll("[role=dialog]")].filter(visivel).map((e) => e.getAttribute("aria-label") ?? "dialog") };
  });

test("sonda: foco depois de fechar a faixa e a busca", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const perfil = info.project.name;
  const api = await empresaPorApi(request, { prefixo: "sonda", empresa: "Alfa Sonda", nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: "Beta Sonda" });
  await entrar(page, api.email, { aguardarSaida: true });

  const botao = page.getByTestId("loja-atual");
  const faixa = page.locator(".pop.faixa.open");
  const log = async (passo: string) => {
    await dorme(page);
    console.log(`PROBE ${perfil} | ${passo} | ${JSON.stringify(await estado(page))}`);
  };
  const usar = async (l: Locator) => {
    if (toque) await l.tap({ timeout: 4000 });
    else await l.click({ timeout: 4000 });
  };
  const passo = async (nome: string, corpo: () => Promise<void>) => {
    try {
      await page.goto("/");
      await expect(botao).toBeVisible();
      await dorme(page, 1500);
      await corpo();
    } catch (e) {
      console.log(`PROBE ${perfil} | ${nome} | ERRO ${String((e as Error).message).split("\n").slice(0, 3).join(" / ")}`);
    }
  };
  const abrir = async () => {
    await usar(botao);
    await expect(faixa).toHaveCount(1);
    await dorme(page, 400);
  };
  const outros: [string, Locator][] = [
    ["busca", page.getByTestId("busca-global")],
    ["sino", page.getByTestId("sino")],
    ["assistente", page.getByTestId("assistente-ia")],
    ["ajuda", page.locator(".top-right").getByRole("button", { name: "Ajuda" })],
    ["conta", page.getByTestId("menu-conta")],
    ...(toque ? [["menu", page.getByTestId("menu-gaveta")] as [string, Locator]] : []),
  ];
  for (const [nome, alvo] of outros) {
    await passo(nome, async () => {
      if (!(await alvo.isVisible())) return console.log(`PROBE ${perfil} | ${nome} | ausente`);
      await abrir();
      await usar(alvo);
      await log(`${nome}: aberto`);
      await page.keyboard.press("Escape");
      await log(`${nome}: depois do 1o Esc`);
      await page.keyboard.press("Escape");
      await log(`${nome}: depois do 2o Esc`);
    });
  }
  await passo("Esc", async () => { await abrir(); await log("faixa aberta"); await page.keyboard.press("Escape"); await log("Esc"); });
  await passo("botao", async () => { await abrir(); await usar(botao); await log("botao da loja fecha"); });
  await passo("fora", async () => {
    await abrir();
    const j = page.viewportSize()!;
    if (toque) await page.touchscreen.tap(j.width / 2, j.height - 8);
    else await page.mouse.click(j.width / 2, j.height - 8);
    await log("toque/clique fora");
  });
  await passo("tab", async () => { await abrir(); await page.keyboard.press("Tab"); await log("Tab 1"); await page.keyboard.press("Tab"); await log("Tab 2"); });
  await passo("shift-tab", async () => { await abrir(); await page.keyboard.press("Shift+Tab"); await log("Shift+Tab 1"); });
  await passo("ctrlk", async () => {
    await abrir();
    await page.keyboard.press("Control+k");
    await log("Ctrl K");
    await page.keyboard.press("Escape");
    await log("Ctrl K + Esc");
  });
  await passo("ctrlj", async () => { await abrir(); await page.keyboard.press("Control+j"); await log("Ctrl J"); await page.keyboard.press("Control+j"); await log("Ctrl J de novo"); });
  await passo("voltar", async () => {
    await page.goto("/itens/produtos");
    await expect(botao).toBeVisible();
    await dorme(page, 1500);
    await abrir();
    await page.goBack();
    await log("Voltar (partindo de /itens/produtos)");
  });
  await passo("rota", async () => {
    await page.goto("/itens/produtos");
    await expect(botao).toBeVisible();
    await dorme(page, 1500);
    await page.goto("/");
    await expect(botao).toBeVisible();
    await dorme(page, 1500);
    await abrir();
    // navegação feita pelo código, como um atalho de tela faria
    await page.evaluate(() => { history.back(); });
    await log("history.back com a faixa aberta");
  });

  // o Esc da busca fora da faixa: o foco volta a quem abriu; escolher um resultado não o puxa de volta
  const campo = page.getByRole("textbox", { name: "Busca global" });
  const atalho = async () => { await page.keyboard.press("Control+k"); await expect(campo).toBeFocused({ timeout: 6000 }); };
  const ajuda = page.locator(".top-right").getByRole("button", { name: "Ajuda" });
  await passo("paleta-botao", async () => { await ajuda.focus(); await atalho(); await page.keyboard.press("Escape"); await log("paleta: Ajuda focada, Ctrl K, Esc"); });
  await passo("paleta-body", async () => { await page.evaluate(() => (document.activeElement as HTMLElement)?.blur()); await atalho(); await page.keyboard.press("Escape"); await log("paleta: body, Ctrl K, Esc"); });
  await passo("paleta-rota", async () => {
    await ajuda.focus();
    await atalho();
    await campo.fill("Produtos");
    await dorme(page, 600);
    await page.keyboard.press("Enter");
    await log("paleta: escolhe Produtos");
  });
  await passo("paleta-novo", async () => {
    await ajuda.focus();
    await atalho();
    await campo.fill("Novo cliente");
    await dorme(page, 600);
    await page.keyboard.press("Enter");
    await log("paleta: escolhe Novo cliente");
  });
  await passo("paleta-reportar", async () => {
    await ajuda.focus();
    await atalho();
    await campo.fill("Reportar");
    await dorme(page, 600);
    await page.keyboard.press("Enter");
    await log("paleta: escolhe Reportar");
  });
  await passo("paleta-rapida", async () => {
    await ajuda.focus();
    await page.keyboard.press("Control+k");
    await page.keyboard.press("Escape");
    await log("paleta: Ctrl K e Esc imediato");
    await page.keyboard.type("x");
    await log("paleta: depois de digitar x");
  });
  await passo("paleta-botao-toque", async () => {
    await usar(page.getByTestId("busca-global"));
    await dorme(page);
    await page.keyboard.press("Escape");
    await log("paleta: botao da busca, Esc");
  });
});

test("sonda: painel a 100% é o mesmo com e sem a regra nova", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondapn", empresa: "Alfa Painel Sonda", nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: "Beta Sonda" });
  await entrar(page, api.email, { aguardarSaida: true });
  await expect(page.locator(".painel .pn-filtros").first()).toBeVisible();
  await dorme(page, 3000);
  const medir = () =>
    page.evaluate(() =>
      [...document.querySelectorAll(".painel :is(.pn-layoutbar, .pn-filtros), .painel :is(.pn-layoutbar, .pn-filtros) *, header.top > *")]
        .filter((e) => e.getClientRects().length)
        .map((e) => {
          const r = e.getBoundingClientRect();
          return `${e.tagName}.${e.getAttribute("class") ?? ""} ${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)},${Math.round(r.height)}`;
        }),
    );
  const com = await medir();
  const mexidas = await page.evaluate(() => {
    let n = 0;
    const andar = (regras: CSSRuleList) => {
      for (const r of Array.from(regras)) {
        if (r instanceof CSSStyleRule) {
          if (/\.pn-filtros/.test(r.selectorText) && /\.pn-(lbl|sel)/.test(r.selectorText) && /\.pn-layoutbar/.test(r.selectorText)) {
            r.selectorText = r.selectorText.replace(/,\s*\.pn-filtros/g, "");
            n++;
          }
        } else if ("cssRules" in r) andar((r as CSSGroupingRule).cssRules);
      }
    };
    for (const s of Array.from(document.styleSheets)) andar(s.cssRules);
    return n;
  });
  await dorme(page, 500);
  const sem = await medir();
  const difs = com.map((c, i) => (c === sem[i] ? null : `${c} => ${sem[i]}`)).filter(Boolean);
  console.log(`PROBE ${info.project.name} | painel 100% | regras mexidas ${mexidas}, caixas ${com.length}/${sem.length}, diferentes ${difs.length} ${JSON.stringify(difs.slice(0, 8))}`);
});
