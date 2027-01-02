import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { semArrastar, verificaLayout } from "./helpers/layout";
import { recarregarAte } from "./helpers/esperas";
import { fotografar } from "./helpers/capturas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { ehCelular } from "./helpers/navegacao";
import { botaoMaisDaLista, itemDoMais } from "./helpers/cadastro";

// CV-08: publicar anúncio no Mercado Livre pelo produto e pela lista de anúncios. Tudo contra o Mercado Livre FALSO (api/cmd/mlfake,
// subido pela scripts/ci-local.sh; nunca o real): categoria sugerida, atributos obrigatórios, tarifa, fotos, recusa do canal por
// campo, correção e publicação sem duplicar. Computador e perfis de toque (o teste olha o toque e a largura, não o nome do perfil).
// E2E_CV_FOTOS=<pasta> grava capturas de cada passo (conferência visual, não faz parte da CI).

const ml = process.env.E2E_ML_URL ?? "";
const tema = process.env.E2E_CV_TEMA ?? "";

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

// PNG de 1×1 pixel
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

test("publicar anúncio: da ficha do produto e da lista, com atributos, recusa por campo e correção", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `8${String(Date.now()).slice(-8)}`;
  const codA = `PUB-A-${run}`.toUpperCase();
  const codB = `PUB-B-${run}`.toUpperCase();

  // ---- preparo por API: dois produtos com foto e o Mercado Livre falso ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "publicar", empresa: "Publicar E2E", nome: "Dono Publicar", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const produto = async (nome: string, codigo: string) => {
    const x = await request.post(api + "/v1/produtos", { headers: h, data: { nome, codigo, codigo_barras: "", descricao: `Descrição de ${nome}`, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "50,00", precos: [{ tabela_id: tabelas[0].id, valor: "150,00" }], lojas: [{ loja_id: lojas[0].id, atual: "12" }] } });
    expect(x.ok(), await x.text()).toBeTruthy();
    const p = await x.json();
    const f = await request.post(`${api}/v1/produtos/${p.id}/fotos`, { headers: h, multipart: { arquivo: { name: "frente.png", mimeType: "image/png", buffer: PNG } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    return p as { id: string };
  };
  const tenis = await produto("Tênis Corrida E2E", codA);
  const caneca = await produto("Caneca Porcelana E2E", codB);
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });

  if (tema) await page.addInitScript((t) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: t })), tema);
  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- conectar a conta (OAuth falso) ----
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page.getByTestId("conta-canal")).toHaveCount(1, { timeout: 30_000 });

  // ---- 1. da ficha do produto: categoria sugerida, atributos obrigatórios e publicação ----
  await page.goto(`/itens/produtos/${tenis.id}`);
  // CEL-09A: na ficha do celular a publicação fica em «Mais ações»
  if (await ehCelular(page)) {
    await botaoMaisDaLista(page).click();
    await itemDoMais(page, "Publicar no canal").click();
  } else await page.getByTestId("ficha-publicar-canal").click();
  await expect(page).toHaveURL(/\/canais\/anuncios/);
  const gaveta = page.getByTestId("publicar-anuncio");
  await expect(gaveta).toBeVisible();
  const titulo = gaveta.getByTestId("pub-titulo");
  await expect(titulo).toHaveValue("Tênis Corrida E2E", { timeout: 30_000 });
  await expect(gaveta.getByTestId("pub-cat-opcao").first()).toBeVisible({ timeout: 30_000 });
  await fotografar(page, "01-produto", info, "pub");
  await gaveta.getByTestId("pub-cat-opcao").first().click();
  await expect(gaveta.getByTestId("pub-categoria")).toContainText("Calçados, Roupas e Bolsas › Calçados › Tênis");
  await expect(gaveta.getByTestId("pub-faltam")).toContainText("2 atributos obrigatórios faltam");
  await expect(gaveta.getByTestId("pub-attr-BRAND")).toBeVisible();
  await expect(gaveta.getByTestId("pub-attr-GENDER")).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "02-atributos", info, "pub");

  // faltando atributo obrigatório não avança, e o erro aparece no campo
  await gaveta.getByTestId("pub-continuar").click();
  await expect(gaveta.getByText("Obrigatório nesta categoria.")).toHaveCount(2);
  await gaveta.getByTestId("pub-attr-BRAND").fill("Marca Exemplo");
  await gaveta.getByTestId("pub-attr-GENDER").selectOption({ label: "Masculino" });
  await gaveta.getByTestId("pub-continuar").click();

  // passo 2: preço pela regra, tarifa do canal, estoque pelo saldo
  await expect(gaveta.getByTestId("pub-calculo")).toContainText("R$ 150,00");
  await expect(gaveta.getByTestId("pub-tipo")).toHaveCount(2);
  await expect(gaveta.getByTestId("pub-tipo").first()).toContainText("Clássico");
  await expect(gaveta.getByTestId("pub-calculo")).toContainText("R$ 17,25");
  await expect(gaveta.getByTestId("pub-estoque")).toContainText("12 un.");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "03-preco", info, "pub");
  await gaveta.getByTestId("pub-tipo").nth(1).click();
  await expect(gaveta.getByTestId("pub-calculo")).toContainText("R$ 24,75");
  await gaveta.getByTestId("pub-continuar").click();

  // passo 3: revisão e publicação
  const revisao = gaveta.getByTestId("pub-revisao");
  await expect(revisao).toContainText("Tênis Corrida E2E");
  await expect(revisao).toContainText("Premium");
  await expect(revisao).toContainText("12 un.");
  await expect(revisao.getByTestId("campo-foto").locator("img")).toBeVisible();
  await expect(gaveta.getByTestId("pub-pendencias")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "04-revisao", info, "pub");
  await gaveta.getByTestId("pub-publicar").click();
  await expect(gaveta.getByTestId("pub-publicada")).toBeVisible({ timeout: 60_000 });
  await expect(gaveta.getByTestId("pub-publicada")).toContainText("MLB");
  await fotografar(page, "05-publicada", info, "pub");
  await gaveta.getByRole("button", { name: "Concluir" }).click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  let publicados = await (await request.get(`${ml}/__fake/publicados`)).json();
  expect(publicados).toHaveLength(1);
  // a marca única da publicação (NTX-…) vai em seller_custom_field; o SKU do produto vai no atributo SELLER_SKU (CV-08, revisão)
  expect(publicados[0]).toMatchObject({ title: "Tênis Corrida E2E", price: 150, available_quantity: 12, listing_type_id: "gold_pro", seller_custom_field: expect.stringMatching(/^NTX-/) });
  expect(publicados[0].attributes).toEqual(expect.arrayContaining([expect.objectContaining({ id: "SELLER_SKU", value_name: codA })]));
  expect(publicados[0].pictures).toHaveLength(1);

  // o anúncio publicado entra na lista, já ligado ao produto
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Tênis Corrida E2E" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }), { tentativas: 6, intervalo: 2000 });
  await expect(linhaA).toHaveCount(1);
  await expect(linhaA).toContainText("Tênis Corrida E2E");
  await linhaA.getByTestId("campo-foto").scrollIntoViewIfNeeded(); // a foto só baixa perto da tela
  await expect(linhaA.getByTestId("campo-foto").locator("img")).toBeVisible();
  // as ações do anúncio ficam à vista, sem rolar a lista de lado (tablet em 820 e 1024 px)
  for (const acao of [linhaA.getByRole("button", { name: "Editar vínculo" }), linhaA.getByRole("button", { name: /^Mais ações do anúncio/ })]) await semArrastar(acao, "lista de anúncios");

  // ---- 2. da lista de anúncios: o canal recusa um atributo, o erro volta no campo, corrige e publica uma vez só ----
  await page.getByTestId("publicar-produto").click();
  const g2 = page.getByTestId("publicar-anuncio");
  await expect(g2).toBeVisible();
  const rotulo = "Produto a publicar";
  if (hasTouch) {
    await page.getByRole("button", { name: rotulo }).click();
    await page.getByRole("dialog", { name: rotulo }).locator("input").fill("Caneca Porcelana");
  } else {
    await page.getByRole("textbox", { name: rotulo }).fill("Caneca Porcelana");
  }
  await page.getByRole("option", { name: /Caneca Porcelana E2E/ }).click();
  await expect(g2.getByTestId("pub-titulo")).toHaveValue("Caneca Porcelana E2E", { timeout: 30_000 });
  // FOTO-64: o produto escolhido para publicar aparece com a foto (aberto pela ficha, só o seletor de fotos aparece neste passo)
  await expect(g2.getByTestId("pub-produto").getByTestId("campo-foto").locator("img")).toBeVisible();
  await g2.getByTestId("pub-titulo").fill("Caneca de Porcelana Branca 300ml");
  await g2.getByTestId("pub-cat-opcao").first().click();
  await expect(g2.getByTestId("pub-categoria")).toContainText("Canecas");
  await g2.getByTestId("pub-attr-BRAND").fill("invalido"); // cenário do canal falso: valor que o Mercado Livre recusa
  await g2.getByTestId("pub-continuar").click();
  await g2.getByTestId("pub-continuar").click();
  await expect(g2.getByTestId("pub-revisao")).toContainText("Caneca de Porcelana Branca 300ml");
  await g2.getByTestId("pub-publicar").click();
  await expect(g2.getByTestId("pub-falhou")).toBeVisible({ timeout: 60_000 });
  await expect(g2.getByTestId("pub-falhou")).toContainText("Valor não aceito pelo Mercado Livre");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "06-recusada", info, "pub");
  expect(await (await request.get(`${ml}/__fake/publicados`)).json()).toHaveLength(1);
  await g2.getByTestId("pub-corrigir").click();
  await expect(g2.getByTestId("pub-categoria")).toContainText("Canecas");
  await g2.getByTestId("pub-attr-BRAND").fill("Porcelana Boa");
  await g2.getByTestId("pub-continuar").click();
  await g2.getByTestId("pub-continuar").click();
  await g2.getByTestId("pub-publicar").click();
  await expect(g2.getByTestId("pub-publicada")).toBeVisible({ timeout: 60_000 });
  await g2.getByRole("button", { name: "Concluir" }).click();
  publicados = await (await request.get(`${ml}/__fake/publicados`)).json();
  expect(publicados).toHaveLength(2);
  expect(publicados[1]).toMatchObject({ title: "Caneca de Porcelana Branca 300ml", seller_custom_field: expect.stringMatching(/^NTX-/) });
  expect(publicados[1].attributes).toEqual(expect.arrayContaining([expect.objectContaining({ id: "SELLER_SKU", value_name: codB })]));
  void caneca;
});
