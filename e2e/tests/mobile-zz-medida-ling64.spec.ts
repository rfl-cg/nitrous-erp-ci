// api:ok medição temporária da LING-64 (não entra no branch do pacote)
// data-real-arquivo: medição temporária, os registros são criados e lidos no mesmo dia
import { pathToFileURL } from "node:url";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiUrl } from "./api-url";
import { API_BASE as base } from "./helpers/ambiente";
import { caminhoDoRepo, lerDoRepo } from "./helpers/arquivos";
import { entrar, SENHA } from "./helpers/empresa";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { proximoCodigoTOTP } from "./helpers/totp";
import { TEMPO } from "./helpers/tempos";

const run = Date.now().toString(36);
const CONSOLE = process.env.E2E_CONSOLE_URL ?? "http://localhost:5174";
const GRUPOS = [
  { toque: false, larguras: [1920, 1366] },
  { toque: true, larguras: [1180, 1024, 820, 390, 360] },
];
/** Telas fotografadas (antes e depois): rota → larguras; `escuro` fotografa também no tema escuro. */
const FOTOS: Record<string, string> = {
  "/vendas": "vendas",
  "/financeiro/contas-a-receber": "contas-a-receber",
  "/estoque/compras-produtos": "compras",
  "/configuracoes": "configuracoes",
  "/campo": "modo-vendedor",
  "console:Visão geral": "console-visao-geral",
};
const FORA = /^\/(login|cadastro|cancelar-troca-email|confirmar-email|a|esqueci-senha|redefinir-senha|status|oauth|contador|suporte-entrar|imprimir)(\/|$)|\$token|^\/\$$/;

const medir = (page: Page, largura: number) =>
  page.evaluate((largura) => {
    const achados: string[] = [];
    const alvos = ".btn, button, [role=tab], .tabs a, .tabs button, .seg button, th, .chip, .tag, .pill, .crm-pill, .cfg-tag, .emb-tag, .fchip, h1, h2, h3, label > span, nav a, nav button";
    const visivel = (el: Element) => (el as HTMLElement).checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !el.closest("[inert], [aria-hidden=true]");
    const classe = (el: Element) => `${el.tagName.toLowerCase()}${typeof el.className === "string" && el.className ? "." + el.className.split(" ")[0] : ""}`;
    for (const el of document.querySelectorAll<HTMLElement>(alvos)) {
      if (!visivel(el)) continue;
      const caixa = el.getBoundingClientRect();
      if (caixa.width <= 1 || caixa.height <= 1) continue;
      const texto = (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 60);
      if (!texto) continue;
      const passo = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let no = passo.nextNode(); no; no = passo.nextNode()) {
        const t = no.textContent!.trim();
        const pai = no.parentElement!;
        if (!t || !visivel(pai)) continue;
        const faixa = document.createRange();
        faixa.selectNodeContents(no);
        const rs = Array.from(faixa.getClientRects()).filter((r) => r.width > 1);
        if (new Set(rs.map((r) => Math.round(r.top / 4))).size > 1) achados.push(`quebrado <${classe(el)}> "${t.slice(0, 60)}"`);
        // corte: o texto passa da caixa de um ancestral que esconde (reticências ou hidden), ou sai do próprio controle
        for (let p: HTMLElement | null = pai; p && p !== el.parentElement?.parentElement; p = p.parentElement) {
          const s = getComputedStyle(p);
          if (s.overflowX === "auto" || s.overflowX === "scroll") break;
          if (s.overflowX !== "visible" && p.clientWidth > 1 && p.scrollWidth > p.clientWidth + 1) { achados.push(`cortado <${classe(el)}> "${t.slice(0, 60)}"`); break; }
        }
        if (el.matches("button, .btn, [role=tab], .tabs a, .chip, .tag, .pill") && rs.some((r) => r.left < caixa.left - 1.5 || r.right > caixa.right + 1.5) && getComputedStyle(pai).position !== "absolute")
          achados.push(`sai <${classe(el)}> "${t.slice(0, 60)}"`);
      }
    }
    // controles fora da janela sem contêiner que role
    for (const el of document.querySelectorAll<HTMLElement>("button, a.btn, [role=tab]")) {
      if (!visivel(el)) continue;
      const r = el.getBoundingClientRect();
      if (r.width <= 1 || (r.right <= largura + 1 && r.left >= -1)) continue;
      let rola = false;
      for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) if (getComputedStyle(p).overflowX !== "visible") { rola = true; break; }
      if (!rola) achados.push(`fora da janela <${classe(el)}> "${(el.textContent || "").trim().slice(0, 60)}"`);
    }
    return [...new Set(achados)];
  }, largura);

const achados: string[] = [];
const falhas: string[] = [];

async function conferir(page: Page, nome: string, larguras: number[]) {
  for (let k = 0; k < larguras.length; k++) {
    const largura = larguras[k]!;
    await page.setViewportSize({ width: largura, height: largura >= 1366 ? 800 : 900 });
    await semEsqueleto(page).catch(() => {});
    await assentar(page);
    achados.push(...[...(await medirLayout(page, { minimo: 0 })), ...(await medir(page, largura))].map((a) => `${nome}\t${largura}\t${a}`));
    const foto = FOTOS[nome];
    if (foto && (largura === 1366 || largura === 390)) {
      for (const tema of ["light", "dark"] as const) {
        await aplicarTema(page, tema);
        await test.info().attach(`foto-${foto}-${largura}-${tema}.png`, { body: await page.screenshot(), contentType: "image/png" });
      }
      await aplicarTema(page, "light");
    }
  }
}

test.describe("medida LING-64", () => {
  let requisicoes: APIRequestContext;

  test("erp e modo vendedor", async ({ browser, playwright }) => {
    test.setTimeout(TEMPO.outro(45 * 60_000));
    const info = test.info();
    requisicoes = await playwright.request.newContext({ baseURL: info.project.use.baseURL });
    const api = await empresaPorApi(requisicoes, { prefixo: "medida-ling", empresa: `Medida ${run}`, nome: "Admin Medida", base }, info);
    await api.chamar("POST", "/dados-exemplo/carregar", {});
    const primeiro = async (caminho: string) => {
      const r = await api.get(caminho).catch(() => []);
      return ((r.items ?? r) as { id: string }[])[0]?.id;
    };
    const tenta = async (corpo: () => Promise<{ id: string }>) => { try { return (await corpo()).id; } catch { return undefined; } };
    const lojaId = await primeiro("/lojas");
    const ids: Record<string, string | undefined> = {};
    ids.cliente = await primeiro("/clientes");
    ids.fornecedor = await primeiro("/fornecedores");
    ids.funcionario = await primeiro("/funcionarios");
    ids.produto = await primeiro("/produtos");
    ids.venda = await primeiro("/vendas");
    ids.pagar = await primeiro("/financeiro/contas-a-pagar");
    ids.receber = await primeiro("/financeiro/contas-a-receber");
    ids.condicao = await primeiro("/financeiro/condicoes-pagamento");
    ids.transportadora = await tenta(() => api.chamar("POST", "/transportadoras", { tipo_pessoa: "PJ", nome: `Transportadora ${run}` }));
    ids.servico = await tenta(() => api.chamar("POST", "/servicos", { nome: `Serviço ${run}`, valor_venda: "50", lojas: [{ loja_id: lojaId }] }));
    ids.orcamento = await tenta(() => api.chamar("POST", "/orcamentos", { cliente_id: ids.cliente, data: hoje(), itens: [{ item_id: ids.produto, quantidade: "2" }] }));
    ids.compra = await tenta(() => api.chamar("POST", "/compras-produtos", { fornecedor_id: ids.fornecedor, data_emissao: hoje(), itens: [{ item_id: ids.produto, quantidade: "1", custo_unit: "10" }] }));
    ids.contagem = await tenta(() => api.chamar("POST", "/contagens", { nome: `Contagem ${run}` }));

    const porParametro: [RegExp, string | undefined][] = [
      [/^\/cadastros\/clientes\//, ids.cliente], [/^\/cadastros\/fornecedores\//, ids.fornecedor], [/^\/cadastros\/transportadoras\//, ids.transportadora],
      [/^\/cadastros\/funcionarios\//, ids.funcionario], [/^\/itens\/produtos\//, ids.produto], [/^\/itens\/servicos\//, ids.servico],
      [/^\/vendas\/\$id/, ids.venda], [/^\/orcamentos\/\$id/, ids.orcamento], [/^\/financeiro\/contas-a-pagar\//, ids.pagar],
      [/^\/financeiro\/contas-a-receber\//, ids.receber], [/^\/estoque\/compras-produtos\//, ids.compra], [/^\/estoque\/contagens\//, ids.contagem],
      [/^\/configuracoes\/condicoes-pagamento\//, ids.condicao],
    ];
    const leitor = (await import(pathToFileURL(caminhoDoRepo("scripts", "cobertura-rotas.mjs")).href)) as { rotasDoRouter: (src: string) => { caminho: string; redirect: boolean }[] };
    const rotas: string[] = [];
    for (const { caminho, redirect } of leitor.rotasDoRouter(lerDoRepo("apps", "web", "src", "router.tsx"))) {
      if (redirect || FORA.test(caminho)) continue;
      if (!caminho.includes("$")) rotas.push(caminho);
      else {
        const id = porParametro.find(([re]) => re.test(caminho))?.[1];
        if (id) rotas.push(caminho.replace(/\$id\b/, id));
      }
    }
    const catalogo = (await api.get("/relatorios")) as { id: string; grupo: string }[];
    for (const grupo of new Set(catalogo.map((r) => r.grupo))) rotas.push(`/relatorios/${grupo}`);
    // um relatório por grupo basta: a moldura é a mesma
    for (const r of catalogo.filter((r, i) => catalogo.findIndex((o) => o.grupo === r.grupo) === i)) rotas.push(`/relatorios/${r.grupo}/${r.id}`);
    console.log(`medida: ${rotas.length} rotas`);

    for (const grupo of GRUPOS) {
      const contexto = await browser.newContext({ viewport: { width: grupo.larguras[0]!, height: 800 }, hasTouch: grupo.toque, isMobile: grupo.toque, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
      const page = await contexto.newPage();
      await entrar(page, api.email, { aguardarSaida: true });
      await fazerDepois(page).catch(() => {});
      for (const rota of rotas) {
        try {
          await page.setViewportSize({ width: grupo.larguras[0]!, height: 800 });
          await page.goto(rota);
          await expect(page.locator("main, .asst, .cfg, .campo").first()).toBeVisible({ timeout: 15_000 });
          await conferir(page, rota, grupo.larguras);
        } catch (e) {
          falhas.push(`${rota}\t${grupo.larguras[0]}\t${String(e).split("\n")[0]}`);
        }
      }
      await contexto.close();
    }
    await requisicoes.dispose();
  });

  test("console", async ({ browser, page, request }) => {
    test.setTimeout(TEMPO.outro(15 * 60_000));
    const info = test.info();
    const API = await apiUrl(request);
    const email = `dono.${info.project.name}@nitrous.test`;
    const r = await cadastrarConfirmado(request, API + "/v1/auth/cadastro?modo=token", { data: { empresa: `Dono ${run}`, nome: "Admin Dono", email, senha: SENHA } });
    expect(r.ok(), await r.text()).toBeTruthy();
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const ini = await request.post(API + "/v1/auth/2fa/iniciar", { headers: h, data: {} });
    const segredo = (await ini.json()).segredo as string;
    await request.post(API + "/v1/auth/2fa/ativar", { headers: h, data: { codigo: await proximoCodigoTOTP(page, segredo) } });
    for (const grupo of GRUPOS) {
      const contexto = await browser.newContext({ viewport: { width: grupo.larguras[0]!, height: 800 }, hasTouch: grupo.toque, isMobile: grupo.toque, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
      const p = await contexto.newPage();
      await p.goto(CONSOLE + "/");
      await p.getByLabel("E-mail").fill(email);
      await p.getByLabel("Senha").fill(SENHA);
      await p.getByRole("button", { name: "Continuar" }).click();
      const caixas = p.getByRole("textbox", { name: /Dígito/ });
      await expect(caixas.first()).toBeVisible();
      const codigo = await proximoCodigoTOTP(p, segredo);
      for (let i = 0; i < 6; i++) await caixas.nth(i).fill(codigo[i]!);
      await p.getByRole("button", { name: /Verificar/ }).click();
      await expect(p.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
      const nav = p.getByRole("navigation", { name: "Seções do console" });
      const menu = p.getByRole("button", { name: "Abrir menu" });
      if (await menu.isVisible()) await menu.click();
      const destinos = await nav.getByRole("link").evaluateAll((as) => as.map((a) => [a.getAttribute("href")!, (a.textContent || "").trim().replace(/\d+$/, "")]));
      for (const [href, nome] of destinos) {
        try {
          await p.setViewportSize({ width: grupo.larguras[0]!, height: 800 });
          await p.evaluate((u) => { history.pushState({}, "", u); window.dispatchEvent(new PopStateEvent("popstate")); }, href!);
          await expect(p.locator("main h1").first()).toBeVisible({ timeout: 15_000 });
          await conferir(p, `console:${nome}`, grupo.larguras);
        } catch (e) {
          falhas.push(`console:${nome}\t${grupo.larguras[0]}\t${String(e).split("\n")[0]}`);
        }
      }
      await contexto.close();
    }
  });

  // falha de propósito: o espelho só envia o relatório (com o anexo e as fotos) quando há falha
  test.afterEach(async () => {
    await test.info().attach("medida.txt", { body: Buffer.from([...achados, "--- falhas", ...falhas].join("\n")), contentType: "text/plain" });
    console.log(`MEDIDA-INICIO\n${achados.join("\n")}\n--- falhas\n${falhas.join("\n")}\nMEDIDA-FIM`);
    expect(true, "medição concluída (falha proposital para publicar o relatório)").toBe(false);
  });
});
