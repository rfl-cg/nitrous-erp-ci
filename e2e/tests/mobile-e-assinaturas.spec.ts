import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { perfil } from "./helpers/perfil";
import { abrirFiltros, acaoEmLote, aplicarFiltros, caixasDaLista, reabrirFiltros, selecionarNaLista } from "./helpers/pedido-celular";

// ASS-01: «Gerar e-Assinaturas» em lote pela lista de orçamentos. O link vai por e-mail (Mailpit) só aos documentos cuja situação
// exige assinatura; os demais aparecem com o motivo. O reenvio no mesmo dia não manda de novo. Selo e filtro «Aguardando assinatura».
// Roda no computador e em todos os perfis de toque.

test("orçamentos: gerar e-Assinaturas em lote manda o link só a quem exige e lista o resto com o motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { celular, toque } = perfil(info);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "ass.lote", empresa: "Assinaturas em lote", nome: "Admin Assinaturas", verificarGet: true }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês do navegador: os orçamentos são do DIA_FISCAL

  const destino = destinatarioUnico("assinar");
  const lojas = await get("/lojas");
  const produto = await post("/produtos", { nome: "Produto Assinatura", custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Assinante", email: destino });
  const exige = await post("/situacoes-pedido/orcamento", { nome: "Aguardando aceite", cor: "azul", assinatura: true });
  const orcamento = async (situacao_id?: string) =>
    (await post("/orcamentos", { cliente_id: cliente.id, situacao_id, data: DIA_FISCAL, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero_orcamento: number; token: string };
  const a = await orcamento(exige.id);
  const b = await orcamento(exige.id);
  const c = await orcamento(); // situação padrão: não exige assinatura

  await page.goto("/orcamentos");
  const caixas = caixasDaLista(page, info, "orcamento");
  // no celular a lista não tem caixa fora da seleção: os documentos são contados pelas linhas
  const documentos = celular ? page.getByTestId("linha-orcamento") : caixas;
  await expect(documentos).toHaveCount(3);

  // selo na lista: só nos dois que esperam o aceite
  await expect(page.getByTestId("selo-assinatura")).toHaveCount(2);
  // o selo cabe na largura (360 px incluído): sem rolagem lateral nem elemento fora da tela
  if (toque) await verificaLayout(page, { minimo: 44, conteudo: '[data-testid="selo-assinatura"]' });

  // filtro «Aguardando assinatura» (busca avançada)
  await abrirFiltros(page, info);
  // no toque o campo tem 16 px (o iOS não dá zoom ao focar)
  if (toque) expect(await page.getByLabel("Assinatura do documento").evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  await page.getByLabel("Assinatura do documento").selectOption("sim");
  await aplicarFiltros(page, info);
  await expect(documentos).toHaveCount(2);
  await reabrirFiltros(page, info);
  await page.getByLabel("Assinatura do documento").selectOption("");
  await aplicarFiltros(page, info);
  await expect(documentos).toHaveCount(3);
  if (!celular) await abrirFiltros(page, info);

  // seleciona os três e gera as e-Assinaturas
  await selecionarNaLista(page, info);
  for (let i = 0; i < 3; i++) await caixas.nth(i).check();
  // celular: «Mais ações» no pé da seleção; computador e tablet: no cabeçalho (o mesmo menu)
  const gerar = () => acaoEmLote(page, info, "gerar-assinaturas", "Gerar e-Assinaturas");
  await gerar();
  const janela = page.getByRole("dialog");
  const resultado = janela.getByTestId("resultado-assinaturas");
  await expect(resultado).toContainText("2 link(s) de assinatura enviado(s)");
  await expect(resultado).toContainText(`nº ${c.numero_orcamento}`);
  await expect(resultado).toContainText("não exige assinatura");
  if (toque) await verificaLayout(page, { minimo: 44 });
  await janela.getByRole("button", { name: "Fechar", exact: true }).last().click(); // o X do cabeçalho e o botão do rodapé têm o mesmo nome

  // o Mailpit recebeu um e-mail por documento que exige, cada um com o link do respectivo orçamento
  await expect.poll(async () => (await emailsPara(request, destino)).length).toBe(2);
  const textos = await Promise.all((await emailsPara(request, destino)).map((m) => textoDoEmail(request, m.ID)));
  expect(textos.some((t) => t.includes(`/p/${a.token}`))).toBeTruthy();
  expect(textos.some((t) => t.includes(`/p/${b.token}`))).toBeTruthy();
  expect(textos.some((t) => t.includes(`/p/${c.token}`))).toBeFalsy();

  // reenvio no mesmo dia: nada sai e a janela diz por quê
  await expect(caixas.nth(0)).toBeChecked();
  await gerar();
  await expect(janela.getByTestId("resultado-assinaturas")).toContainText("0 link(s) de assinatura enviado(s)");
  await expect(janela.getByTestId("resultado-assinaturas")).toContainText("já foi enviado hoje");
  await janela.getByRole("button", { name: "Fechar", exact: true }).last().click(); // o X do cabeçalho e o botão do rodapé têm o mesmo nome
  expect(await emailsPara(request, destino)).toHaveLength(2);

  // o envio entra no histórico do documento
  const envios = await get(`/orcamentos/${a.id}/envios`);
  expect(envios).toHaveLength(1);
});
