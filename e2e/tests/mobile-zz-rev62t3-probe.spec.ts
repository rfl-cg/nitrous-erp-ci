import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { gavetaDoMenu } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// Sondas 3 da 2ª revisão do TROCA-LOJA-62 (não entram no PR). A de gravação roda também na base (sem cortina).
const diz = (rotulo: string, v: unknown) => console.log(`  Error SONDA ${rotulo}: ${JSON.stringify(v)}`);
const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

async function preparar(page: Page, request: Parameters<typeof empresaPorApi>[0], info: Parameters<typeof empresaPorApi>[2], prefixo: string) {
  const a = "Matriz Sonda";
  const b = "Zona Sonda";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const nomeDa = (id: string) => lojas.find((l) => l.id === id)?.nome ?? id;
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, lojas, nomeDa };
}

test("gravar com conta bancária das duas lojas", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojas, nomeDa } = await preparar(page, request, info, "sondaduas");
  await api.post("/financeiro/contas-bancarias", { nome: "Banco das duas", saldo_inicial: "0,00", loja_ids: lojas.map((l) => l.id) });
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-descricao").fill("Aluguel digitado na matriz");
  await page.getByTestId("lanc-valor").fill("10,00");
  await page.getByTestId("lanc-plano").selectOption({ label: "1.1.1 - Aluguel" });
  await page.getByTestId("lanc-forma").selectOption({ label: "Boleto bancário" });
  await page.getByTestId("lanc-conta").selectOption({ label: "Banco das duas" });
  await pedirNoTopo(page, b);
  await espera(6000);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  diz("descrição depois da troca", await page.getByTestId("lanc-descricao").inputValue());
  const resposta = page.waitForResponse((r) => r.request().method() === "POST" && /\/v1\/financeiro\/contas-a-pagar/.test(r.url()), { timeout: 15_000 }).catch(() => null);
  await page.getByTestId("salvar-lancamento").click();
  const r = await resposta;
  if (!r) return diz("sem POST", await page.locator("main").innerText().then((t) => t.slice(0, 300)));
  const corpo = await r.json().catch(() => ({}));
  const gravado = Array.isArray(corpo?.items) ? corpo.items[0] : corpo;
  diz("POST", [r.status(), gravado?.loja_id ? `gravado na loja ${nomeDa(gravado.loja_id)}` : JSON.stringify(corpo).slice(0, 300)]);
});

test("pendurado: navegar, trocar de novo e sair do aperto", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api, a, b } = await preparar(page, request, info, "sondapresa3");
  const cli = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente da sonda" });
  await page.goto(`/cadastros/clientes/${cli.id}/editar`);
  await expect(page.locator("main")).toContainText("Cliente da sonda");
  const html = page.locator("html");
  const estado = async () => [new URL(page.url()).pathname, await html.getAttribute("data-carregando"), (await page.locator("main").innerText()).replace(/\s+/g, " ").slice(0, 80)];
  let presos = 0;
  await page.route("**/v1/notificacoes/nao-lidas*", () => void presos++);
  await pedirNoTopo(page, b);
  await espera(8000);
  diz("8 s depois", await estado());
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await gavetaDoMenu(page).getByRole("link", { name: "Clientes", exact: true }).click({ timeout: 10_000 }).catch((e) => diz("gaveta falhou", String(e).slice(0, 200)));
  } else {
    await page.getByRole("button", { name: "Cadastros", exact: true }).hover();
    await page.getByRole("menu", { name: "Cadastros" }).getByRole("menuitem", { name: "Clientes", exact: true }).click();
  }
  await espera(5000);
  diz("outra tela", await estado());
  await pedirNoTopo(page, a);
  await espera(6000);
  diz("trocar de volta, pedido ainda sem resposta", [presos, ...(await estado())]);
  await page.unroute("**/v1/notificacoes/nao-lidas*");
  await pedirNoTopo(page, b);
  await espera(6000);
  diz("trocar de novo com a rede boa", await estado());
});
