import { expect, test } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CH-IA: respostas automáticas de IA aos clientes no WhatsApp. A API do E2E usa o provedor de IA falso e o provedor de mensagens de teste:
// nenhuma chamada paga e nada sai para cliente de verdade. Roda no computador e em todos os perfis de toque.

test("respostas automáticas: ligar nas configurações, a IA responde, passa para uma pessoa e a equipe assume e devolve", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "atendia", empresa: "Atendimento IA E2E", nome: "Operador IA", base: API_BASE, verificarGet: true }, info);
  const { toque } = perfil(info);
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // desligada por padrão; liga pela tela, com tom formal
  await api.chamar("PUT", "/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  await page.goto("/configuracoes/canais-mensagem");
  const ia = page.getByTestId("atendimento-ia");
  await expect(ia.getByRole("switch", { name: "Respostas automáticas ativadas" })).toHaveAttribute("aria-checked", "false");
  await ia.getByRole("switch", { name: "Respostas automáticas ativadas" }).click();
  await ia.getByLabel("Tom das respostas").selectOption("formal");
  await ia.getByLabel("Horário de funcionamento da loja").fill("Seg a sáb, das 8h às 18h");
  await ia.getByTestId("ia-salvar").click();
  await expect(page.getByText("Respostas automáticas salvas.")).toBeVisible();
  await page.reload();
  await expect(page.getByTestId("atendimento-ia").getByRole("switch", { name: "Respostas automáticas ativadas" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByTestId("atendimento-ia").getByLabel("Tom das respostas")).toHaveValue("formal");
  await semRolagemLateral(page);
  if (toque) await verificaLayout(page, { formularios: true, conteudo: ".canais-pg" });

  // uma cliente pergunta: a IA responde com a linha «Resposta automática» e a linha do tempo mostra a decisão
  await api.chamar("POST", "/teste/mensageria/entrada", { contato: "(75) 99999-0301", texto: "Bom dia, vocês fazem entrega?" });
  await page.goto("/vendas/conversas");
  await page.getByTestId("conversa-item").first().click();
  const fio = page.getByTestId("conversa-fio");
  await expect(fio.locator('.cv-bolha[data-ia="1"]')).toContainText("Resposta automática", { timeout: TEMPO.medio });
  await expect(fio.getByTestId("conversa-decisao-ia").first()).toContainText("A IA respondeu");
  await semRolagemLateral(page);

  // outra cliente pede uma pessoa: vai para «Precisa de atendente», o filtro a mostra, a equipe assume e depois devolve à IA
  await api.chamar("POST", "/teste/mensageria/entrada", { contato: "(75) 99999-0302", texto: "Quero falar com um atendente" });
  await page.goto("/vendas/conversas");
  await page.getByTestId("filtro-precisa-atendente").click();
  const item = page.getByTestId("conversa-item").first();
  await expect(item.getByTestId("conversa-precisa")).toBeVisible({ timeout: TEMPO.medio });
  await item.click();
  const caixa = page.getByTestId("conversa-ia");
  await expect(caixa).toHaveAttribute("data-estado", "precisa_atendente");
  await expect(caixa).toContainText("o cliente pediu uma pessoa");
  await caixa.getByTestId("ia-assumir").click();
  await expect(page.getByTestId("conversa-ia")).toHaveAttribute("data-estado", "humano");
  await page.getByTestId("conversa-ia").getByTestId("ia-devolver").click();
  await expect(page.getByTestId("conversa-ia")).toHaveAttribute("data-estado", "auto");
  await semRolagemLateral(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page, { formularios: true, conteudo: ".cv-pg" });
    await page.screenshot({ path: info.outputPath(`atendimento-ia-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");
});
