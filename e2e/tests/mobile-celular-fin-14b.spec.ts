import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { apiLogada, cadastrarEmpresa, emailsUnicos } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-14B: telas do financeiro no celular — Boletos, Exportar remessa, Importar retorno, Fluxo de caixa, DRE gerencial e
// Orçamento de despesas. Cobre lista preenchida, busca/filtros, detalhe em folha, persistência de dados digitados após girar a tela
// (390/360 ↔ 844×390), pergunta ao fechar folha suja, remessa em etapas, retorno CNAB 240 com baixa, gráfico/abas do fluxo,
// drill-down da DRE em folha e edição mensal do orçamento. Computador e tablet ficam intocados (cobertos pelos specs existentes).

const run = Date.now().toString(36);

/** Retorno CNAB 240 do Banco do Brasil (segmentos T e U) para testar conferência e baixa sem banco real. */
function retornoCnab240BB(nsa: number, ocorrencias: { nosso: string; codigo: string; valor: string; pago: string; venc: string }[]) {
  const nova = () => Array(240).fill(" ") as string[];
  const set = (l: string[], ini: number, fim: number, s: string) => {
    for (let i = 0; i < fim - ini + 1; i++) l[ini - 1 + i] = s[i] ?? " ";
  };
  const z = (n: number | string, w: number) => String(n).padStart(w, "0");
  const cent = (v: string) => v.replace(/[.,]/g, "");
  const linhas: string[] = [];
  const h = nova();
  set(h, 1, 3, "001");
  set(h, 4, 7, "0000");
  set(h, 8, 8, "0");
  set(h, 33, 41, "001234567");
  set(h, 53, 57, "01234");
  set(h, 59, 70, "000000012345");
  set(h, 73, 102, "EMPRESA CEL14B E2E");
  set(h, 143, 143, "2");
  set(h, 144, 151, "12122026");
  set(h, 158, 163, z(nsa, 6));
  linhas.push(h.join(""));
  let seq = 0;
  for (const o of ocorrencias) {
    seq++;
    const t = nova();
    set(t, 1, 3, "001");
    set(t, 4, 7, "0001");
    set(t, 8, 8, "3");
    set(t, 9, 13, z(seq, 5));
    set(t, 14, 14, "T");
    set(t, 16, 17, o.codigo);
    set(t, 38, 57, o.nosso);
    set(t, 74, 81, o.venc);
    set(t, 82, 96, z(cent(o.valor), 15));
    set(t, 199, 213, z(210, 15));
    linhas.push(t.join(""));
    seq++;
    const u = nova();
    set(u, 1, 3, "001");
    set(u, 4, 7, "0001");
    set(u, 8, 8, "3");
    set(u, 9, 13, z(seq, 5));
    set(u, 14, 14, "U");
    set(u, 16, 17, o.codigo);
    set(u, 18, 32, z(0, 15));
    set(u, 33, 47, z(0, 15));
    set(u, 78, 92, z(cent(o.pago), 15));
    set(u, 138, 145, "11122026");
    set(u, 146, 153, "12122026");
    linhas.push(u.join(""));
  }
  const f = nova();
  set(f, 1, 3, "001");
  set(f, 4, 7, "9999");
  set(f, 8, 8, "9");
  linhas.push(f.join(""));
  return Buffer.from(linhas.join("\r\n") + "\r\n", "latin1");
}

test.describe.serial("Financeiro no celular: boletos, remessa, retorno, fluxo, DRE e orçamento (CEL-14B)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let emails: ReturnType<typeof emailsUnicos>;
  let larguraBase = 390;
  let alturaBase = 844;
  let formaBoletoId = "";
  let nossoNumeroPago = "";
  let elegivelNumero = 0;

  test.beforeAll(async ({ browser }, info) => {
    test.skip(!perfil(info).celular, "só no celular: computador e tablet já têm cobertura nos specs próprios");
    larguraBase = info.project.use.viewport?.width ?? 390;
    alturaBase = info.project.use.viewport?.height ?? 844;
    emails = emailsUnicos("cel14b", info);
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    await cadastrarEmpresa(page, `Fin Celular ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Fin Cel" });
    api = await apiLogada(page.request, emails("admin"));

    const lojaId = ((await api.get("/lojas")) as { id: string }[])[0].id;
    await api.put(`/lojas/${lojaId}/empresa`, { ...((await api.get(`/lojas/${lojaId}/empresa`)) as Record<string, unknown>), cnpj: "11222333000181" });
    const conta = await contaBancaria(api);
    formaBoletoId = await formaDePagamento(api, "boleto");
    const receita = await planoDeContas(api, "receita");
    const despesa = await planoDeContas(api, "despesa");
    // api:ok boleto-config: a conta, a forma e a configuração do boleto do banco não têm helper próprio
    await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6", saldo_inicial: "5.000,00" });
    await api.put(`/financeiro/formas-pagamento/${formaBoletoId}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: conta, emite_boleto: true });
    await api.put(`/financeiro/formas-pagamento/${formaBoletoId}/boleto`, { conta_bancaria_id: conta, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });

    const cliente1 = await api.post("/clientes", {
      tipo_pessoa: "PJ",
      nome: "Mercado Serra",
      razao_social: "Comercial Serra Ltda",
      documento: "11444777000161",
      email: "serra@nitrous.test",
      enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
    });
    const cliente2 = await api.post("/clientes", {
      tipo_pessoa: "PJ",
      nome: "Distribuidora Comercial de Alimentos e Bebidas Vale do Rio Verde Ltda",
      razao_social: "Distribuidora Vale do Rio Verde Ltda",
      documento: "42407426000104",
      email: "valerio@nitrous.test",
      enderecos: [{ cep: "44001-000", logradouro: "Av. Central", numero: "500", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
    });

    const base = { competencia: "2026-12-01", forma_pagamento_id: formaBoletoId, conta_bancaria_id: conta };
    const r1 = await api.post("/financeiro/contas-a-receber", { ...base, descricao: "Pedido Serra 101", valor: "850,00", vencimento: "2026-12-10", pessoa_id: cliente1.id, plano_conta_id: receita });
    const r2 = await api.post("/financeiro/contas-a-receber", { ...base, descricao: "Pedido Vale 102", valor: "1.420,50", vencimento: "2026-12-20", pessoa_id: cliente2.id, plano_conta_id: receita });
    const r3 = await api.post("/financeiro/contas-a-receber", { ...base, descricao: "Pedido Elegível 103", valor: "320,00", vencimento: "2026-12-25", pessoa_id: cliente1.id, plano_conta_id: receita });
    elegivelNumero = r3.numero as number;
    await api.post("/financeiro/contas-a-pagar", { ...base, descricao: "Aluguel da loja", valor: "1.000,00", vencimento: "2026-12-15", plano_conta_id: despesa });

    const gerou = await api.post("/financeiro/boletos", { lancamento_ids: [r1.id, r2.id] });
    expect(gerou.erros, JSON.stringify(gerou.erros)).toEqual([]);
    const bolLista = (await api.get("/financeiro/boletos?per_page=20&de=2020-01-01&ate=2099-12-31")).items as { lancamento_id: string; nosso_numero: string }[];
    nossoNumeroPago = bolLista.find((b) => b.lancamento_id === r1.id)!.nosso_numero;

    const meses = Array(12).fill(0);
    meses[11] = 150000;
    await api.put("/financeiro/orcamento-despesas", { ano: 2026, categoria_id: despesa, acao: "avisar", meses_centavos: meses });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("boletos: lista preenchida, busca, detalhe em folha, rotação no envio e gerar com confirmação", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/financeiro/boletos");
    await expect(page.getByRole("heading", { level: 1, name: "Boletos" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Remessa", exact: true })).toBeVisible();
    await expect(page.getByTestId("linha-boleto")).toHaveCount(2);
    await expect(page.getByTestId("total-da-lista")).toContainText("2 boletos");

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await aplicarTema(page, "light");
    await verificaLayout(page, { minimo: 44 });

    // busca e pílula de situação
    await page.getByTestId("busca-boleto").fill("Mercado Serra");
    await expect(page.getByTestId("linha-boleto")).toHaveCount(1);
    await page.getByRole("button", { name: "Limpar busca" }).click();
    await expect(page.getByTestId("linha-boleto")).toHaveCount(2);

    // detalhe em folha com documento, histórico e envio que sobrevive à rotação
    await page.getByTestId("linha-boleto").filter({ hasText: "Mercado Serra" }).first().click();
    const detalhe = page.getByTestId("folha-boleto-detalhe");
    await expect(detalhe).toBeVisible();
    await expect(detalhe.getByTestId("boleto-documento")).toBeVisible();
    await expect(detalhe.getByText("Boleto gerado")).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela" });

    // abrir envio, digitar destinatário, girar para paisagem (844×390) e voltar sem perder o texto
    await detalhe.getByTestId("boleto-enviar-cliente").click();
    const destino = page.getByTestId("enviar-boleto-para");
    await expect(destino).toBeVisible();
    await destino.fill("rotacao@nitrous.test");
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.getByTestId("enviar-boleto-para")).toHaveValue("rotacao@nitrous.test");
    await page.setViewportSize({ width: larguraBase, height: alturaBase });
    await expect(page.getByTestId("enviar-boleto-para")).toHaveValue("rotacao@nitrous.test");

    // fechar folha suja pergunta antes de descartar (I10: botão do rodapé, sem colidir com o X do cabeçalho)
    await page.getByRole("dialog").locator("footer").getByRole("button", { name: "Fechar", exact: true }).click();
    const pergunta = page.getByRole("dialog").filter({ hasText: "Sair sem salvar?" }).last();
    await expect(pergunta).toBeVisible();
    await pergunta.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
    await expect(page.getByTestId("enviar-boleto-para")).toHaveCount(0);

    // gerar boleto a partir de recebimento elegível pelo menu «Mais ações», com pergunta ao fechar sujo
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Gerar boletos", exact: true }).click();
    const folhaGerar = page.getByTestId("folha-gerar-boletos");
    await expect(folhaGerar).toBeVisible();
    await folhaGerar.getByRole("checkbox", { name: `Selecionar recebimento ${elegivelNumero}`, exact: true }).check();
    await folhaGerar.getByRole("button", { name: "Cancelar", exact: true }).click();
    const sairGerar = page.getByRole("dialog").filter({ hasText: "Sair sem salvar?" }).last();
    await expect(sairGerar).toBeVisible();
    await sairGerar.getByRole("button", { name: "Continuar editando", exact: true }).click();
    await folhaGerar.getByTestId("confirmar-gerar-boletos").click();
    await expect(page.getByText("1 boleto gerado")).toBeVisible();
    await expect(page.getByTestId("linha-boleto")).toHaveCount(3);

    // I3: cancelar pelo detalhe aberto atualiza situação e histórico, remove a ação e desabilita a impressão
    await page.getByTestId("linha-boleto").filter({ hasText: "Pedido Elegível 103" }).first().click();
    const detCancel = page.getByTestId("folha-boleto-detalhe");
    await expect(detCancel).toBeVisible();
    await expect(detCancel.getByTestId("imprimir")).toBeEnabled();
    await detCancel.getByRole("button", { name: "Cancelar boleto", exact: true }).click();
    const confCancel = page.getByRole("dialog").filter({ hasText: /Cancelar o boleto/ }).last();
    await expect(confCancel).toBeVisible();
    await confCancel.getByRole("button", { name: "Cancelar boleto", exact: true }).click();
    await expect(detCancel.getByText("Cancelado", { exact: true }).first()).toBeVisible();
    await expect(detCancel.getByText("Boleto cancelado")).toBeVisible();
    await expect(detCancel.getByRole("button", { name: "Cancelar boleto", exact: true })).toHaveCount(0);
    await expect(detCancel.getByTestId("imprimir")).toBeDisabled();
    await page.keyboard.press("Escape");
    await expect(detCancel).toHaveCount(0);
  });

  test("remessa em etapas e retorno CNAB 240 com conferência e baixa", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/financeiro/boletos/remessa");
    await expect(page.getByRole("heading", { level: 1, name: "Exportar remessa" })).toBeVisible();
    await page.getByTestId("remessa-forma").selectOption(formaBoletoId);
    await page.locator("summary", { hasText: "Mais filtros" }).click();
    await expect(page.getByLabel("Valor mínimo")).toBeVisible();
    await verificaLayout(page, { minimo: 44, formularios: true });
    await page.getByRole("button", { name: "Buscar boletos", exact: true }).click();

    await expect(page.getByTestId("linha-remessa")).toHaveCount(2);
    await page.getByTestId("remessa-marcar-todos").check();
    await page.getByTestId("remessa-gerar").click();
    await expect(page.getByTestId("remessa-arquivo")).toBeVisible();
    await expect(page.getByTestId("remessa-baixar")).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela", repetir: true });

    // importar retorno CNAB 240 baixando o primeiro boleto
    await page.goto("/financeiro/boletos/retorno");
    await expect(page.getByRole("heading", { level: 1, name: "Importar retorno" })).toBeVisible();
    await page.getByTestId("retorno-forma").selectOption(formaBoletoId);
    const cnab = retornoCnab240BB(1, [{ nosso: nossoNumeroPago, codigo: "06", valor: "850.00", pago: "850.00", venc: "10122026" }]);
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "RETORNO_CEL14B.RET", mimeType: "text/plain", buffer: cnab });
    await page.getByTestId("retorno-carregar").click();
    await expect(page.getByTestId("retorno-conferencia")).toBeVisible();
    await expect(page.getByTestId("linha-retorno")).toHaveCount(1);
    await verificaLayout(page, { minimo: 44, formularios: true });

    await page.getByTestId("retorno-baixar").click();
    await page.getByRole("dialog").getByRole("button", { name: "Baixar", exact: true }).click();
    await expect(page.getByTestId("retorno-marcados")).toContainText("1 baixado");
    await semRolagemLateral(page, { referencia: "janela", repetir: true });
  });

  test("fluxo de caixa: destaque, gráfico, alerta, período preservado entre abas, detalhe e temas", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    // I6: abrir com ?de=&ate=, trocar o período para dezembro («Este mês») e mudar de aba mantém o mês escolhido
    await page.goto("/financeiro/fluxo-de-caixa?de=2026-11-01&ate=2026-11-30");
    await expect(page.getByRole("heading", { level: 1, name: "Fluxo de caixa" })).toBeVisible();
    await expect(page.locator(".cel-topo-sub")).toContainText("01/11/2026 a 30/11/2026");

    await page.locator(".cel-topo-sub").click();
    const folhaPeriodo = page.getByRole("dialog", { name: "Período do fluxo de caixa" });
    await expect(folhaPeriodo).toBeVisible();
    await folhaPeriodo.getByRole("button", { name: "Este mês", exact: true }).click();
    await folhaPeriodo.getByRole("button", { name: "Aplicar período", exact: true }).click();
    await expect(page.locator(".cel-topo-sub")).toContainText(/Dezembro.*2026/i);
    await expect(page.getByText("Saldo previsto em 31/12/2026")).toBeVisible();

    // I5: gráfico de barras e alerta de menor saldo já aparecem na aba inicial («Saldo»)
    await expect(page.getByTestId("fluxo-grafico-resumo")).toBeVisible();
    await expect(page.getByTestId("fluxo-alerta-menor-saldo")).toBeVisible();
    await expect(page.getByTestId("cartao-recebimentos")).toBeVisible();
    await expect(page.getByTestId("cartao-pagamentos")).toBeVisible();
    await expect(page.getByTestId("resultado-periodo")).toBeVisible();

    // I9: todas as cinco abas reais do fluxo de caixa; trocar de aba nunca volta para novembro (I6)
    for (const aba of ["resumo", "diario", "estatisticas", "demonstrativo", "saldo"]) {
      await page.getByTestId(`fluxo-aba-${aba}`).click();
      await expect(page.locator(".cel-topo-sub")).toContainText(/Dezembro.*2026/i);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await expect(page.getByText("Saldo previsto em 31/12/2026")).toBeVisible();

    // abrir detalhe de um lançamento em folha
    await page.getByTestId("fluxo-recebimentos").getByTestId("fluxo-linha").first().click();
    const detalhe = page.getByRole("dialog");
    await expect(detalhe).toBeVisible();
    await expect(detalhe.getByRole("button", { name: "Abrir lançamento" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(detalhe).toHaveCount(0);

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await aplicarTema(page, "light");
    await verificaLayout(page, { minimo: 44 });
  });

  test("DRE gerencial: cartões de margem, expansão, lançamentos em folha e filtros", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/financeiro/dre");
    await expect(page.getByRole("heading", { level: 1, name: "DRE gerencial" })).toBeVisible();
    await expect(page.getByTestId("dre-lista")).toBeVisible();
    await expect(page.getByText("Margem líquida")).toBeVisible();

    // abrir lançamentos de uma linha com valor
    await page.getByTestId("dre-cel-celular").first().click();
    const lancs = page.getByRole("dialog");
    await expect(lancs.getByTestId("linha-dre-lancamento").first()).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela" });
    await page.keyboard.press("Escape");
    await expect(lancs).toHaveCount(0);

    // folha de filtros
    await page.getByRole("button", { name: /^Filtrar/ }).click();
    await expect(page.getByRole("dialog", { name: "Filtrar DRE" })).toBeVisible();
    await page.keyboard.press("Escape");

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await aplicarTema(page, "light");
    await verificaLayout(page, { minimo: 44 });
  });

  test("orçamento de despesas: resumo anual, folha por categoria, rotação, pergunta ao fechar e gravação", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    const mes = 12;
    await page.goto("/financeiro/orcamento");
    await expect(page.getByRole("heading", { level: 1, name: "Orçamento de despesas" })).toBeVisible();
    const linha = page.getByTestId("orc-linha-1.1.1");
    await expect(linha).toContainText("1.500,00");
    await expect(linha).toContainText("real. 1.000,00");

    // abrir folha da categoria, editar, girar para paisagem (844×390) e voltar mantendo o valor digitado
    await linha.getByRole("button").click();
    const folha = page.getByTestId("folha-orcamento-categoria");
    await expect(folha).toBeVisible();
    const campoMes = folha.getByTestId(`orc-1.1.1-${mes}`);
    await campoMes.fill("1.800,00");

    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.800,00");
    await page.setViewportSize({ width: larguraBase, height: alturaBase });
    await expect(page.getByTestId("folha-orcamento-categoria").getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.800,00");

    // tentar fechar sujo pergunta antes; escolher continuar editando
    await page.getByTestId("folha-orcamento-categoria").getByRole("button", { name: "Fechar", exact: true }).click();
    const pergunta = page.getByRole("dialog").filter({ hasText: "Sair sem salvar?" }).last();
    await expect(pergunta).toBeVisible();
    await pergunta.getByRole("button", { name: "Continuar editando", exact: true }).click();

    // I4: uma gravação que falha não apaga os valores digitados (nem fecha a folha)
    let falhouUmaVez = false;
    await page.route("**/v1/financeiro/orcamento-despesas", async (rota) => {
      if (rota.request().method() === "PUT" && !falhouUmaVez) {
        falhouUmaVez = true;
        await rota.fulfill(respostaProblema(500, "Falha simulada", { detail: "Erro temporário ao salvar orçamento." }));
        return;
      }
      await rota.continue();
    });
    await page.getByTestId("orc-salvar").click();
    await expect(page.getByText(/Erro temporário ao salvar orçamento/)).toBeVisible();
    await expect(page.getByTestId("folha-orcamento-categoria")).toBeVisible();
    await expect(page.getByTestId("folha-orcamento-categoria").getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.800,00");
    await page.unroute("**/v1/financeiro/orcamento-despesas");

    await page.getByTestId("orc-salvar").click();
    await expect(page.getByText("Orçamento salvo")).toBeVisible();
    await expect(linha).toContainText("1.800,00");

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await aplicarTema(page, "light");
    await verificaLayout(page, { minimo: 44 });
  });
});
