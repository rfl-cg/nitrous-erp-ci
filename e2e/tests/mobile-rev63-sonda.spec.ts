import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { ateRevisar, continuar } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";

// TROCA-LOJA-63: um formulário pertence à loja em que foi aberto. Com algo digitado, trocar de loja pergunta antes; e se outra aba
// trocou, o servidor recusa a gravação (409 «loja-mudou») sem gravar nada e a tela oferece voltar ou gravar na loja atual.

const URL_NOVO = "/financeiro/contas-a-pagar/novo";
const ROTA_PAGAR = "**/v1/financeiro/contas-a-pagar";

async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const a = "Matriz Formulário";
  // nome comprido de propósito: os botões da pergunta não podem estourar a tela estreita
  const b = "Zona Sul Atacado e Varejo de Materiais de Construção";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Formulário" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const lojaA = lojas.find((l) => l.nome !== b)!;
  const lojaB = lojas.find((l) => l.nome === b)!;
  // a conta bancária vale nas duas lojas: sem isto o sistema já recusaria gravar na outra, e o engano não apareceria
  const contas = (await api.get("/financeiro/contas-bancarias")) as { items: { id: string; nome: string }[] };
  for (const c of contas.items) await api.put(`/financeiro/contas-bancarias/${c.id}`, { nome: c.nome, loja_ids: [lojaA.id, lojaB.id] });
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, lojaA, lojaB };
}

async function preencher(page: Page, descricao: string) {
  await page.getByLabel("Descrição do pagamento").fill(descricao);
  await page.getByTestId("lanc-valor").fill("150,00");
  await page.getByTestId("lanc-plano").selectOption({ label: "1.1.1 - Aluguel" });
}

/** A loja em que os lançamentos foram gravados, na ordem. */
function gravacoes(page: Page) {
  const lojas: string[] = [];
  page.on("response", (r) => {
    if (r.request().method() === "POST" && r.url().endsWith("/v1/financeiro/contas-a-pagar") && r.status() === 201)
      void r.json().then((j: { loja_id: string }) => lojas.push(j.loja_id)).catch(() => undefined); // melhor-esforço: a página pode navegar antes de o corpo chegar; a espera abaixo falha se nada entrar
  });
  return lojas;
}

/** Outra aba do mesmo navegador (mesmo cookie de sessão) troca de loja. Por isso `context().newPage()`: um contexto novo seria outra sessão. */
async function trocarNaOutraAba(page: Page, nome: string) {
  const outra = await page.context().newPage();
  await outra.goto("/orcamentos");
  await pedirNoTopo(outra, nome);
  await cortinaSaiu(outra);
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(nome);
  await outra.close();
}

/** O access token desta aba vence na próxima chamada da rota: o cliente renova pelo cookie (já na outra loja) e a repete. */
async function vencerToken(page: Page, rotaVencida = ROTA_PAGAR, metodo = "POST") {
  let venceu = false;
  await page.route(rotaVencida, (rota) => {
    if (venceu || rota.request().method() !== metodo) return rota.fallback();
    venceu = true;
    return rota.fulfill(respostaProblema(401, "Unauthorized"));
  });
}

/** Os botões da pergunta cabem na tela e, no toque, têm o alvo de 44 px. */
async function perguntaCabe(page: Page, teste: string, toque: boolean) {
  const largura = page.viewportSize()!.width;
  for (const botao of await page.getByTestId(teste).getByRole("button").all()) {
    const caixa = (await botao.boundingBox())!;
    expect(caixa.x).toBeGreaterThanOrEqual(0);
    expect(caixa.x + caixa.width).toBeLessThanOrEqual(largura);
    if (toque) expect(caixa.height).toBeGreaterThanOrEqual(44);
    expect(await botao.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(1);
  }
  await semRolagemLateral(page);
}


test("sonda rev63: pedido novo sem nada digitado, outra aba troca e o «quem sou eu» é relido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api, a, b, lojaA, lojaB } = await preparar(page, request, info, "sondarev");
  await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaA.id, atual: "8" }, { loja_id: lojaB.id, atual: "8" }] });
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente da Sonda" })) as { id: string };
  const atual = page.getByTestId("loja-atual").locator(".n");

  await page.clock.install();
  // o caminho de «Gerar pedido» de uma oportunidade: o cliente chega preenchido pelo endereço
  await page.goto(`/orcamentos/novo?cliente=${cliente.id}&clienteNome=Cliente%20da%20Sonda`);
  await expect(page.getByTestId("cliente-escolhido")).toBeVisible();
  await expect(atual).toContainText(a);
  await trocarNaOutraAba(page, b);

  let venceu = false;
  await page.route("**/v1/**", (rota) => {
    const r = rota.request();
    if (venceu || r.method() !== "GET" || r.url().includes("/v1/auth/")) return rota.fallback();
    venceu = true;
    return rota.fulfill(respostaProblema(401, "Unauthorized"));
  });
  const redeVolta = () => page.evaluate(() => {
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
  });
  await page.clock.fastForward("00:30");
  const renovou = page.waitForResponse((r) => r.url().endsWith("/v1/auth/refresh") && r.ok());
  await redeVolta();
  await renovou;
  await page.clock.fastForward("06:00");
  await redeVolta();
  await expect(atual).toContainText(b);

  await continuar(page);
  await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Arroz", /Arroz 5 kg/);
  await ateRevisar(page);
  const gravacao = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/v1/orcamentos"));
  await page.getByTestId("salvar-pedido").click();
  const r = await gravacao;
  const corpo = (await r.json()) as { loja_id?: string };
  console.log(JSON.stringify({ status: r.status(), cabecalho: r.request().headers()["x-nitrous-loja"] === lojaA.id ? "A" : "B", gravadaEm: corpo.loja_id === lojaA.id ? "A" : corpo.loja_id === lojaB.id ? "B" : "nenhuma" }));
  expect(r.status(), "formulário aberto na loja A: esperado 409 loja-mudou").toBe(409);
});
