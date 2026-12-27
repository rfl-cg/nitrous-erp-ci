import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// SONDA TEMPORÁRIA do SUG-65 (não vai para o origin): registra quem rola a página e como a barra e a lista se movem em Produtos.
test("sonda: lista de sugestões de Produtos no toque", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 2);
  const e = await empresaPorApi(request, { prefixo: "sonda.sug", empresa: "Loja da Sonda", nome: "Sonda" }, info);
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  for (let i = 1; i <= 6; i++) await e.post("/produtos", { nome: `Mercadoria ${i}`, unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, atual: "5" }] });
  await entrar(page, e.email, { aguardarSaida: true });
  await page.addInitScript(() => {
    const w = window as unknown as { __log: string[] };
    w.__log = [];
    const estado = () => {
      const l = document.querySelector<HTMLElement>(".lista.lista-sugestoes");
      const t = document.querySelector<HTMLElement>(".toolbar");
      const antes = t ? [...t.parentElement!.children].slice(0, [...t.parentElement!.children].indexOf(t)).map((c) => `${String((c as HTMLElement).className).split(" ")[0]}=${Math.round(c.getBoundingClientRect().height)}`) : [];
      const r = l?.getBoundingClientRect();
      return JSON.stringify({ y: Math.round(document.scrollingElement!.scrollTop), sh: document.scrollingElement!.scrollHeight, vh: Math.round(window.visualViewport?.height ?? 0), barra: t ? Math.round(t.getBoundingClientRect().top) : null, lista: r ? [Math.round(r.top), Math.round(r.bottom)] : null, max: l?.style.maxHeight ?? null, lado: l?.dataset.lado ?? null, antes });
    };
    const original = window.scrollBy.bind(window);
    window.scrollBy = ((...a: unknown[]) => {
      const de = estado();
      original(...(a as [ScrollToOptions]));
      w.__log.push(`scrollBy ${JSON.stringify(a)} antes=${de} depois=${estado()} pilha=${new Error().stack?.split("\n").slice(2, 5).map((s) => s.trim().replace(/https?:\/\/[^/]+/, "")).join(" < ")}`);
    }) as typeof window.scrollBy;
    let ultimo = "";
    const quadro = () => {
      const s = document.body ? estado() : "";
      if (s !== ultimo) w.__log.push(`${Math.round(performance.now())} ${(ultimo = s)}`);
      requestAnimationFrame(quadro);
    };
    requestAnimationFrame(quadro);
  });
  const inteira = page.viewportSize()!;
  for (const [tela, altura] of [["teclado", Math.round(inteira.height * 0.55)], ["inteira", inteira.height]] as const) {
    await page.setViewportSize(inteira);
    await page.goto("/itens/produtos");
    const campo = page.locator(".toolbar .filter-input input").first();
    await expect(campo).toBeVisible();
    await campo.click();
    await page.setViewportSize({ width: inteira.width, height: altura });
    await campo.pressSequentially("merca");
    await expect(page.locator(".lista.lista-sugestoes [role=option]").first()).toBeVisible();
    await page.evaluate(() => new Promise((r) => setTimeout(r, 1500)));
    for (const linha of await page.evaluate(() => (window as unknown as { __log: string[] }).__log)) console.log("SONDA", info.project.name, tela, linha);
  }
});
