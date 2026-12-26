import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (sugestoes-63): só para trazer as capturas do espelho; sai do branch antes de fechar. Falha de propósito no fim
// para o relatório ser enviado.
test("capturas", async ({ page, request }, info) => {
  const { toque, largura } = perfil(info);
  test.setTimeout(TEMPO.outro(600_000));
  const c = await empresaPorApi(request, { prefixo: "capturas", empresa: "Loja das Capturas", nome: "Dona das Capturas" }, info);
  const [loja] = await c.get("/lojas");
  const [unidade] = await c.get("/unidades");
  const prod = (nome: string) => c.post("/produtos", { nome, unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, minimo: "0", maximo: "100", atual: "5" }] });
  await prod("Furadeira de Impacto 750 W com Maleta e Jogo de Brocas para Concreto");
  await prod("Furadeira de Bancada");
  await entrar(page, c.email, { aguardarSaida: true });
  const larguras = toque ? [largura] : [1366];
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
  await foto("7-filtro-produto", async () => {
    await page.goto("/estoque/compras-produtos");
    await page.getByRole("button", { name: "Produto", exact: true }).click();
    if (toque) await campoBusca(page, toque, "Buscar produto").click();
    await caixaBusca(page, toque, "Buscar produto").fill("Fura");
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  await foto("8-filtro-espera", async () => {
    await page.goto("/estoque/lista-espera");
    const filtros = page.getByTestId("espera-filtros");
    await campoBusca(page, toque, "Produto", filtros).click();
    await caixaBusca(page, toque, "Produto", filtros).fill("Fura");
    await page.locator('[role="option"]').first().waitFor({ timeout: 15000 });
  });
  expect(false, "falha de propósito: envia as capturas").toBe(true);
});
