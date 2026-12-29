import { expect, test } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirEnvio, itemDoMenu } from "./helpers/pedido-celular";

// CH: caixa de conversas do WhatsApp, conexão do número, regras e modelos do canal, e o envio do PDF do pedido pela fila. A API do E2E usa o
// provedor de teste da mensageria (nunca existe em produção): nada sai para cliente de verdade. Roda no computador e em todos os perfis de toque.

test("canal de WhatsApp: conectar o número, regras e modelos; conversa recebida e respondida; PDF do pedido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "conversas", empresa: "Conversas E2E", nome: "Operador Conversas", base: API_BASE, verificarGet: true }, info);
  const { toque, largura } = perfil(info);
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // canal: liga com o provedor de teste, conecta o número, ajusta as regras e o modelo da cobrança
  await api.chamar("PUT", "/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  await page.goto("/configuracoes/canais-mensagem");
  await expect(page.getByTestId("canal-whatsapp")).toHaveAttribute("data-ativo", "1");
  const con = page.getByTestId("whatsapp-conexao");
  await expect(con).toHaveAttribute("data-situacao", "desconectado");
  await page.getByTestId("whatsapp-conectar").click();
  await expect(con).toHaveAttribute("data-situacao", "conectado");
  await expect(page.getByTestId("whatsapp-desconectar")).toBeVisible();

  const regras = page.getByTestId("regras-envio");
  await regras.getByLabel("Limite de mensagens por cliente").fill("2");
  await regras.getByRole("switch", { name: "Lembretes de cobrança por WhatsApp" }).click();
  await page.getByTestId("regras-salvar").click();
  await expect(page.getByText("Canal salvo.")).toBeVisible();
  await page.reload();
  await expect(page.getByTestId("regras-envio").getByLabel("Limite de mensagens por cliente")).toHaveValue("2");
  await expect(page.getByTestId("regras-envio").getByRole("switch", { name: "Lembretes de cobrança por WhatsApp" })).toHaveAttribute("aria-checked", "true");

  const modelo = page.getByTestId("modelo-cobranca");
  await modelo.getByLabel("Texto do modelo: Lembrete de pagamento").fill("Oi {cliente}, a conta {numero} de {valor} vence em {vencimento}.");
  await modelo.getByRole("button", { name: "Salvar modelo" }).click();
  await expect(page.getByText("Modelo salvo.")).toBeVisible();
  await expect(page.getByTestId("modelo-cobranca").getByTestId("modelo-previa")).toContainText("Oi Maria, a conta 88");
  await expect(page.getByTestId("modelo-cobranca").getByTestId("modelo-previa")).toContainText("responda SAIR");
  await semRolagemLateral(page);
  if (toque) await verificaLayout(page, { formularios: true, conteudo: ".canais-pg" });

  // uma cliente escreve: aparece na caixa, não lida; abrir marca como lida; a resposta sai pela fila
  await api.chamar("POST", "/teste/mensageria/entrada", { contato: "(75) 99999-0201", texto: "Bom dia, tem arroz de 5 kg?" });
  await page.goto("/vendas/conversas");
  await expect(page.getByRole("heading", { level: 1, name: "Conversas" })).toBeVisible();
  const item = page.getByTestId("conversa-item").first();
  await expect(item).toContainText("Bom dia, tem arroz de 5 kg?");
  await expect(item).toHaveAttribute("data-nao-lidas", "1");
  await semRolagemLateral(page);
  await item.click();
  const fio = page.getByTestId("conversa-fio");
  await expect(fio.locator('.cv-bolha[data-direcao="entrada"]')).toContainText("tem arroz");
  await expect(page.getByTestId("conversa-consentimento")).toContainText("Sem consentimento ativo");
  // o nome e o telefone do contato aparecem inteiros no cabeçalho, também no celular de 360 px
  for (const linha of await fio.locator(".cv-fio-nome > *").all()) expect(await linha.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBeTruthy();
  await fio.getByLabel("Resposta ao contato").fill("Temos sim! Separo agora.");
  await page.getByTestId("conversa-enviar").click();
  await expect(fio.locator('.cv-bolha[data-direcao="saida"]')).toContainText("Temos sim!");
  await semRolagemLateral(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page, { formularios: true, conteudo: ".cv-pg" });
    await page.screenshot({ path: info.outputPath(`conversas-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");
  // até 900 px a lista e a conversa se alternam; acima disso ficam lado a lado
  if (largura <= 900) await fio.getByRole("button", { name: "Voltar à lista" }).click();
  await expect(page.getByTestId("conversa-item").first()).toHaveAttribute("data-nao-lidas", "0");
  const fila = await api.get("/canais-mensagem/fila?canal=whatsapp");
  expect(fila.items.some((m: { finalidade: string }) => m.finalidade === "resposta")).toBeTruthy();

  // PDF do pedido: sem consentimento fica retido (aviso); com a confirmação do vendedor entra na fila
  const lojas = await api.get("/lojas");
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Maria Pedido", celular: "(75) 99999-0202", email: emailUnico("maria", info) })).id as string;
  const prod = (await api.chamar("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] })).id as string;
  const venda = (await api.chamar("POST", "/vendas", { cliente_id: cli, data: "2026-12-01", itens: [{ item_id: prod, quantidade: "2" }] })).id as string;
  await page.goto(`/vendas/${venda}`);
  await abrirEnvio(page, info);
  await itemDoMenu(page, info, "enviar-pdf-whatsapp", "PDF pelo WhatsApp da empresa").click();
  const zap = page.getByTestId("zap-modal");
  await expect(zap.getByLabel("Telefone do cliente")).toHaveValue(""); // vazio = celular do cadastro (ENT-07c)
  await page.getByTestId("zap-enviar").click();
  await expect(page.getByTestId("zap-aviso")).toContainText("ainda não autorizou");
  await zap.getByTestId("zap-consentimento").check();
  await page.getByTestId("zap-enviar").click();
  await expect(page.getByText("PDF na fila de envio do WhatsApp.")).toBeVisible();
  await semRolagemLateral(page);
});
