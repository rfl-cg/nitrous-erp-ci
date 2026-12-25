import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// CF-13: configurar os avisos por e-mail na tela e conferir no Mailpit que o aviso chega uma vez só.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("avisos por e-mail: liga o de estoque, a rotina avisa uma vez e só uma", async ({ page, request }, info) => {
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "avisos", empresa: "Avisos E2E", nome: "Operador Avisos", base }, info);

  // um produto abaixo do mínimo na loja da empresa
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await request.post(base + "/v1/produtos", {
    headers: h,
    data: { nome: "Arroz do aviso", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "5", maximo: "100", atual: "1" }] },
  });
  expect(p.ok(), await p.text()).toBeTruthy();

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/avisos-email");
  await expect(page.getByRole("heading", { level: 1, name: "Avisos por e-mail" })).toBeVisible();
  // os interruptores e os botões da tela têm alvo de 44 px no toque (M-17)
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  // aviso ligado sem ninguém para receber: a API recusa e a tela mostra o motivo
  await page.getByRole("switch", { name: /estoque abaixo do mínimo/i }).click();
  await page.getByRole("button", { name: "Salvar avisos" }).click();
  await expect(page.getByRole("alert")).toContainText("destinatário");
  await page.getByLabel(/Operador Avisos/).check();
  await page.getByRole("button", { name: "Salvar avisos" }).click();
  await expect(page.getByText("Avisos salvos.")).toBeVisible();

  // a configuração volta do servidor ao recarregar
  await page.reload();
  await expect(page.getByRole("switch", { name: /estoque abaixo do mínimo/i })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByLabel(/Operador Avisos/)).toBeChecked();
  // sem rolagem lateral
  await semRolagemLateral(page);

  const mensagensAnteriores = new Set((await emailsPara(request, email)).map(({ ID }) => ID));
  // dispara a rotina duas vezes (rota só de dev/teste): chega um e-mail só
  for (let i = 0; i < 2; i++) {
    const x = await request.post(base + "/v1/config/avisos-email/executar", { headers: h });
    expect(x.ok(), await x.text()).toBeTruthy();
  }
  const mensagens = async () => (await emailsPara(request, email)).filter(({ ID }) => !mensagensAnteriores.has(ID));
  await expect.poll(async () => (await mensagens()).length, { timeout: 20_000 }).toBeGreaterThanOrEqual(1);
  await page.waitForTimeout(1500);
  const msgs = await mensagens();
  expect(msgs).toHaveLength(1);
  expect(msgs[0].Subject).toContain("estoque abaixo do mínimo");
  const corpo = await textoDoEmail(request, msgs[0].ID);
  expect(corpo).toContain("Arroz do aviso");
});
