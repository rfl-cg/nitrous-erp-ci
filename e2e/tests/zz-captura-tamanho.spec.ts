// toque:ok temporário, abre os próprios contextos
import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

test("captura", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.outro(600_000));
  const api = await empresaPorApi(request, { prefixo: "captura", empresa: "Comércio Exemplo de Materiais de Construção", nome: "Admin Captura", base }, info);
  await api.chamar("POST", "/dados-exemplo/carregar", {});
  const foto = async (p: Page, nome: string) => {
    await semEsqueleto(p);
    await assentar(p);
    await info.attach(nome, { body: await p.screenshot(), contentType: "image/png" });
  };
  for (const [largura, altura, pct] of [[1920, 1080, 100], [1920, 1080, 125], [1366, 768, 100]] as const) {
    const anonimo = await browser.newContext({ viewport: { width: largura, height: altura }, locale: "pt-BR" });
    const p = await anonimo.newPage();
    await p.addInitScript((v) => localStorage.setItem("nitrous:tamanho-tela", v), String(pct));
    await p.goto("/login");
    await expect(p.getByLabel("E-mail")).toBeVisible();
    await foto(p, `${largura}-${pct}-login`);
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: pct });
    await entrar(p, api.email, { aguardarSaida: true });
    await fazerDepois(p);
    for (const [rota, nome] of [["/", "painel"], ["/vendas", "vendas"], ["/vendas/novo", "pedido"], ["/financeiro/contas-a-receber", "financeiro"], ["/cadastros/clientes", "clientes"], ["/itens/produtos", "produtos"], ["/fiscal/nfe", "nfe"], ["/relatorios", "relatorios"], ["/configuracoes", "config"]] as const) {
      await p.goto(rota);
      await expect(p.locator("main").first()).toBeVisible();
      await foto(p, `${largura}-${pct}-${nome}`);
    }
    await p.goto("/");
    await p.getByTestId("menu-conta").click();
    await foto(p, `${largura}-${pct}-menu-conta`);
    await aplicarTema(p, "dark");
    await p.keyboard.press("Escape");
    await foto(p, `${largura}-${pct}-painel-escuro`);
    await anonimo.close();
  }
  await api.chamar("DELETE" as "PUT", "/eu/preferencias/tamanho_tela", undefined).catch(() => {});
  for (const width of [360, 820]) {
    const toque = await browser.newContext({ viewport: { width, height: 800 }, locale: "pt-BR", hasTouch: true, isMobile: true });
    const p = await toque.newPage();
    await entrar(p, api.email, { aguardarSaida: true });
    await fazerDepois(p);
    await p.getByRole("button", { name: /menu/i }).first().click();
    await p.getByTestId("gaveta-tamanho-tela").scrollIntoViewIfNeeded();
    await foto(p, `${width}-toque-gaveta`);
    await toque.close();
  }
  throw new Error("captura concluída: falha de propósito para o espelho guardar o relatório");
});
