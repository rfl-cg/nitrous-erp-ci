import { expect, test, type Page, type Route } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda 5 da 3ª revisão do TROCA-LOJA-62 (não entra no PR): resposta velha depois do «Tentar de novo», foco e teclado.
const diz = (rotulo: string, v: unknown) => console.log(`  Error SONDA ${rotulo}: ${JSON.stringify(v)}`);
const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

test("resposta velha depois do «Tentar de novo»; foco e teclado no aviso", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const b = "Zona Sonda";
  const api = await empresaPorApi(request, { prefixo: "sondavelha5", empresa: "Matriz Sonda", nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Verdadeiro" });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/cadastros/clientes");
  const linha = page.locator("main").getByText("Cliente Verdadeiro").filter({ visible: true });
  await expect(linha.first()).toBeVisible();
  let preso: Route | undefined;
  let chamadas = 0;
  await page.route(/\/v1\/clientes\?/, async (r) => {
    chamadas++;
    if (!preso) preso = r;
    else await r.continue();
  });
  const foco = () => page.evaluate(() => { const e = document.activeElement as HTMLElement | null; return `${e?.tagName} ${e?.dataset.testid ?? ""} ${(e?.textContent ?? "").slice(0, 30)}`; });
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur()); // foco perdido: o aviso o recebe
  const botao = page.getByTestId("troca-espera").getByRole("button", { name: "Tentar de novo" });
  await expect(botao).toBeVisible({ timeout: 20_000 });
  diz("foco quando o aviso muda (estava perdido)", await foco());
  await page.keyboard.press("Tab");
  diz("foco depois do Tab", await foco());
  await page.keyboard.press("Enter");
  await expect(linha.first()).toBeVisible({ timeout: 15_000 });
  await espera(1000);
  diz("depois do Enter [chamadas da lista, data-carregando, foco]", [chamadas, await page.locator("html").getAttribute("data-carregando"), await foco()]);
  try {
    const real = await preso!.fetch();
    const corpo = (await real.text()).replace(/Cliente Verdadeiro/g, "Cliente VELHO");
    await preso!.fulfill({ response: real, body: corpo });
    diz("resposta velha entregue", corpo.includes("VELHO"));
  } catch (e) {
    diz("resposta velha não pôde ser entregue (pedido abortado)", String(e).slice(0, 160));
  }
  await espera(2000);
  diz("tela tem VELHO? / Verdadeiro?", [await page.locator("main").getByText("Cliente VELHO").count(), await linha.count()]);
});
