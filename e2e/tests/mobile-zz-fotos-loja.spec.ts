import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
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

test("fotos das janelas (temporário)", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaB } = await preparar(page, request, info, "lojafoto");
  const tamanhos = info.project.name === "desktop" ? [{ width: 1920, height: 1080 }, { width: 1366, height: 768 }] : [page.viewportSize()!]; // toque:ok fotos temporárias
  const nativo = page.viewportSize()!;
  const foto = async (nome: string) => {
    for (const t of tamanhos) {
      await page.setViewportSize(t);
      for (const tema of ["light", "dark"]) {
        await page.evaluate((x) => { document.documentElement.dataset.theme = x; }, tema); // roteiro:tema:ok fotos temporárias
        await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
        await info.attach(`${nome}-${t.width}x${t.height}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
      }
    }
    await page.setViewportSize(nativo);
  };
  await page.goto(URL_NOVO);
  await preencher(page, "Conta aberta na matriz");
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("escolha-loja")).toBeVisible();
  await foto("trocar");
  await page.getByTestId("escolha-loja").getByRole("button", { name: /^Continuar/ }).click();
  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await expect(page.getByTestId("loja-mudou")).toContainText("Nada foi gravado");
  await foto("mudou");
  await page.getByTestId("loja-mudou").getByRole("button", { name: /^Voltar/ }).click();
  await expect(page).toHaveURL(/[0-9a-f-]{36}$/);
  await page.goto("/orcamentos");
  await pedirNoTopo(page, b);
  await cortinaSaiu(page);
  await page.goto(URL_NOVO);
  await preencher(page, "Conta digitada antes de a loja sair");
  await api.put(`/lojas/${lojaB.id}`, { nome: b, ativo: false });
  await page.unrouteAll({ behavior: "wait" });
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await expect(page.getByTestId("loja-mudou")).toContainText("não está mais disponível");
  await foto("sumiu");
  expect("falha de propósito para o relatório subir").toBe("");
});
