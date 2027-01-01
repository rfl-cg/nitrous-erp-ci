import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// UI-14: ações da foto do produto («Mover», «Tornar principal», «Excluir foto»). No toque não há hover: ficam sempre
// visíveis numa faixa embaixo da foto, com alvos de 44 px. No computador continuam aparecendo só com o mouse em cima.

// PNG de 1×1 pixel
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("fotos do produto: ações visíveis e de 44 px no toque; só com o mouse no computador", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "fotos", empresa: "Fotos E2E", nome: "Dono Fotos", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const produto = await post("/produtos", { nome: "Caneca com fotos", unidade_id: unidades[0].id, custo: "5,00", despesas_acessorias: "0", valor_venda: "10,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "1" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/itens/produtos/${produto.id}/editar`);
  await page.getByTestId("fotos").setInputFiles([
    { name: "a.png", mimeType: "image/png", buffer: PNG },
    { name: "b.png", mimeType: "image/png", buffer: PNG },
  ]);
  await abrirParteDoItem(page, "Fotos"); // CEL-09B: no celular o cadastro é em partes
  const fotos = page.locator(".foto:not(.add)");
  await expect(fotos).toHaveCount(2);
  await fotos.first().scrollIntoViewIfNeeded();
  const principal = page.locator(".foto.principal");
  await expect(principal).toHaveCount(1);

  const segunda = fotos.nth(1);
  const tornar = segunda.getByRole("button", { name: "Tornar principal" });
  const ids = async (): Promise<string[]> => ((await get(`/produtos/${produto.id}`)).fotos as { id: string }[]).map((f) => f.id);
  const antes = await ids();
  expect(antes).toHaveLength(2);
  if (toque) {
    await expect(segunda.locator(".acts")).toHaveCSS("opacity", "1");
    const caixaImg = (await segunda.locator("img").boundingBox())!;
    for (const b of await segunda.locator(".acts button").all()) {
      await expect(b).toBeVisible();
      const c = (await b.boundingBox())!;
      conferirAlturaDeToque(c.width);
      conferirAlturaDeToque(c.height);
      expect(c.y).toBeGreaterThanOrEqual(caixaImg.y + caixaImg.height - 1); // a faixa fica embaixo, não cobre a imagem
    }
    await semRolagemLateral(page, { mensagem: "rolagem lateral nas fotos do produto" });
  } else {
    await page.mouse.move(0, 0);
    await expect(segunda.locator(".acts")).toHaveCSS("opacity", "0");
    await segunda.hover();
    await expect(segunda.locator(".acts")).toHaveCSS("opacity", "1");
  }

  // «Tornar principal»: a segunda foto ganha o selo e vai para a frente
  await tornar.click();
  await expect(principal).toHaveCount(1);
  await expect(fotos.first()).toHaveClass(/principal/);
  await expect.poll(ids).toEqual([antes[1], antes[0]]);

  // «Excluir foto» apaga a que não é principal
  const outra = fotos.nth(1);
  if (!toque) await outra.hover();
  await outra.getByRole("button", { name: "Excluir foto" }).click();
  await expect(fotos).toHaveCount(1);
  await expect.poll(ids).toEqual([antes[1]]);
  if (toque) await semRolagemLateral(page, { mensagem: "rolagem lateral depois de excluir a foto" });
});
