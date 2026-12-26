import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { campoBusca } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (sugestoes-63): só para trazer as capturas do espelho; sai do branch antes de fechar. Falha de propósito no fim
// para o relatório ser enviado.
test("capturas", async ({ page, request }, info) => {
  const { toque, largura } = perfil(info);
  test.setTimeout(TEMPO.outro(900_000));
  const c = await empresaPorApi(request, { prefixo: "capturas", empresa: "Loja das Capturas", nome: "Dona das Capturas" }, info);
  const [loja] = await c.get("/lojas");
  const [unidade] = await c.get("/unidades");
  const prod = (nome: string) => c.post("/produtos", { nome, unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, minimo: "0", maximo: "100", atual: "5" }] });
  const produto = await prod("Furadeira de Impacto 750 W com Maleta e Jogo de Brocas para Concreto");
  await prod("Furadeira de Bancada");
  for (const nome of ["Mercado Aurora", "Mercado Boreal", "Mercado Central de Abastecimento e Distribuição Norte Sul", "Mercado Dois Irmãos"]) await c.post("/clientes", { tipo_pessoa: "PF", nome });
  await entrar(page, c.email, { aguardarSaida: true });
  const larguras = toque ? [largura] : [1920, 1366];
  const foto = async (nome: string, preparar: () => Promise<void>) => {
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      try {
        await preparar();
        await aplicarTema(page, tema);
        await assentar(page);
        await info.attach(`cap ${width}-${tema}-${nome}`, { body: await page.screenshot({ type: "jpeg", quality: 60, scale: "css" }), contentType: "image/jpeg" });
      } catch (e) {
        await info.attach(`cap ${width}-${tema}-${nome}-FALHOU`, { body: Buffer.from(String(e)), contentType: "text/plain" });
      }
    }, { larguras, redimensionar: !toque });
  };
  await foto("1-lista", async () => {
    await page.goto("/cadastros/clientes");
    await page.getByTestId("busca-lista").fill("Mercado");
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  await foto("2-global", async () => {
    await page.goto("/");
    await page.getByTestId("busca-global").click();
    await page.getByRole("textbox", { name: "Busca global" }).fill("furadeira");
    await page.locator(".cmdk-list .cp-foto").first().waitFor({ timeout: 15000 });
  });
  await foto("3-plano", async () => {
    await page.goto("/financeiro/contas-a-pagar/novo");
    await page.getByTestId("lanc-plano").click();
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  await foto("4-produto", async () => {
    await page.goto("/estoque/ajustes/novo");
    const rotulo = "Buscar produto por nome, código ou leitor";
    await campoBusca(page, toque, rotulo).click();
    await (toque ? page.getByRole("dialog", { name: rotulo, exact: true }).getByRole("textbox") : page.getByRole("textbox", { name: rotulo })).fill("furad");
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  await foto("5-espera", async () => {
    await page.goto(`/itens/produtos/${produto.id}`);
    await page.getByTestId("ficha-espera").click();
    const janela = page.getByRole("dialog", { name: "Avisar quando chegar" });
    await campoBusca(page, toque, "Cliente", janela).click();
    await (toque ? page.getByRole("dialog", { name: "Cliente", exact: true }).getByRole("textbox") : janela.getByRole("textbox", { name: "Cliente" })).fill("Mercado");
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  expect(false, "falha de propósito: envia as capturas").toBe(true);
});
