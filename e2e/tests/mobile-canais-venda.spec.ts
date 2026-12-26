import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { emTodasAsLarguras, verificaLayout } from "./helpers/layout";
import { assentar } from "./helpers/esperas";
import { perfil } from "./helpers/perfil";
import { esperarFechamentoDasFolhas, recarregarAte } from "./helpers/esperas";
import { fotografar } from "./helpers/capturas";
import { entrar } from "./helpers/empresa";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CV-06: telas da Fase 1 dos canais de venda (Mercado Livre). Fluxo inteiro contra o Mercado Livre FALSO (api/cmd/mlfake, subido pela
// scripts/ci-local.sh; nunca o real): conectar por OAuth, importar anúncios, vincular, importar um pedido, NF-e em lote enviada ao canal
// (emissor simulado: nenhuma chamada à SEFAZ), pendência de pedido e configurações. Computador e perfis de toque.
// E2E_CV_FOTOS=<pasta> grava capturas de cada tela (conferência visual, não faz parte da CI).

const ml = process.env.E2E_ML_URL ?? "";
const tema = process.env.E2E_CV_TEMA ?? ""; // «dark» grava as capturas no tema escuro

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

const configLoja = configFiscal("Canais E2E Ltda", "Canais E2E", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test("canais de venda: conectar, importar anúncios, vincular, importar pedido e emitir a NF-e em lote", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.outro(420_000));
  const { celular } = perfil(info);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `9${String(Date.now()).slice(-8)}`; // o Mercado Livre usa número: sem zero à esquerda
  const skuA = `CV-A-${run}`.toUpperCase();
  const skuB = `CV-B-${run}`.toUpperCase();
  const ext = `22${String(Date.now()).slice(-8)}`;

  // ---- preparo por API: empresa com fiscal pronto, dois produtos e o Mercado Livre falso ----
  const empresaApi = await empresaPorApi(request, { prefixo: "canais", empresa: "Canais E2E", nome: "Dono Canais", base: api }, info);
  const lojas = await empresaApi.get("/lojas");
  const tabelas = await empresaApi.get("/tabelas-preco");
  const unidades = await empresaApi.get("/unidades");
  await empresaApi.put("/fiscal/config", configLoja);
  const produto = (nome: string, codigo: string) =>
    empresaApi.post("/produtos", { nome, codigo, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] });
  const camiseta = await produto("Camiseta Canais", skuA);
  const caneca = await produto("Caneca Canais", skuB);
  // linha de produto: o pedido do canal mostra a foto do produto ligado
  const fotoCamiseta = await request.post(`${api}/v1/produtos/${camiseta.id}/fotos`, { headers: empresaApi.cabecalho, multipart: { arquivo: { name: "camiseta.png", mimeType: "image/png", buffer: PNG } } });
  expect(fotoCamiseta.ok(), await fotoCamiseta.text()).toBeTruthy();
  // o comprador do canal não traz o código do município: a nota reaproveita o de uma nota já informada para a mesma cidade
  const natureza = (await empresaApi.get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
  await empresaApi.post("/fiscal/nfe", {
    natureza_id: natureza.id,
    destinatario: { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" },
    itens: [{ item_id: camiseta.id, quantidade: "1", valor_unit: "60,00" }],
  });
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  const anuncio = (id: string, titulo: string, sku: string) => ({ ExtID: id, Titulo: titulo, Permalink: `https://produto.mercadolivre.com.br/${id}`, SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 });
  await request.post(`${ml}/__fake/anuncios`, { data: [anuncio(`MLB${vendedor}1`, "Camiseta Canais Tamanho M", skuA)] });

  if (tema) await page.addInitScript((t) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: t })), tema);
  await entrar(page, empresaApi.email, { exato: true, titulo: "Dono" });

  // ---- Canais: vazio, conectar (OAuth falso) e a volta com o aviso ----
  await page.goto("/canais");
  await expect(page.getByRole("heading", { level: 1, name: "Canais conectados" })).toBeVisible();
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await fotografar(page, "01-canais-vazio", info);
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await expect(janela).toContainText("Só vendedor com CNPJ");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "02-conectar", info);
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Mercado Livre");
  await expect(conta).toContainText(vendedor);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page).toHaveURL(/\/canais$/); // a barra de endereço volta ao normal depois do aviso
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "03-canais-conectada", info);

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU; um anúncio novo entra pelo botão e precisa de vínculo ----
  await page.goto("/canais/anuncios");
  await expect(page.getByRole("heading", { level: 1, name: "Anúncios" })).toBeVisible();
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Canais Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  await expect(linhaA).toContainText("Camiseta Canais");
  await request.post(`${ml}/__fake/anuncios`, { data: [anuncio(`MLB${vendedor}2`, "Caneca Sem SKU", `SEM-${run}`)] });
  await page.getByTestId("importar-anuncios").click();
  const linhaB = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Caneca Sem SKU" });
  await recarregarAte(page, () => expect(linhaB).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaB).toHaveCount(1);
  await expect(linhaB).toContainText("Precisa de vínculo");
  await page.getByTestId("anuncios-filtro-sem_vinculo").click();
  await expect(linhaB).toHaveCount(1);
  await expect(linhaA).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "04-anuncios", info);

  // ---- Vincular: gaveta, busca do produto e o salvamento ----
  await linhaB.getByTestId("anuncio-vincular").click();
  const gaveta = page.getByTestId("vincular-anuncio");
  await expect(gaveta).toContainText("Caneca Sem SKU");
  const rotulo = "Produto para este anúncio";
  if (hasTouch) {
    await page.getByRole("button", { name: rotulo }).click();
    await page.getByRole("dialog", { name: rotulo }).locator("input").fill("Caneca Canais");
  } else {
    await page.getByRole("textbox", { name: rotulo }).fill("Caneca Canais");
  }
  await page.getByRole("option", { name: /Caneca Canais/ }).click();
  await expect(gaveta.getByTestId("vinculo-produto-atual")).toContainText("Caneca Canais");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "05-vincular", info);
  await page.getByTestId("vinculo-salvar").click();
  await expect(page.getByText("Anúncio vinculado.").first()).toBeVisible();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);
  await page.getByTestId("anuncios-filtro-vinculados").click();
  await expect(linhaB).toHaveCount(1);
  await expect(linhaB).toContainText("Caneca Canais");

  // ---- Pedidos: o pedido do canal vira venda; um pedido com item sem vínculo fica pendente e se resolve ----
  await request.post(`${ml}/__fake/pedidos`, {
    data: [{
      ExtID: ext, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Comprador: "COMPRADOR.E2E", Frete: "0", Comissao: "7.20",
      Itens: [{ AnuncioExtID: `MLB${vendedor}1`, SKU: skuA, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Canais Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  await page.getByTestId("importar-pedidos").click();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: ext });
  await recarregarAte(page, () => expect(linhaP).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("A emitir");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "06-pedidos", info);

  // gaveta do pedido: linha do tempo, venda ligada e a NF-e
  await linhaP.first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${ext}`);
  await expect(detalhe).toContainText("Importado como a venda");
  await expect(detalhe.getByTestId("pedido-linha-tempo")).toContainText(ext);
  await expect(detalhe.getByTestId("pedido-nfe")).toHaveAttribute("data-nfe", "sem_nota");
  const linhaItem = detalhe.locator("li.lp").first();
  await expect(linhaItem.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
  await expect(linhaItem.getByTestId("campo-foto").locator("img")).toBeVisible();
  await expect(linhaItem).toContainText(/Total\s*R\$\s60,00/);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      await linhaItem.scrollIntoViewIfNeeded();
      await assentar(page);
      await info.attach(`pedido-canal-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
    },
    hasTouch ? { larguras: [page.viewportSize()!.width], redimensionar: false } : { larguras: [1920, 1366] },
  );
  expect(0, "temporário: força o envio do relatório com as capturas").toBe(1);
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // NF-e em lote: marca o pedido, emite (emissor simulado) e a nota autorizada vai ao canal
  if (celular) await page.getByRole("button", { name: "Selecionar", exact: true }).click();
  await page.getByRole("checkbox", { name: `Selecionar o pedido ${ext}` }).check();
  await page.getByTestId("canais-emitir-lote").first().click();
  const lote = page.getByTestId("canais-lote");
  await expect(lote).toHaveAttribute("data-status", "concluido", { timeout: 90_000 });
  await expect(lote.getByTestId("canais-lote-item")).toHaveCount(1);
  await expect(lote.locator('[data-status="autorizada"]')).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "08-lote-nfe", info);
  await page.getByTestId("canais-lote-fechar").click();
  await expect.poll(async () => (await (await request.get(`${ml}/__fake/nota?pedido=${ext}`)).json()).chave, { timeout: 60_000, intervals: [1500] }).toMatch(/^\d{44}$/);
  await esperarFechamentoDasFolhas(page);
  await page.goto("/canais/pedidos?busca=" + ext);
  await expect(page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: ext })).toContainText("Enviada ao canal", { timeout: 30_000 });

  // pedido com item sem vínculo: pendência com a ação «Vincular item»
  await request.post(`${ml}/__fake/anuncios`, { data: [anuncio(`MLB${vendedor}3`, "Garrafa Sem Produto", `SEM2-${run}`)] });
  const ext2 = `${ext}9`;
  await request.post(`${ml}/__fake/pedidos`, {
    data: [{
      ExtID: ext2, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Comprador: "COMPRADOR.E2E2", Frete: "0", Comissao: "7.20",
      Itens: [{ AnuncioExtID: `MLB${vendedor}3`, SKU: `SEM2-${run}`, Qtd: 1, Preco: "60.00", Titulo: "Garrafa Sem Produto" }],
      Cliente: { Nome: "Carlos Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  await page.getByTestId("importar-pedidos").click();
  await page.getByTestId("pedidos-filtro-pendentes").click();
  const linhaPend = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: ext2 });
  await recarregarAte(page, () => expect(linhaPend).toHaveCount(1, { timeout: 2000 }), { aposRecarregar: () => page.getByTestId("pedidos-filtro-pendentes").click() });
  await expect(linhaPend).toHaveCount(1);
  await linhaPend.first().click();
  const pend = page.getByTestId("pedido-pendencia");
  await expect(pend).toBeVisible();
  await expect(pend.getByTestId("pedido-vincular-item")).toBeVisible();
  await expect(pend.getByTestId("pedido-tentar")).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "09-pedido-pendencia", info);
  await pend.getByTestId("pedido-vincular-item").click();
  await expect(page).toHaveURL(/\/canais\/anuncios\?/);
  await expect(page.getByRole("heading", { level: 1, name: "Anúncios" })).toBeVisible();

  // ---- Configurações: preço, estoque, status e fiscal (emissão automática desligada) ----
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  await expect(page.getByTestId("cfg-preco")).toBeVisible();
  await expect(page.getByTestId("cfg-fiscal").getByRole("switch", { name: "Emissão automática" })).toHaveAttribute("aria-checked", "false");
  await expect(page.getByTestId("cfg-mapa-linha").first()).toBeVisible();
  await fotografar(page, "10-configuracoes", info);
  await page.getByLabel("Ajuste do canal (%)").fill("8");
  await page.getByRole("switch", { name: "Arredondar para ,90" }).click();
  await expect(page.getByTestId("cfg-savebar")).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await page.getByTestId("cfg-salvar").click();
  await expect(page.getByText("Configurações salvas.").first()).toBeVisible();
  await expect(page.getByTestId("cfg-savebar")).toHaveCount(0);
  await page.reload();
  await expect(page.getByLabel("Ajuste do canal (%)")).toHaveValue("8");

  // ---- Atividade: a sincronização aparece na aba Canais ----
  await page.goto("/canais");
  await expect(page.getByTestId("atividade-lista")).toBeVisible({ timeout: 30_000 });
  await fotografar(page, "11-atividade", info);
});
