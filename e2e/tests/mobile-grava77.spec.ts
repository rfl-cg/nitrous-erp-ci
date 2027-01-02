import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { MEIO_DIA_FISCAL, DIA_FISCAL } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { emailsPara } from "./helpers/mailpit";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { parteDaNota } from "./helpers/nota-celular";
import { abrirEnvio } from "./helpers/pedido-celular";

// GRAVA-77: o servidor recebe e grava, a resposta se perde e a pessoa toca de novo: nasce um registro só (e sai um e-mail só).
// A carta de correção sem resposta da SEFAZ não aparece como recusada.

async function preparar(page: Page, info: TestInfo, prefixo: string) {
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(page.request, { prefixo, empresa: "Grava 77 E2E", nome: "Dona Grava" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  return { api, loja };
}

async function produto(api: Awaited<ReturnType<typeof preparar>>["api"], loja: string) {
  const unidades = await api.get("/unidades");
  return api.post("/produtos", { nome: "Arroz Grava", ncm: "10063021", unidade_id: unidades[0].id, custo: "2", valor_venda: "5,00", lojas: [{ loja_id: loja, atual: "50" }] });
}

/** Toca em «salvar» até a tela sair do formulário: a primeira resposta se perde, e o toque seguinte repete a mesma chave. */
async function salvarAteAbrir(page: Page, botao: Locator, destino: RegExp) {
  await expect(async () => {
    if (!destino.test(page.url())) await botao.click({ timeout: 3_000 });
    await expect(page).toHaveURL(destino, { timeout: 5_000 });
  }).toPass();
}

const mesmaChave = (chaves: string[]) => {
  expect(chaves.length).toBeGreaterThanOrEqual(2);
  expect(chaves[0]).not.toBe("");
  expect(new Set(chaves).size).toBe(1);
};

test("NFC-e: a resposta perdida no cadastro não cria outra nota", async ({ page, hasTouch }, info) => {
  const { api, loja } = await preparar(page, info, "grava77-nfce");
  await api.put("/fiscal/config", configFiscal("Mercado Grava Ltda", "Mercado Grava", CNPJ_LOJA));
  await produto(api, loja);
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/fiscal/nfce/novo");
  await parteDaNota(page, "Produtos");
  await escolherOpcaoToque(page, hasTouch, "Buscar produto por nome, código ou leitor", "Arroz Grava", /Arroz Grava/);
  const chaves = await perderPrimeiraResposta(page, "/v1/fiscal/nfce");
  await salvarAteAbrir(page, page.getByTestId("salvar-nota"), /\/fiscal\/nfce\/[0-9a-f-]{36}$/);
  mesmaChave(chaves);
  const notas = await api.get("/fiscal/nfce");
  expect(notas.total).toBe(1);
  expect(notas.items[0].numero).toBe(1);
});

test("NFS-e: a resposta perdida no cadastro não cria outra nota", async ({ page }, info) => {
  const { api } = await preparar(page, info, "grava77-nfse");
  await api.put("/fiscal/config", configFiscal("Mercado Grava Ltda", "Mercado Grava", CNPJ_LOJA));
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/fiscal/nfse/novo");
  const parte = async (nome: string) => {
    const aba = page.getByRole("tab", { name: new RegExp(`^${nome}`) });
    if (await aba.isVisible()) await aba.click();
  };
  await expect(page.getByTestId("salvar-nfse")).toBeVisible();
  await parte("Serviço");
  await page.getByTestId("nfse-descricao").fill("Instalação de equipamento");
  await page.getByTestId("nfse-codigo").fill("010101");
  await parte("Valores");
  await page.getByTestId("nfse-valor").fill("100,00");
  const chaves = await perderPrimeiraResposta(page, "/v1/fiscal/nfse");
  await salvarAteAbrir(page, page.getByTestId("salvar-nfse"), /\/fiscal\/nfse\/[0-9a-f-]{36}$/);
  mesmaChave(chaves);
  expect((await api.get("/fiscal/nfse")).total).toBe(1);
});

test("campanha de ROI: a resposta perdida não cadastra outra", async ({ page }, info) => {
  const { api } = await preparar(page, info, "grava77-roi");
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/marketing/campanhas");
  await page.getByRole("button", { name: "Nova campanha" }).click();
  await page.getByLabel("Nome", { exact: true }).fill("Campanha repetida");
  await page.getByLabel("Canal", { exact: true }).fill("Instagram");
  await page.getByLabel("Descrição do custo").fill("Anúncio");
  await page.getByLabel("Valor do custo").fill("10");
  const chaves = await perderPrimeiraResposta(page, "/v1/marketing/campanhas-roi");
  const salvar = page.getByRole("button", { name: "Salvar campanha" });
  // no celular o botão muda de nome enquanto grava: a espera é pela segunda chamada, não por ele sumir
  await expect(async () => {
    if (chaves.length < 2 && (await salvar.isVisible())) await salvar.click({ timeout: 3_000 });
    expect(chaves.length).toBeGreaterThanOrEqual(2);
  }).toPass();
  await expect(salvar).toBeHidden();
  mesmaChave(chaves);
  expect((await api.get("/marketing/campanhas-roi")).total).toBe(1);
});

test("promoção por e-mail: a resposta perdida não cria outro rascunho", async ({ page }, info) => {
  const { api } = await preparar(page, info, "grava77-promo");
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/marketing/promocoes");
  await page.getByRole("button", { name: "Nova promoção" }).click();
  await page.getByLabel("Nome da promoção").fill("Promoção repetida");
  const chaves = await perderPrimeiraResposta(page, "/v1/marketing/campanhas");
  const continuar = page.getByRole("button", { name: "Continuar para conteúdo" });
  await expect(async () => {
    if (await continuar.isVisible()) await continuar.click({ timeout: 3_000 });
    await expect(page.getByLabel("Assunto", { exact: true })).toBeVisible({ timeout: 5_000 });
  }).toPass();
  mesmaChave(chaves);
  expect((await api.get("/marketing/campanhas")).total).toBe(1);
});

test("orçamento por e-mail: a resposta perdida não envia de novo", async ({ page, request }, info) => {
  const { api, loja } = await preparar(page, info, "grava77-envio");
  const item = await produto(api, loja);
  const para = `grava77-${info.project.name}-${Date.now()}@nitrous.test`;
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Envio", email: para });
  const orcamento = await api.post("/orcamentos", { cliente_id: cliente.id, data: DIA_FISCAL, itens: [{ item_id: item.id, quantidade: "1" }] });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto(`/orcamentos/${orcamento.id}`);
  const chaves = await perderPrimeiraResposta(page, "/v1/orcamentos/enviar");
  const porEmail = async () => {
    await abrirEnvio(page, info);
    await page.getByRole("button", { name: "Por e-mail", exact: true }).click();
  };
  await porEmail();
  await expect.poll(() => chaves.length).toBe(1);
  await expect(async () => {
    if (chaves.length < 2) await porEmail();
    expect(chaves.length).toBeGreaterThanOrEqual(2);
  }).toPass();
  await expect(page.getByText(`Enviado para ${para}`)).toBeVisible();
  mesmaChave(chaves);
  await expect.poll(async () => (await emailsPara(request, para)).length).toBe(1);
  expect(await api.get(`/orcamentos/${orcamento.id}/envios`)).toHaveLength(1);
});

test("carta de correção sem resposta da SEFAZ aparece como aguardando confirmação", async ({ page }, info) => {
  const { api } = await preparar(page, info, "grava77-carta");
  await api.put("/fiscal/config", configFiscal("Mercado Grava Ltda", "Mercado Grava", CNPJ_LOJA));
  const carta = (id: string, sequencia: number, status: string, motivo: string) => ({
    id, nota_id: "01900000-0000-7000-8000-000000000001", nota_numero: 7, tipo: "carta_correcao", sequencia, texto: "Corrige o endereço de entrega",
    status, cstat: null, motivo, protocolo: "", simulado: true, ator_nome: "Dona Grava", criado_em: `${DIA_FISCAL}T15:00:00Z`,
  });
  await page.route((url) => url.pathname === "/v1/fiscal/nfe-cartas", (route) =>
    route.fulfill({ json: [carta("01900000-0000-7000-8000-000000000002", 2, "pendente", "Enviada à SEFAZ, sem resposta confirmada"), carta("01900000-0000-7000-8000-000000000003", 1, "rejeitado", "Texto não aceito")] }));
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/fiscal/nfe");
  await page.getByRole("button", { name: /Mais ações/ }).click();
  await page.getByTestId("abrir-cartas").click();
  const lista = page.getByTestId("lista-cartas");
  await expect(lista.getByRole("row", { name: /sem resposta confirmada/ })).toContainText("Aguardando confirmação da SEFAZ");
  await expect(lista.getByRole("row", { name: /sem resposta confirmada/ })).not.toContainText("Recusada");
  await expect(lista.getByRole("row", { name: /Texto não aceito/ })).toContainText("Recusada");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  }
});
