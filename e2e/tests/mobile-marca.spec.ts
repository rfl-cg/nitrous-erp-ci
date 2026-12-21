import { hoje } from "./datas";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";

// CF-07: logomarca da empresa (enviar, cortar, ver na impressão, remover). Roda no desktop e nos perfis de toque.
test("logomarca da loja: enviar, cortar, imprimir e remover", async ({ browser }, info) => {
  const u = info.project.use;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const page = await ctx.newPage();
  await page.addInitScript(() => (window.print = () => {}));
  const largura = u.viewport?.width ?? 1280;
  const toque = !!u.hasTouch;
  const clicar = (l: ReturnType<typeof page.getByRole>) => (toque ? l.tap() : l.click());
  const email = emailUnico("marca", info);

  await cadastrarEmpresa(page, "Empresa Marca", email, { nome: "Admin Marca" });
  const { get, post } = await apiLogada(page.request, email);
  const pessoa = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Marca" });
  const lojas = await get("/lojas");
  const servico = await post("/servicos", { nome: "Servico Marca", valor_venda: "10", lojas: [{ loja_id: lojas[0].id }] });
  const pedido = await post("/orcamentos", { cliente_id: pessoa.id, data: hoje(), itens: [{ item_id: servico.id, quantidade: "1" }] });

  await page.goto("/configuracoes/marca");
  await expect(page.getByText("Nenhuma logomarca enviada.")).toBeVisible();
  const png = await page.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = 240;
    c.height = 100;
    const x = c.getContext("2d")!;
    x.fillStyle = "#146c50";
    x.fillRect(0, 0, 240, 100);
    x.fillStyle = "white";
    x.font = "bold 28px sans-serif";
    x.fillText("EMPRESA", 40, 60);
    return c.toDataURL().split(",")[1];
  });
  await page.getByLabel("Selecionar imagem", { exact: true }).setInputFiles({ name: "marca.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") });
  await expect(page.getByRole("img", { name: "Logomarca atual", exact: true })).toBeVisible();
  await expect(page.getByRole("img", { name: "Logomarca da empresa", exact: true })).toBeVisible();

  for (const control of await page.locator(".fsec button,.fsec input").all()) {
    const box = await control.boundingBox();
    expect(box).toBeTruthy();
    conferirAlturaDeToque(box!.height);
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(largura);
  }
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { referencia: "janela" });
  }

  await page.getByLabel("Proporção do corte").selectOption("16:7");
  await clicar(page.getByRole("button", { name: "Cortar imagem", exact: true }));
  // o corte decodifica a imagem, gera o PNG e só então envia (PUT): o botão «Remover» já está habilitado desde o primeiro envio,
  // então esperar por ele deixava o goto abaixo abortar o PUT em andamento. Espera a resposta do envio.
  const corteGravado = page.waitForResponse((r) => r.request().method() === "PUT" && /\/lojas\/[^/]+\/logo/.test(r.url()));
  await clicar(page.getByRole("button", { name: "Cortar", exact: true }));
  expect((await corteGravado).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Remover logomarca" })).toBeEnabled();

  await page.goto(`/imprimir/orcamento?ids=${pedido.id}`);
  await expect(page.getByTestId("documento").getByRole("img", { name: "Logomarca da empresa" })).toBeVisible();

  await page.goto("/configuracoes/marca");
  await clicar(page.getByRole("button", { name: "Remover logomarca" }));
  await clicar(page.getByRole("button", { name: "Remover", exact: true }));
  await expect(page.getByText("Nenhuma logomarca enviada.")).toBeVisible();
  await ctx.close();
});
