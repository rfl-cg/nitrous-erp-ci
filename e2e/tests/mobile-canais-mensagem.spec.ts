import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// V-04 (base): Configurações › Canais de mensagem. Roda no computador e nos perfis de toque (mobile-*.spec.ts liga os três).
// A API de teste tem o provedor falso (nunca existe em produção): liga o WhatsApp com ele, confere que o estado persiste,
// registra consentimento e opt-out pela API e vê a fila vazia. Nenhuma mensagem sai de verdade.

test("canais de mensagem: liga o WhatsApp com o provedor de teste, consentimento e fila vazia", async ({ page, request }, info) => {
  const { email, cabecalho: auth } = await empresaPorApi(request, { prefixo: "canais", empresa: "Canais E2E", nome: "Operador Canais", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/canais-mensagem");
  await expect(page.getByRole("heading", { level: 1, name: "Canais de mensagem" })).toBeVisible();
  const wa = page.getByTestId("canal-whatsapp");
  await expect(wa).toBeVisible();
  await expect(wa).toHaveAttribute("data-ativo", "0");
  await expect(page.getByTestId("canal-telegram")).toBeVisible();
  await expect(page.getByText("Nenhuma mensagem na fila")).toBeVisible();
  await semRolagemLateral(page);

  // liga o WhatsApp com o provedor de teste e confere que persiste
  await wa.getByRole("switch", { name: "WhatsApp ativado" }).click();
  await expect(page.getByText("Canal ativado.")).toBeVisible();
  await expect(page.getByTestId("canal-whatsapp")).toHaveAttribute("data-ativo", "1");
  await page.reload();
  await expect(page.getByTestId("canal-whatsapp")).toHaveAttribute("data-ativo", "1");
  await semRolagemLateral(page);

  // consentimento e opt-out pela API: o histórico guarda quem, quando, canal e origem
  const c1 = await request.post(base + "/v1/canais-mensagem/consentimentos", { headers: auth, data: { canal: "whatsapp", contato: "(75) 99999-0101", situacao: "concedido", origem: "formulario" } });
  expect(c1.status(), await c1.text()).toBe(201);
  const c2 = await request.post(base + "/v1/canais-mensagem/consentimentos", { headers: auth, data: { canal: "whatsapp", contato: "75999990101", situacao: "revogado", origem: "resposta_do_contato" } });
  expect(c2.status()).toBe(201);
  const h = await request.get(base + "/v1/canais-mensagem/consentimentos?canal=whatsapp&contato=75999990101", { headers: auth });
  const hist = (await h.json()) as { situacao: string }[];
  expect(hist.map((x) => x.situacao)).toEqual(["revogado", "concedido"]);

  // a fila continua vazia (nada foi enfileirado: a automação da situação está desligada por padrão)
  await page.goto("/configuracoes/canais-mensagem");
  await expect(page.getByText("Nenhuma mensagem na fila")).toBeVisible();
  await expect(page.getByTestId("fila-resumo")).toContainText("Na fila: 0");
});
