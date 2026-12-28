import { expect, test } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { verificaLayout } from "./helpers/layout";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { TEMPO } from "./helpers/tempos";

// NPS-01: pesquisa de satisfação pós-venda. Configura na tela, a rotina publica a pesquisa (rota de teste), o e-mail chega ao
// Mailpit, o cliente responde pelo link público e o resultado aparece no relatório e no sino do gestor.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts); a asserção usa isMobile e a largura da janela, não o nome do perfil.

test("pesquisa de satisfação: configura, o cliente responde pelo link e o gestor vê o resultado", async ({ page, request, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxo);
  // data-real: a rotina da pesquisa conta os dias a partir da quitação até o «hoje» do servidor (Brasília); a venda precisa estar paga há 3 dias reais
  const hojeReal = hoje();
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "nps", empresa: "Satisfação E2E", nome: "Gestora NPS", base }, info);
  const clienteEmail = `nps.cliente.${email}`;
  // uma venda concretizada e já paga há 3 dias, de um cliente que aceita e-mails
  const loja = (await get("/lojas"))[0].id;
  const produto = (await post("/produtos", { nome: "Arroz da pesquisa", custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] })).id;
  const cliente = (await post("/clientes", { nome: "Cliente Pesquisa", tipo_pessoa: "PF", email: clienteEmail })).id;
  await put(`/clientes/${cliente}/consentimento-email`, { ativo: true, origem: "campo" });
  const boleto = await formaDePagamento({ get }, "boleto", "/formas-pagamento");
  const concretizada = (await get("/situacoes-pedido")).find((s: { nome: string; etapa: string }) => s.nome === "Concretizada" && s.etapa !== "orcamento").id;
  const venda = await post("/vendas", {
    cliente_id: cliente, data: hojeReal, situacao_id: concretizada, itens: [{ item_id: produto, quantidade: "1", valor_unit: "30,00" }],
    parcelas: [{ vencimento: hojeReal, valor: "30,00", forma_id: boleto }],
  });
  const contas = (await get(`/financeiro/contas-a-receber?origem=venda&origem_id=${venda.id}`)).items;
  await post(`/financeiro/contas-a-receber/${contas[0].id}/baixas`, { data: somarDias(hojeReal, -3) });

  await entrar(page, email, { exato: true, titulo: "Gestora" });

  // desligada por padrão; liga na tela e a configuração volta do servidor
  await page.goto("/configuracoes/satisfacao");
  await expect(page.getByRole("heading", { level: 1, name: "Satisfação pós-venda" })).toBeVisible();
  const liga = page.getByRole("switch", { name: "Ativar a pesquisa de satisfação" });
  await expect(liga).toHaveAttribute("aria-checked", "false");
  await verificaLayout(page, { minimo: isMobile ? 44 : 0, formularios: true });
  await liga.click();
  await page.getByLabel("Dias depois da venda").fill("1");
  await page.getByTestId("salvar-satisfacao").click();
  await expect(page.getByText("Pesquisa de satisfação salva.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: "Ativar a pesquisa de satisfação" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByLabel("Dias depois da venda")).toHaveValue("1");

  // a rotina (rota só de dev/teste) publica a pesquisa; o e-mail chega uma vez só, com o descadastro
  const publicada = await post("/vendas/satisfacao/executar");
  expect(publicada.publicadas).toBe(1);
  await expect.poll(async () => (await emailsPara(request, clienteEmail)).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  expect((await post("/vendas/satisfacao/executar")).publicadas).toBe(0); // a marca da venda impede a repetição
  const msgs = await emailsPara(request, clienteEmail);
  expect(msgs).toHaveLength(1);
  const corpo = await textoDoEmail(request, msgs[0].ID);
  expect(corpo).toContain("/d/");
  const token = /\/pesquisa\/([A-Za-z0-9_-]+)/.exec(corpo)?.[1];
  expect(token, corpo).toBeTruthy();

  // link errado: mensagem única e nada da venda
  await page.goto("/pesquisa/" + "z".repeat(32));
  await expect(page.getByRole("alert")).toContainText("não existe ou já expirou");

  // o cliente responde (sem login): nota 4 e comentário
  await page.goto("/pesquisa/" + token);
  await expect(page.getByRole("heading", { level: 1, name: "Como foi sua compra?" })).toBeVisible();
  await expect(page.getByText("Arroz da pesquisa")).toHaveCount(0);
  await expect(page.getByTestId("pesquisa-enviar")).toBeDisabled();
  await verificaLayout(page, { minimo: isMobile ? 44 : 0, navegacao: ".pesquisa-card", conteudo: ".pesquisa-notas" });
  await page.getByTestId("pesquisa-nota-4").click();
  await expect(page.getByTestId("pesquisa-nota-4")).toHaveAttribute("aria-checked", "true");
  await page.getByTestId("pesquisa-comentario").fill("A entrega demorou mais que o combinado.");
  await page.getByTestId("pesquisa-enviar").click();
  await expect(page.getByRole("status")).toContainText("Agradecemos a sua resposta");
  await page.reload();
  await expect(page.getByRole("status")).toContainText("Agradecemos a sua resposta");

  // o gestor vê o resultado no relatório e o aviso de nota baixa no sino
  await page.goto("/relatorios/vendas/satisfacao");
  await expect(page.getByRole("heading", { level: 1, name: "Satisfação (NPS)" })).toBeVisible();
  await expect(page.getByText("A entrega demorou mais que o combinado.")).toBeVisible();
  await expect(page.getByText("-100")).toBeVisible();
  await expect.poll(async () => {
    const n = await get("/notificacoes");
    return n.items.some((a: { aviso: string }) => a.aviso === "satisfacao_baixa");
  }, { timeout: 20_000 }).toBeTruthy();
});
