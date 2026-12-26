// toque:ok sonda de revisão (não vai para o repositório)
// data-real-arquivo: sonda de revisão
import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { medirLayout } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

const diz = (nome: string, v: unknown) => console.log(`SONDA ${nome}: ${JSON.stringify(v)}`);
const zoomDe = (p: Page) => p.evaluate(() => Number(document.documentElement.dataset.zoom || 100));

/** Dinheiro ou texto de botão/aba partido em mais de uma linha. */
const partidos = (page: Page) =>
  page.evaluate(() => {
    const achados: string[] = [];
    const passo = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let no = passo.nextNode(); no; no = passo.nextNode()) {
      const t = no.textContent!.trim();
      const el = no.parentElement!;
      const dinheiro = /R\$\s?-?[\d.]+,\d\d/.test(t);
      const botao = !!el.closest(".btn, [role=tab], .tabs a, .seg button");
      if (!t || !(dinheiro || botao) || !el.checkVisibility({ visibilityProperty: true })) continue;
      const f = document.createRange();
      f.selectNodeContents(no);
      if (new Set([...f.getClientRects()].filter((r) => r.width > 1).map((r) => Math.round(r.top))).size > 1) achados.push(`partido: "${t.slice(0, 40)}" em .${el.className}`);
    }
    return [...new Set(achados)];
  });

test("pior caso a 100% e 125%", async ({ browser, playwright }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  const req = await playwright.request.newContext({ baseURL: info.project.use.baseURL });
  const api = await empresaPorApi(req, { prefixo: "rev62s", empresa: "Comércio e Distribuidora de Materiais de Construção Wiśniewska-Kowalczyk", nome: "Bartolomeu Fitzgerald de Albuquerque Montenegro Filho", base }, info);
  await api.chamar("POST", "/dados-exemplo/carregar", {});
  const loja = ((await api.get("/lojas")) as { id: string }[])[0]!.id;
  const cliente = (await api.chamar("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Cooperativa Agroindustrial dos Produtores do Vale do São Francisco Ltda", razao_social: "Cooperativa Agroindustrial dos Produtores do Vale do São Francisco e Região Metropolitana Ltda", email: "financeiro.contas.a.receber.cooperativa.agroindustrial@vale-do-sao-francisco.nitrous.test" })) as { id: string };
  const produto = (await api.chamar("POST", "/produtos", { nome: "Argamassa colante AC-III cinza para porcelanato de grande formato, saco reforçado de 20 kg", custo: "9999999,00", lojas: [{ loja_id: loja, atual: "999999" }] })) as { id: string };
  const sits = (await api.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const concretizada = sits.find((s) => s.nome === "Concretizada" && s.etapa !== "orcamento")!.id;
  const venda = (await api.chamar("POST", "/vendas", { cliente_id: cliente.id, data: hoje(), situacao_id: concretizada, itens: [{ item_id: produto.id, quantidade: "9999", valor_unit: "98765,43" }] })) as { id: string };

  const ctx = await browser.newContext({ viewport: { width: 1920, height: 1080 }, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  const page = await ctx.newPage();
  await entrar(page, api.email, { aguardarSaida: true });
  await fazerDepois(page);
  const rotas = ["/", "/vendas", `/vendas/${venda.id}`, `/vendas/${venda.id}/editar`, "/cadastros/clientes", "/itens/produtos", "/financeiro/contas-a-receber", "/estoque/compras-produtos", "/agenda"];
  const achar = async (pct: number) => {
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: pct });
    const r: Record<string, string[]> = {};
    for (const rota of rotas) {
      await page.goto(rota);
      await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(pct);
      await expect(page.locator("main, .asst, .cfg").first()).toBeVisible();
      await semEsqueleto(page);
      await assentar(page);
      // sem as coordenadas: só o que quebrou
      r[rota] = [...(await medirLayout(page, { minimo: 0 })), ...(await partidos(page))].map((x) => x.replace(/ \((esquerda|texto|direita).*$/, ""));
      await info.attach(`pior${pct}-${rota.replace(/\W+/g, "-")}.png`, { body: await page.screenshot(), contentType: "image/png" });
    }
    return r;
  };
  const a = await achar(100);
  const b = await achar(125);
  for (const rota of rotas) diz(`pior ${rota.replace(venda.id, "ID")}`, { a100: a[rota]!.slice(0, 6), novosA125: b[rota]!.filter((x) => !a[rota]!.includes(x)).slice(0, 8) });
  await ctx.close();
  await req.dispose();
});
