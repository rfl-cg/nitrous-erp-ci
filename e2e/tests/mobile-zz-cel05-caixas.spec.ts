import { test, expect } from "@playwright/test";
import { montarPedido } from "./helpers/pedido-passos";
import { TEMPO } from "./helpers/tempos";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { cadastrarEmpresa, emailsUnicos, apiLogada, entrar } from "./helpers/empresa";

// TEMPORÁRIO (CEL-05): caixas de cada elemento no computador e no tablet, para comparar com o lote. Não vai para o branch.
const TAMANHOS = [
  { w: 1920, h: 1080, toque: false },
  { w: 1366, h: 768, toque: false },
  { w: 1180, h: 820, toque: true },
  { w: 1024, h: 768, toque: true },
  { w: 820, h: 1180, toque: true },
];
const TELAS = ["/campo", "/campo/pedido", "/campo/revisar", "/campo/rascunhos", "/vendas/novo", "/orcamentos/novo"];

test("caixas do computador e do tablet", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(600_000));
  const emails = emailsUnicos("cx", info);
  const prep = await browser.newContext({ locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  const p0 = await prep.newPage();
  await cadastrarEmpresa(p0, "Empresa Caixas", emails("admin"), { nome: "Admin Caixas" });
  const { get, post } = await apiLogada(p0.request, emails("admin"));
  const lojaId = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  await post("/produtos", { nome: "Arroz Caixas", custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Caixas", documento: "52998224725" });
  await prep.close();

  for (const t of TAMANHOS) {
    const ctx = await browser.newContext({ locale: "pt-BR", timezoneId: "America/Sao_Paulo", viewport: { width: t.w, height: t.h }, hasTouch: t.toque, isMobile: t.toque && t.w !== 1024 });
    const page = await ctx.newPage();
    // uma sessão por janela: o token de renovação gira, e repetir o mesmo encerra a sessão
    await entrar(page, emails("admin"), { aguardarSaida: true });
    await montarPedido(page, "Cliente Caixas", "Arroz Caixas");
    for (const tela of TELAS) {
      await page.goto(tela);
      await expect(page.locator("main, .campo").first()).toBeVisible();
      await semEsqueleto(page);
      await expect(page.locator(".spinner")).toHaveCount(0);
      // duas leituras iguais seguidas: os dados assíncronos (ficha, conferência) já chegaram
      let anterior = "";
      await expect.poll(async () => {
        await assentar(page);
        const agora = await page.evaluate(() => document.body.innerText);
        const igual = agora === anterior;
        anterior = agora;
        return igual;
      }, { intervals: [1000], timeout: 30_000 }).toBe(true);
      const caixas = await page.evaluate(() =>
        [...document.querySelectorAll<HTMLElement>("body *")].flatMap((el) => {
          const r = el.getBoundingClientRect();
          if (!r.width || !r.height || getComputedStyle(el).visibility === "hidden" || el.closest("svg *, .toasts, .toast")) return [];
          const classe = typeof el.className === "string" ? el.className.trim().replace(/\s+/g, ".") : "";
          return [`${el.tagName.toLowerCase()}.${classe} ${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)}x${Math.round(r.height)}`];
        }),
      );
      console.log(`CAIXAS|${t.w}|${tela}|${JSON.stringify(caixas)}`);
    }
    await ctx.close();
  }
});
