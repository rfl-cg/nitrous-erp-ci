import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";

// DUP-34: a imagem protegida (anexo que exige login) e a prévia de arquivo local usam o mesmo hook (lib/imagem.ts).
// Mesmas imagens, mesmos lugares: ficha do cliente, ficha do item, prévia no formulário do cliente e do item.
// A prévia não pode piscar: a URL local não muda enquanto a pessoa digita (antes nascia a cada pintura).

const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const arquivo = { name: "foto.png", mimeType: "image/png", buffer: png };

test("fichas do cliente e do item baixam a foto com a sessão e a mostram", async ({ page }) => {
  const run = randomUUID().slice(0, 8);
  const mail = `imagem.${run}@nitrous.test`;
  await cadastrarEmpresa(page, `Imagem ${run}`, mail);
  const api = await apiLogada(page.request, mail, { verificarGet: true });
  const h = api.cabecalho;

  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: `Cliente Foto ${run}` });
  const sc = await page.request.put(`/v1/clientes/${cliente.id}/foto`, { headers: h, multipart: { arquivo } }); // a foto do cadastro é PUT (substitui)
  expect(sc.ok(), await sc.text()).toBeTruthy();
  await page.goto(`/cadastros/clientes/${cliente.id}`);
  const avatar = page.locator("img.big-avatar, .cad-cel img.cf-foto"); // no celular a foto fica nos dados cadastrais
  await expect(avatar).toBeVisible();
  await expect(avatar).toHaveAttribute("src", /^blob:/);
  await expect.poll(() => avatar.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);

  const lojaId = (await api.get("/lojas"))[0].id; // o item novo exige ao menos uma loja
  const item = await api.post("/produtos", { nome: `Item Foto ${run}`, custo: "3,00", lojas: [{ loja_id: lojaId, atual: "1" }] });
  const si = await page.request.post(`/v1/produtos/${item.id}/fotos`, { headers: h, multipart: { arquivo } });
  expect(si.ok(), await si.text()).toBeTruthy();
  await page.goto(`/itens/produtos/${item.id}`);
  // CEL-09A: na ficha do celular a foto é a do cartão do topo
  const foto = (await ehCelular(page)) ? page.getByTestId("ficha-foto").locator("img") : page.locator(".foto-prod img");
  await expect(foto).toBeVisible();
  await expect(foto).toHaveAttribute("src", /^blob:/);
  await expect.poll(() => foto.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
});

test("a prévia da foto no formulário não troca de URL enquanto se digita", async ({ page, isMobile }) => {
  test.skip(isMobile, "o formulário do cliente é em etapas no toque; a prévia do item cobre o toque");
  const run = randomUUID().slice(0, 8);
  await cadastrarEmpresa(page, `Previa ${run}`, `previa.${run}@nitrous.test`);

  await page.goto("/cadastros/clientes/novo?completo=1"); // o cadastro novo abre em etapas; o formulário completo tem a foto e o nome na mesma tela
  await page.locator("label.photo input[type=file]").setInputFiles(arquivo);
  const previa = page.locator("label.photo img");
  await expect(previa).toHaveAttribute("src", /^blob:/);
  const antes = await previa.getAttribute("src");
  await page.getByLabel("Nome", { exact: false }).first().fill("Digitando algo");
  await expect(previa).toHaveAttribute("src", antes!);
});

test("a prévia da foto nova no formulário do item some do render e não pisca", async ({ page }) => {
  const run = randomUUID().slice(0, 8);
  await cadastrarEmpresa(page, `PreviaItem ${run}`, `previaitem.${run}@nitrous.test`);

  await page.goto("/itens/produtos/novo");
  await page.getByTestId("fotos").setInputFiles(arquivo);
  const previa = page.locator(".foto img").first();
  await expect(previa).toHaveAttribute("src", /^blob:/);
  const antes = await previa.getAttribute("src");
  await page.getByLabel("Nome", { exact: false }).first().fill(`Digitando ${run}`);
  await expect(previa).toHaveAttribute("src", antes!);
  await semRolagemLateral(page, { referencia: "janela" });
});
