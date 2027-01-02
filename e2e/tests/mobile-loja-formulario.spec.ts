import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { configFiscal } from "./helpers/nfse";
import { respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { escolherDaLista } from "./helpers/listas";
import { escolherOpcaoToque } from "./helpers/campos";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";
import { ehCelular } from "./helpers/navegacao";
import { parteDaNota } from "./helpers/nota-celular";
import { parteDoMontador } from "./helpers/relatorios";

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
  await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.1 - Aluguel" });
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
  await cortinaSaiu(outra, nome);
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

/** A aba volta a falar com o servidor depois da troca em outra: o token renovado já é da outra loja e o «quem sou eu» é relido. */
async function relerDepoisDaTroca(page: Page, nome: string, chegou = () => expect(page.getByTestId("loja-atual").locator(".n")).toContainText(nome, { timeout: 2_000 })) {
  let venceu = false;
  await page.route("**/v1/**", (rota) => {
    const r = rota.request();
    if (venceu || r.method() !== "GET" || r.url().includes("/v1/auth/") || r.url().includes("/v1/publico/")) return rota.fallback();
    venceu = true;
    return rota.fulfill(respostaProblema(401, "Unauthorized"));
  });
  const redeVolta = () => page.evaluate(() => {
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
  });
  const renovou = page.waitForResponse((r) => r.url().endsWith("/v1/auth/refresh") && r.ok());
  // repete: um «quem sou eu» que saiu com o token antigo e respondeu tarde fica fresco por mais 5 min
  await expect(async () => {
    await page.clock.fastForward("06:00");
    await redeVolta();
    await chegou();
  }).toPass({ timeout: 30_000 });
  await renovou;
}

/** Os botões da pergunta cabem na tela e, no toque, têm o alvo de 44 px. */
async function perguntaCabe(page: Page, teste: string, toque: boolean) {
  const largura = page.viewportSize()!.width;
  for (const botao of await page.getByTestId(teste).getByRole("button").all()) {
    const caixa = (await botao.boundingBox())!;
    expect(caixa.x).toBeGreaterThanOrEqual(0);
    expect(caixa.x + caixa.width).toBeLessThanOrEqual(largura);
    if (toque) conferirAlturaDeToque(caixa.height);
    expect(await botao.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(1);
  }
  await semRolagemLateral(page);
}

test("trocar de loja com o formulário preenchido: continuar, levar ou descartar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaB } = await preparar(page, request, info, "lojaform");
  const gravadas = gravacoes(page);
  const atual = page.getByTestId("loja-atual").locator(".n");
  const pergunta = page.getByTestId("escolha-loja");
  const descricao = page.getByLabel("Descrição do pagamento");

  await page.goto(URL_NOVO);
  await expect(atual).toContainText(a);
  await preencher(page, "Aluguel digitado na matriz");
  // a janela vai no pacote inicial: nada para baixar na hora da pergunta (um pedaço que não chegasse deixava o app em branco)
  await page.route(/EscolhaLoja/, (rota) => rota.abort());
  await pedirNoTopo(page, b);
  await expect(pergunta).toContainText("ainda não salvou");
  await perguntaCabe(page, "escolha-loja", toque);
  await pergunta.getByRole("button", { name: /^Continuar na / }).click();
  await expect(pergunta).toHaveCount(0);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0);
  await expect(atual).toContainText(a);
  await expect(descricao).toHaveValue("Aluguel digitado na matriz");

  // Esc (ou o X) é «continuar»: nada troca
  await pedirNoTopo(page, b);
  await expect(pergunta).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(pergunta).toHaveCount(0);
  await expect(atual).toContainText(a);

  // levar: a tela vai para a outra loja com o que foi digitado, e é nela que grava
  await pedirNoTopo(page, b);
  await pergunta.getByRole("button", { name: /^Trocar e levar para a / }).click();
  await cortinaSaiu(page, b);
  await expect(atual).toContainText(b);
  await expect(descricao).toHaveValue("Aluguel digitado na matriz");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaB.id]);

  // descartar: a tela nasce de novo na loja escolhida
  await page.goto(URL_NOVO);
  await expect(atual).toContainText(b);
  await preencher(page, "Rascunho para jogar fora");
  await pedirNoTopo(page, a);
  await pergunta.getByRole("button", { name: "Trocar e descartar" }).click();
  await cortinaSaiu(page, a);
  await expect(atual).toContainText(a);
  await expect(descricao).toHaveValue("");

  // sem nada digitado não há pergunta
  await pedirNoTopo(page, b);
  await cortinaSaiu(page, b);
  await expect(pergunta).toHaveCount(0);
  await expect(atual).toContainText(b);
});

test("outra aba trocou de loja: a gravação é recusada sem gravar e a tela oferece voltar ou gravar na atual", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaA, lojaB } = await preparar(page, request, info, "lojaaba");
  const gravadas = gravacoes(page);
  const janela = page.getByTestId("loja-mudou");
  const descricao = page.getByLabel("Descrição do pagamento");
  const salvar = page.getByTestId("salvar-lancamento");

  await page.goto(URL_NOVO);
  await preencher(page, "Conta aberta na matriz");
  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await salvar.click();
  await expect(janela).toContainText("Nada foi gravado");
  await expect(janela).toContainText(a);
  await expect(janela).toContainText(b);
  await perguntaCabe(page, "loja-mudou", toque);
  await janela.getByRole("button", { name: "Cancelar" }).click();
  await expect(janela).toHaveCount(0);
  await expect(descricao).toHaveValue("Conta aberta na matriz");
  expect(gravadas).toEqual([]);

  // voltar para a loja da tela e gravar lá
  await salvar.click();
  await janela.getByRole("button", { name: /^Voltar para a .+ e gravar$/ }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaA.id]);

  // gravar na loja atual, sabendo qual é
  await page.goto(URL_NOVO);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(a);
  await preencher(page, "Conta que vai para a zona sul");
  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await salvar.click();
  await janela.getByRole("button", { name: /^Gravar na / }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaA.id, lojaB.id]);
});

test("formulário sem nada digitado: a releitura do «quem sou eu» depois da troca em outra aba não muda a loja da tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b, lojaA } = await preparar(page, request, info, "lojaparado");
  const atual = page.getByTestId("loja-atual").locator(".n");

  await page.clock.install();
  await page.goto(URL_NOVO);
  await preencher(page, "Conta já gravada na matriz");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  const conta = new URL(page.url()).pathname;

  // o registro aberto para editar, sem tocar em nenhum campo
  await page.goto(`${conta}/editar`);
  await expect(page.getByLabel("Descrição do pagamento")).toHaveValue("Conta já gravada na matriz");
  await expect(atual).toContainText(a);
  await trocarNaOutraAba(page, b);

  // a rede volta: o token vence na releitura do registro (a renovação já traz a outra loja) e, passados os 5 min em que o «quem sou eu»
  // fica fresco, a volta seguinte o relê com o token novo. Um 401 no próprio /auth/me não serve: rota de entrada não renova.
  const redeVolta = () => page.evaluate(() => {
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
  });
  await vencerToken(page, "**/v1/financeiro/contas-a-pagar/*", "GET");
  await page.clock.fastForward("00:30");
  const renovou = page.waitForResponse((r) => r.url().endsWith("/v1/auth/refresh") && r.ok());
  await redeVolta();
  await renovou;
  await page.clock.fastForward("06:00");
  await redeVolta();
  await expect(atual).toContainText(b);

  const recusada = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/financeiro/") && r.status() === 409);
  await page.getByTestId("salvar-lancamento").click();
  expect((await recusada).request().headers()["x-nitrous-loja"]).toBe(lojaA.id);
  await expect(page.getByTestId("loja-mudou")).toContainText("Nada foi gravado");
});

// TROCA-LOJA-63D: o registro aberto, preenchido pelo sistema e não tocado, continua sendo da loja em que foi aberto, também quando a
// troca é feita no topo desta mesma aba. Nada se pergunta na troca (não há o que perder); quem pergunta é a gravação.
test("registro aberto e não tocado: trocar pelo topo não muda a loja da tela sem perguntar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b, lojaA } = await preparar(page, request, info, "lojatopo");
  const atual = page.getByTestId("loja-atual").locator(".n");
  await page.goto(URL_NOVO);
  await preencher(page, "Conta aberta para conferir");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);

  await page.goto(`${new URL(page.url()).pathname}/editar`);
  await expect(page.getByLabel("Descrição do pagamento")).toHaveValue("Conta aberta para conferir");
  await expect(atual).toContainText(a);
  await pedirNoTopo(page, b);
  await cortinaSaiu(page, b);
  await expect(page.getByTestId("escolha-loja")).toHaveCount(0);
  await expect(atual).toContainText(b);
  await expect(page.getByLabel("Descrição do pagamento")).toHaveValue("Conta aberta para conferir");

  const gravacao = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/financeiro/"));
  await page.getByTestId("salvar-lancamento").click();
  const resposta = await gravacao;
  expect(resposta.request().headers()["x-nitrous-loja"]).toBe(lojaA.id);
  expect(resposta.status()).toBe(409);
  await expect(page.getByTestId("loja-mudou")).toContainText("Nada foi gravado");
});

// A loja da tela sai do alcance de quem está com o formulário aberto: não há para onde voltar, e a saída é gravar na atual.
for (const como of ["desativada", "sem acesso"] as const) {
  test(`loja da tela ${como}: nada é gravado, a janela diz o que houve e grava na atual`, async ({ page, request }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const toque = !!info.project.use.hasTouch;
    const { api, b, lojaA, lojaB } = await preparar(page, request, info, "lojasaiu");
    let tirar = () => api.put(`/lojas/${lojaB.id}`, { nome: b, ativo: false });
    if (como === "sem acesso") {
      const email = emailUnico("lojasaiu.func", info);
      const acesso = { permitir: true, grupo_id: ((await api.get("/auth/me")) as { grupo_id: string }).grupo_id };
      const ficha = { nome: "Pessoa das Duas Lojas", email, lojas: [lojaA.id, lojaB.id], acesso: { ...acesso, senha: SENHA } };
      const { id } = (await api.post("/funcionarios", ficha)) as { id: string };
      tirar = () => api.put(`/funcionarios/${id}`, { ...ficha, lojas: [lojaA.id], acesso });
      await entrar(page, email, { aguardarSaida: true });
    }
    const gravadas = gravacoes(page);
    const janela = page.getByTestId("loja-mudou");

    await page.goto("/orcamentos");
    await pedirNoTopo(page, b);
    await cortinaSaiu(page, b);
    // a troca precisa ter terminado: sair da página no meio dela a cancela
    await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
    await page.goto(URL_NOVO);
    await preencher(page, "Conta digitada antes de a loja sair");
    await tirar();
    await vencerToken(page);
    await page.getByTestId("salvar-lancamento").click();

    await expect(janela).toContainText("não está mais disponível");
    await expect(janela).toContainText("Nada foi gravado");
    await expect(page.getByRole("dialog", { name: "Loja indisponível" })).toBeVisible();
    await expect(janela.getByRole("button", { name: /^Voltar / })).toHaveCount(0);
    await perguntaCabe(page, "loja-mudou", toque);
    expect(gravadas).toEqual([]);
    await janela.getByRole("button", { name: /^Gravar na / }).click();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
    await expect.poll(() => gravadas).toEqual([lojaA.id]);
  });
}

// TROCA-LOJA-63D: a tela com id no endereço que só lê (relatório salvo) acompanha a loja do topo.
test("relatório salvo aberto e não tocado: trocar pelo topo atualiza a prévia para a loja nova", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaA, lojaB } = await preparar(page, request, info, "lojasalvo");
  const fontes = (await api.get("/relatorios-personalizados/fontes")) as { id: string; colunas: { id: string }[] }[];
  const fonte = fontes.find((f) => f.id === "contas-a-receber")!;
  const salvo = await api.post("/relatorios-personalizados", { nome: "Recebimentos da loja", visibilidade: "eu", definicao: { fonte: fonte.id, colunas: fonte.colunas.map((c) => c.id) } });
  const lojasDaPrevia: string[] = [];
  // Lê por rota: sem interceptação o Chromium nem sempre entrega o corpo (o cliente HTTP o envia como fluxo).
  await page.route((u) => u.pathname === "/v1/relatorios-personalizados/gerar", async (rota) => {
    const r = rota.request();
    if (r.method() === "POST") lojasDaPrevia.push((r.postDataJSON() as { definicao: { filtros?: { loja_id?: string } } }).definicao.filtros?.loja_id ?? "");
    await rota.fallback();
  });
  await page.goto(`/relatorios/personalizados/${salvo.id}`);
  await expect.poll(() => lojasDaPrevia.at(-1)).toBe(lojaA.id);
  // no celular o relatório aberto não mostra a loja nem o menu: a pessoa sai dele para trocar e o abre de novo
  const celular = await ehCelular(page);
  if (celular) await page.goto("/orcamentos");
  await pedirNoTopo(page, b);
  await cortinaSaiu(page, b);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  if (celular) await page.goto(`/relatorios/personalizados/${salvo.id}`);
  await expect.poll(() => lojasDaPrevia.at(-1)).toBe(lojaB.id);
});

// TROCA-LOJA-63B: a resposta se perdeu e a pessoa manda gravar na outra loja. O segundo registro só nasce se ela pedir.
test("operação já salva em outra loja: a janela pergunta antes de salvar outro registro", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaB } = await preparar(page, request, info, "lojasalva");
  const gravadas = gravacoes(page);
  const janela = page.getByTestId("ja-salva");
  await page.goto(URL_NOVO);
  await preencher(page, "Conta com resposta perdida");
  let perdeu = false;
  await page.route(ROTA_PAGAR, async (rota) => {
    if (perdeu || rota.request().method() !== "POST") return rota.fallback();
    perdeu = true;
    await rota.fetch(); // o servidor grava; o aparelho não recebe a resposta
    await rota.abort();
  });
  const falhou = page.waitForEvent("requestfailed", (r) => r.method() === "POST" && r.url().endsWith("/v1/financeiro/contas-a-pagar"));
  await page.getByTestId("salvar-lancamento").click();
  await falhou;
  await expect(page.getByLabel("Descrição do pagamento")).toHaveValue("Conta com resposta perdida");

  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await page.getByTestId("loja-mudou").getByRole("button", { name: /^Gravar na / }).click();
  await expect(janela).toContainText(`já foi salva com a loja «${a}» selecionada`);
  await perguntaCabe(page, "ja-salva", toque);
  await janela.getByRole("button", { name: "Manter apenas o registro salvo" }).click();
  await expect(janela).toHaveCount(0);
  expect(gravadas).toEqual([]);

  await page.getByTestId("salvar-lancamento").click();
  await janela.getByRole("button", { name: "Salvar outro registro" }).click();
  await expect.poll(() => gravadas).toEqual([lojaB.id]);
});

test("numeração de cada loja: a pergunta não oferece levar o número digitado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b } = await preparar(page, request, info, "lojanum");
  const { atualizado_em } = (await api.get("/config/numeracoes")) as { atualizado_em: string };
  await api.put("/config/numeracoes/modo", { modo: "loja", versao: atualizado_em });
  const pergunta = page.getByTestId("escolha-loja");

  await page.goto("/configuracoes/numeracoes");
  const campo = page.getByRole("textbox", { name: /^Último número de or[çc]amento/i }).first();
  await campo.fill("15");
  await pedirNoTopo(page, b);
  await expect(pergunta).toContainText("ainda não salvou");
  await expect(pergunta.getByRole("button", { name: "Trocar e descartar" })).toBeVisible();
  await expect(pergunta.getByRole("button", { name: /^Trocar e levar/ })).toHaveCount(0);
  await pergunta.getByRole("button", { name: /^Continuar na / }).click();
  await expect(campo).toHaveValue("15");
});

test("Dados da empresa: trocar no topo não apaga o digitado nem muda a loja da tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b, lojaA } = await preparar(page, request, info, "lojadados");

  await page.goto("/configuracoes/empresa");
  const numero = page.getByLabel("Número", { exact: true });
  await numero.fill("9876");
  await pedirNoTopo(page, b);
  await cortinaSaiu(page, b);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  // o seletor da própria tela (o rótulo que o envolve leva junto o texto das opções)
  await expect(page.locator("main label").filter({ hasText: /^Loja/ }).locator("select")).toHaveValue(lojaA.id);
  await expect(numero).toHaveValue("9876");
});

test("gravação que já cita a loja: a janela não oferece gravar em outra", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaA, lojaB } = await preparar(page, request, info, "lojacita");
  const janela = page.getByTestId("loja-mudou");
  const ligada = async (loja: string) => ((await api.get(`/contagens/ciclica?loja_id=${loja}`)) as { config: { ligado: boolean } }).config.ligado;

  await page.goto("/estoque/contagens");
  await page.getByTestId("ciclica-ajustar").click();
  await page.getByRole("switch", { name: "Contagem cíclica ativada" }).click();
  await trocarNaOutraAba(page, b);
  await vencerToken(page, "**/v1/contagens/ciclica/config", "PUT");
  await page.getByTestId("ciclica-salvar").click();
  await expect(janela).toContainText("Nada foi gravado");
  await expect(janela.getByRole("button", { name: /^Gravar na / })).toHaveCount(0);
  await janela.getByRole("button", { name: /^Voltar para a .+ e gravar$/ }).click();
  await expect(janela).toHaveCount(0);
  await expect.poll(() => ligada(lojaA.id)).toBe(true);
  expect(await ligada(lojaB.id)).toBe(false);
});

test("outra aba trocou de loja: a cotação de frete é a da loja da tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaA, lojaB } = await preparar(page, request, info, "lojafrete");
  for (const [loja, valor] of [[lojaA, "10,00"], [lojaB, "99,00"]] as const) {
    const empresa = (await api.get(`/lojas/${loja.id}/empresa`)) as object;
    await api.put(`/lojas/${loja.id}/empresa`, { ...empresa, cep: "01310-100" });
    await api.post("/frete-regras", { nome: `Faixa ${valor}`, tipo: "cep", cep_de: "44000-000", cep_ate: "44999-999", valor, loja_id: loja.id });
  }
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Frete", enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "10", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", principal: true }] });

  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente do Frete");
  await continuar(page);
  await trocarNaOutraAba(page, b);
  await vencerToken(page, "**/v1/vendas/frete/cotar");
  await page.getByTestId("cotar-frete").click();
  const modal = page.getByRole("dialog", { name: "Cotar frete" });
  await expect(modal.getByTestId("frete-cep")).toHaveValue("44001-000");
  for (const campo of ["Peso (kg)", "Largura (cm)", "Altura (cm)", "Comprimento (cm)"]) await modal.getByLabel(campo).fill("10");
  await modal.getByTestId("frete-calcular").click();
  // a sessão já é da outra loja, e o preço continua o da loja da tela
  await expect(modal.getByTestId("frete-opcao")).toHaveCount(1);
  await expect(modal.getByTestId("frete-opcao")).toContainText("10,00");
});

test("gravação que cita outra loja: a janela mantém a volta e diz de que loja é o que se grava", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaA, lojaB } = await preparar(page, request, info, "lojaoutra");
  const janela = page.getByTestId("loja-mudou");
  const seletor = page.locator("main").getByRole("combobox", { name: "Loja", exact: true });

  await page.goto("/fiscal/auxiliares?aba=configuracoes");
  await seletor.selectOption(lojaB.id);
  await expect(page.getByTestId("salvar-config-fiscal")).toBeVisible();
  await trocarNaOutraAba(page, b);
  await vencerToken(page, "**/v1/fiscal/config*", "PUT");
  await page.getByTestId("salvar-config-fiscal").click();

  await expect(janela).toContainText("Nada foi gravado");
  await expect(janela).toContainText(`A gravação será feita na loja ${b}, selecionada na tela`);
  await expect(janela.getByRole("button", { name: /^Gravar na / })).toContainText(b);
  await perguntaCabe(page, "loja-mudou", toque);
  const gravada = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/fiscal/config") && r.ok());
  await janela.getByRole("button", { name: `Voltar para a ${a} e gravar` }).click(); // «Matriz …» já diz o que é: sem «loja»
  const pedido = (await gravada).request();
  expect(new URL(pedido.url()).searchParams.get("loja_id")).toBe(lojaB.id);
  expect(pedido.headers()["x-nitrous-loja"]).toBe(lojaA.id);
});

test("registro de loja desativada: o botão diz que ele continua nela, e continua", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api, b, lojaB } = await preparar(page, request, info, "lojafica");
  const janela = page.getByTestId("loja-mudou");

  await page.goto("/orcamentos");
  await pedirNoTopo(page, b);
  await cortinaSaiu(page, b);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  await page.goto(URL_NOVO);
  await preencher(page, "Conta da zona sul");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await page.goto(`${new URL(page.url()).pathname}/editar`);
  const descricao = page.getByLabel("Descrição do pagamento");
  await expect(descricao).toHaveValue("Conta da zona sul");
  await descricao.fill("Conta da zona sul corrigida");
  await api.put(`/lojas/${lojaB.id}`, { nome: b, ativo: false });
  await vencerToken(page, "**/v1/financeiro/contas-a-pagar/*", "PUT");
  await page.getByTestId("salvar-lancamento").click();

  await expect(janela).toContainText("Este registro é da loja");
  await expect(janela.getByRole("button", { name: /^Gravar na / })).toHaveCount(0);
  await perguntaCabe(page, "loja-mudou", toque);
  const gravada = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/financeiro/contas-a-pagar/") && r.ok());
  await janela.getByRole("button", { name: /^Gravar e manter o registro na / }).click();
  expect(((await (await gravada).json()) as { loja_id: string }).loja_id).toBe(lojaB.id);
});

// Formulário novo sem nada digitado: nada a perder, mas ele continua sendo da loja em que foi aberto (prova da 3ª revisão).
test("pedido novo sem nada digitado: outra aba troca, e a gravação é recusada em vez de ir para a outra loja", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api, a, b, lojaA, lojaB } = await preparar(page, request, info, "lojapedido");
  await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaA.id, atual: "8" }, { loja_id: lojaB.id, atual: "8" }] });
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente da Oportunidade" })) as { id: string };

  await page.clock.install();
  // o caminho de «Gerar pedido» de uma oportunidade: o cliente chega preenchido pelo endereço
  await page.goto(`/orcamentos/novo?cliente=${cliente.id}&clienteNome=Cliente%20da%20Oportunidade&completo=1`);
  await expect(page.getByTestId("cliente-escolhido")).toBeVisible();
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(a);
  await trocarNaOutraAba(page, b);
  await relerDepoisDaTroca(page, b);

  await continuar(page);
  await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Arroz", /Arroz 5 kg/);
  await ateRevisar(page);
  const gravacao = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/v1/orcamentos"));
  await page.getByTestId("salvar-pedido").click();
  const resposta = await gravacao;
  expect(resposta.request().headers()["x-nitrous-loja"]).toBe(lojaA.id);
  expect(resposta.status()).toBe(409);
  await expect(page.getByTestId("loja-mudou")).toContainText("Nada foi gravado");
});

// As outras telas de documento: o que o servidor calcula para elas continua sendo da loja em que foram abertas.
const TELAS_DE_DOCUMENTO = [
  {
    tela: "NF-e nova",
    prefixo: "lojanfe",
    rota: "/fiscal/nfe/novo",
    pedido: "/v1/fiscal/nfe/calcular",
    // as naturezas da operação nascem com as configurações fiscais; as duas lojas são configuradas para que a tela possa calcular em qualquer uma
    configurar: true,
    abrir: async (page: Page) => expect(page.getByTestId("natureza")).toBeVisible(),
    mexer: async (page: Page, toque: boolean) => {
      await page.getByTestId("natureza").selectOption({ index: 1 });
      await parteDaNota(page, "Produtos");
      await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Arroz", /Arroz 5 kg/);
    },
  },
  {
    tela: "NFS-e nova",
    prefixo: "lojanfse",
    rota: "/fiscal/nfse/novo",
    pedido: "/v1/fiscal/nfse/calcular",
    abrir: async (page: Page) => expect(page.getByTestId("nfse-natureza")).toBeVisible(),
    // uma natureza diferente da padrão: é a mudança que faz a tela recalcular
    mexer: async (page: Page) => void (await page.getByTestId("nfse-natureza").selectOption("tributacao_fora")),
  },
  {
    tela: "relatório personalizado",
    prefixo: "lojarel",
    rota: "/relatorios/personalizados/novo",
    pedido: "/v1/relatorios-personalizados/gerar",
    abrir: async (page: Page) => {
      await page.getByTestId("fonte-contas-a-receber").click();
      await page.getByTestId("fonte-continuar").click();
      await parteDoMontador(page, "campos");
      await expect(page.getByTestId("pers-campos")).toBeVisible();
      await parteDoMontador(page, "resultado");
    },
    // o relatório nasce em «Todas as lojas»; em «Loja atual», a prévia usa a loja da tela
    mexer: async (page: Page) => {
      await parteDoMontador(page, "filtros");
      await page.getByRole("combobox", { name: "Loja", exact: true }).selectOption("");
    },
  },
];

for (const { tela, prefixo, rota, pedido, configurar, abrir, mexer } of TELAS_DE_DOCUMENTO) {
  test(`${tela} sem nada digitado: outra aba troca e a tela continua na loja em que foi aberta`, async ({ page, request }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const { api, a, b, lojaA, lojaB } = await preparar(page, request, info, prefixo);
    await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaA.id, atual: "8" }, { loja_id: lojaB.id, atual: "8" }] });
    if (configurar) {
      await api.put("/fiscal/config", configFiscal(`${a} Ltda`, a));
      await api.put(`/fiscal/config?loja_id=${lojaB.id}`, configFiscal(`${b} Ltda`, b, "11444777000161"));
    }

    await page.clock.install();
    await page.goto(rota);
    await abrir(page);
    await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(a);
    await trocarNaOutraAba(page, b);
    await relerDepoisDaTroca(page, b);

    // A rota só repassa: com ela o navegador entrega o corpo do pedido, que às vezes falta no evento.
    await page.route((u) => u.pathname === pedido, (rota) => rota.fallback());
    const enviado = page.waitForRequest((r) => r.method() === "POST" && new URL(r.url()).pathname === pedido);
    await mexer(page, !!info.project.use.hasTouch);
    const r = await enviado;
    const corpo = r.postDataJSON() as { loja_id?: string; definicao?: { filtros?: { loja_id?: string } } };
    expect(corpo.loja_id ?? corpo.definicao?.filtros?.loja_id).toBe(lojaA.id);
    expect(r.headers()["x-nitrous-loja"]).toBe(lojaA.id);
  });
}

test("Configurar o Nitrous, passo do CNPJ sem nada digitado: outra aba troca e a loja nova não recebe os dados da antiga", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaA, lojaB } = await preparar(page, request, info, "lojacnpj");
  const gravar = async (id: string, cnpj: string, razao_social: string) => {
    const atual = (await api.get(`/lojas/${id}/empresa`)) as Record<string, unknown>;
    await api.put(`/lojas/${id}/empresa`, { ...atual, cnpj, razao_social });
  };
  await gravar(lojaA.id, "11222333000181", "Razão da Primeira Ltda");
  await gravar(lojaB.id, "11444777000161", "Razão da Segunda Ltda");
  await page.route("**/v1/consultas/cnpj/*", (r) => r.fulfill(respostaProblema(404, "Não encontrado")));

  await page.clock.install();
  await page.goto("/configurar?passo=cnpj");
  const cnpj = page.getByTestId("cfg-cnpj");
  await expect(cnpj).toHaveValue("11.222.333/0001-81");
  await trocarNaOutraAba(page, b);
  // o passo não mostra a loja no topo: quem diz que ele a acompanhou é o CNPJ na tela
  await relerDepoisDaTroca(page, b, () => expect(cnpj).toHaveValue("11.444.777/0001-61", { timeout: 2_000 }));

  await page.getByTestId("cfg-continuar").click();
  await expect(cnpj).toBeHidden();
  const depois = (await api.get(`/lojas/${lojaB.id}/empresa`)) as { cnpj: string; razao_social: string };
  expect(depois).toMatchObject({ cnpj: "11444777000161", razao_social: "Razão da Segunda Ltda" });
});
