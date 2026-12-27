import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

// PROVA DE REVISÃO (não vai para o origin): mede onde a lista abre no toque, com a tela inteira e com a altura que sobra com o teclado.
const nota = (...p: unknown[]) => console.log("PROVA", ...p);
const pausa = (page: Page, ms: number) => page.evaluate((m) => new Promise((r) => setTimeout(r, m)), ms);

async function preparar(page: Page, request: APIRequestContext, info: TestInfo) {
  const e = await empresaPorApi(request, { prefixo: "prova.barra", empresa: "Loja da Prova", nome: "Revisora" }, info);
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  for (let i = 1; i <= 6; i++) {
    await e.post("/clientes", { tipo_pessoa: "PF", nome: `Mercado Número ${i}` });
    await e.post("/produtos", { nome: `Mercadoria ${i}`, unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, atual: "5" }] });
    await e.post("/financeiro/contas-a-receber", {
      descricao: `Mercado mensal ${i}`, competencia: "2026-01-10", vencimento: "2026-01-10", valor: "300,00",
      plano_conta_id: await planoDeContas(e, "receita"), forma_pagamento_id: await formaDePagamento(e, "boleto"), conta_bancaria_id: await contaBancaria(e),
    });
  }
  await entrar(page, e.email, { aguardarSaida: true });
  return e;
}

const medir = (page: Page) =>
  page.evaluate(() => {
    const lista = document.querySelector<HTMLElement>(".lista.lista-sugestoes");
    const barra = lista?.closest<HTMLElement>(".toolbar") ?? document.querySelector<HTMLElement>(".toolbar");
    const campo = barra?.querySelector("input");
    const r = (el?: Element | null) => (el ? [Math.round(el.getBoundingClientRect().top), Math.round(el.getBoundingClientRect().bottom)] : null);
    const vh = window.visualViewport?.height ?? innerHeight;
    const opcoes = [...(lista?.querySelectorAll('[role="option"]') ?? [])];
    const tocaveis = opcoes.filter((o) => {
      const b = o.getBoundingClientRect();
      const no = document.elementFromPoint(b.left + 20, b.top + b.height / 2);
      return !!no && o.contains(no);
    }).length;
    return JSON.stringify({ tela: [innerWidth, Math.round(vh)], barra: r(barra), campo: r(campo), lista: r(lista), lado: lista?.dataset.lado ?? "abaixo", opcoes: opcoes.length, opcoesTocaveis: tocaveis, rolagem: Math.round(document.scrollingElement!.scrollTop) });
  });

test("prova: onde a lista abre no toque, com a barra de filtros quebrada em linhas", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 2);
  await preparar(page, request, info);
  const inteira = page.viewportSize()!;
  for (const [nome, rota] of [["clientes", "/cadastros/clientes"], ["produtos", "/itens/produtos"], ["receber", "/financeiro/contas-a-receber"]]) {
    for (const [tela, altura] of [["inteira", inteira.height], ["teclado", Math.round(inteira.height * 0.55)]] as const) {
      await page.setViewportSize(inteira);
      await page.goto(rota!);
      const campo = page.locator(".toolbar .filter-input input").first();
      await expect(campo).toBeVisible();
      await campo.click();
      await page.setViewportSize({ width: inteira.width, height: altura });
      await campo.pressSequentially("merca");
      const ok = await page.locator(".lista.lista-sugestoes [role=option]").first().waitFor({ state: "attached", timeout: 8000 }).then(() => true, () => false);
      await pausa(page, 1200);
      nota(info.project.name, nome, tela, ok ? await medir(page) : "sem sugestões");
    }
  }
});
