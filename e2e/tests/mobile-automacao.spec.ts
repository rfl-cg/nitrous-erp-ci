import { confirmarNoCelular } from "./helpers/acesso";
import { API_BASE } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { medirLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";

// CON-06: automação aberta. Criar a «chave para automação», assinar um gatilho como o Zapier faz (REST hook com a chave), ver os
// cartões do Zapier, Make e n8n na Central de integrações com o passo a passo, e «Enviar exemplo» na assinatura. Roda no
// computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco). O destino é uma porta fechada do contêiner da API
// (o ambiente dev aceita http local): o exemplo falha de forma previsível, e a tela mostra o motivo.

test("automação: chave, assinatura, cartões da Central, guia e enviar exemplo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const { email } = await empresaPorApi(request, { prefixo: "automacao", empresa: "Automação E2E", nome: "Operador Automação", base: API_BASE }, info);
  await entrar(page, email, { exato: true, titulo: "Operador" });

  // 1) a chave para automação sai pela tela das chaves
  await page.goto("/configuracoes/chaves-api");
  await page.getByTestId("nova-chave").click();
  await page.getByPlaceholder("Claude do escritório").fill("Zapier E2E");
  await page.getByTestId("chave-automacao").check();
  // o texto da opção quebra dentro da janela em qualquer largura (o `.ck` do computador não quebra linha)
  const janela = page.getByRole("dialog");
  const caixa = (await janela.boundingBox())!;
  for (const texto of [/Chave para automação/, /Só assina os eventos/]) {
    const r = (await janela.getByText(texto).boundingBox())!;
    expect(r.x + r.width).toBeLessThanOrEqual(caixa.x + caixa.width);
  }
  await page.getByRole("button", { name: "Criar chave" }).click();
  const chave = ((await page.getByTestId("chave-criada").textContent()) ?? "").trim();
  expect(chave).toMatch(/^nk_/);
  await page.getByRole("button", { name: "Chave salva" }).click();
  await expect(page.getByText("Automação", { exact: true })).toBeVisible();

  // 2) o Zapier assina o gatilho com a chave (a chave só serve para as rotas de automação)
  const h = { Authorization: `Bearer ${chave}` };
  const gatilhos = await request.get(API_BASE + "/v1/automacao/gatilhos", { headers: h });
  expect(gatilhos.ok(), await gatilhos.text()).toBeTruthy();
  expect(((await gatilhos.json()) as { tipo: string }[]).some((g) => g.tipo === "venda.criada")).toBeTruthy();
  const sem = await request.get(API_BASE + "/v1/webhooks", { headers: h });
  expect(sem.status()).toBe(401);
  const ass = await request.post(API_BASE + "/v1/automacao/assinaturas", { headers: h, data: { plataforma: "zapier", evento: "venda.criada", url: "http://127.0.0.1:9/hook" } });
  expect(ass.status(), await ass.text()).toBe(201);

  // 3) a Central mostra os três cartões; o do Zapier já aparece conectado
  await page.goto("/configuracoes/integracoes");
  const lista = page.getByTestId("int-lista");
  await expect(lista.getByTestId("int-app-zapier")).toContainText("Conectada");
  await expect(lista.getByTestId("int-app-make")).toContainText("Disponível");
  await expect(lista.getByTestId("int-app-n8n")).toContainText("Disponível");
  await page.getByRole("button", { name: /^Automação \d+$/ }).click(); // o chip da categoria; a loja se chama «Automação E2E»
  await expect(lista.getByTestId("int-app-make")).toBeVisible();
  await expect(lista.getByTestId("int-app-ml")).toHaveCount(0);
  const problemas = await medirLayout(page, { formularios: true });
  expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);

  // 4) o cartão do Make traz o passo a passo
  await lista.getByTestId("int-app-make").click();
  const gavetaMake = page.getByRole("dialog", { name: /Integração Make/ }).or(page.getByRole("complementary", { name: /Integração Make/ }));
  await expect(gavetaMake.getByTestId("int-guia")).toContainText("Crie a chave de API");
  await expect(gavetaMake.getByTestId("int-guia").locator("li")).toHaveCount(5);
  await page.keyboard.press("Escape");

  // 5) o do Zapier mostra a assinatura e envia o exemplo (o destino recusa a conexão: o motivo aparece)
  await lista.getByTestId("int-app-zapier").click();
  const gaveta = page.getByRole("dialog", { name: /Integração Zapier/ }).or(page.getByRole("complementary", { name: /Integração Zapier/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta).toContainText("Zapier: venda.criada");
  await gaveta.getByTestId("int-enviar-exemplo").click();
  await confirmarNoCelular(page, "Enviar exemplo");
  await expect(page.getByText(/O destino não recebeu|Exemplo enviado/)).toBeVisible();
  await gaveta.getByRole("tab", { name: "Atividade" }).click();
  await expect(gaveta).toContainText("venda.criada");
  const problemasGaveta = await medirLayout(page, { formularios: true });
  expect(toque ? problemasGaveta : problemasGaveta.filter((x) => x.startsWith("rolagem"))).toEqual([]);
});
