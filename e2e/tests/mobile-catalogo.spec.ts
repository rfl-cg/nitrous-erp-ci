import { expect, test, type APIRequestContext, type TestInfo } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CAT-01: catálogo público. A página que o cliente abre pelo link (sem login) e o gerador em Produtos.
// Roda no computador e em todos os perfis de toque; as asserções usam isMobile e a largura da janela, nunca o nome do perfil.

// PNG de 1 x 1 pixel
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

async function preparar(request: APIRequestContext, info: TestInfo) {
  const x = await empresaPorApi(request, { prefixo: "catalogo", empresa: "Catálogo E2E", nome: "Dono Catálogo", base }, info);
  const lojas = await x.get("/lojas");
  const unidades = await x.get("/unidades");
  const prod = async (nome: string, atual: string) =>
    (await x.post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "2,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual }] })).id as string;
  const arroz = await prod("Arroz catálogo 5 kg", "8");
  await prod("Feijão catálogo 1 kg", "5");
  await prod("Farinha catálogo esgotada", "0");
  const foto = await request.post(base + `/v1/produtos/${arroz}/fotos`, { headers: x.cabecalho, multipart: { arquivo: { name: "arroz.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  return x;
}

test("catálogo público: o cliente vê foto, código, unidade, preço e «disponível», sem custo; link revogado some", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const x = await preparar(request, info);
  const link = await x.post("/catalogos", { nome: "Lista de teste", filtros: { so_com_saldo: false }, validade_dias: 3, com_contato: true });
  expect(link.url).toContain("/catalogo/");

  // sem login: o endereço do link abre direto
  await page.goto(`/catalogo/${link.token}`);
  await expect(page.getByTestId("catalogo-publico")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Lista de teste");
  const itens = page.getByTestId("catalogo-item");
  await expect(itens).toHaveCount(3);
  const arroz = itens.filter({ hasText: "Arroz catálogo 5 kg" });
  await expect(arroz).toContainText("R$");
  await expect(arroz).toContainText("Disponível");
  await expect(arroz.locator("img")).toBeVisible();
  await expect(itens.filter({ hasText: "Farinha catálogo esgotada" })).toContainText("Indisponível");
  // nunca custo nem estoque exato
  const texto = (await page.getByTestId("catalogo-publico").innerText()).toLowerCase();
  expect(texto).not.toContain("custo");
  expect(texto).not.toContain("estoque");
  await semRolagemLateral(page, { repetir: true });

  // a busca filtra por nome ou código
  await page.getByLabel("Buscar produto ou código").fill("feijao");
  await expect(itens).toHaveCount(1);
  await expect(itens.first()).toContainText("Feijão catálogo 1 kg");
  await page.getByLabel("Buscar produto ou código").fill("zzzz");
  await expect(page.getByText("Nenhum produto com esse nome ou código.")).toBeVisible();

  // celular e tablet: alvos de toque de 44 px no botão e na busca
  if (info.project.use.isMobile || (page.viewportSize()?.width ?? 1200) < 900) {
    const caixa = await page.getByLabel("Buscar produto ou código").boundingBox();
    expect(caixa!.height).toBeGreaterThanOrEqual(43.5); // tolerância de helpers/layout.ts para o alvo de 44 px
  }

  // PDF do link e foto: abertos sem login
  const pdf = await request.get(`${base}/v1/publico/catalogo/${link.token}/pdf`);
  expect(pdf.ok()).toBeTruthy();
  expect((await pdf.body()).subarray(0, 4).toString()).toBe("%PDF");
  const json = await (await request.get(`${base}/v1/publico/catalogo/${link.token}`)).json();
  expect(JSON.stringify(json)).not.toMatch(/custo|estoque|"atual"/i);

  // revogar: a página passa a dizer que o link não existe
  const rev = await request.post(`${base}/v1/catalogos/${link.id}/revogar`, { headers: x.cabecalho });
  expect(rev.ok()).toBeTruthy();
  await page.reload();
  await expect(page.getByTestId("catalogo-nao-encontrado")).toBeVisible();
  await semRolagemLateral(page, { repetir: true });
  expect((await request.get(`${base}/v1/publico/catalogo/${link.token}`)).status()).toBe(404);
});

test("catálogo: gerar o link com QR em Produtos, abrir pelo link e revogar", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const x = await preparar(request, info);
  await entrar(page, x.email, { aguardarSaida: true });
  await page.goto("/itens/produtos");
  await page.getByRole("button", { name: "Mais" }).click();
  await page.getByRole("button", { name: "Catálogo para o cliente" }).click();
  const gerador = page.getByTestId("catalogo-gerador");
  await expect(gerador).toBeVisible();
  await gerador.getByPlaceholder("Ex.: Atacado de dezembro").fill("Link do E2E");
  await gerador.getByRole("switch", { name: "Só com saldo" }).click();
  await gerador.getByRole("button", { name: "Gerar link com QR" }).click();

  const criado = page.getByTestId("catalogo-criado");
  await expect(criado).toBeVisible();
  await expect(criado.getByRole("img", { name: "QR code do catálogo" })).toBeVisible();
  const url = await criado.getByLabel("Endereço do catálogo").inputValue();
  expect(url).toContain("/catalogo/");
  await expect(gerador.getByRole("list", { name: "Links gerados" }).or(gerador.locator(".cat-lista li"))).toContainText("Link do E2E");
  if ((page.viewportSize()?.width ?? 1200) < 900) await semRolagemLateral(page, { repetir: true });

  // o cliente abre o link sem login (outro navegador); «só com saldo» tira o produto zerado
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const cliente = await ctx.newPage();
    await cliente.goto(new URL(url).pathname);
    await expect(cliente.getByTestId("catalogo-item")).toHaveCount(2);
    await expect(cliente.getByText("Farinha catálogo esgotada")).toHaveCount(0);

    // revogar pela lista; o cliente recarrega e não vê mais
    await gerador.locator(".cat-lista li").filter({ hasText: "Link do E2E" }).getByRole("button", { name: /Revogar/ }).click();
    await page.getByRole("button", { name: "Revogar", exact: true }).click();
    await expect(gerador.locator(".cat-lista li").filter({ hasText: "Link do E2E" })).toContainText("Revogado");
    await cliente.reload();
    await expect(cliente.getByTestId("catalogo-nao-encontrado")).toBeVisible();
  } finally {
    await ctx.close();
  }
});
