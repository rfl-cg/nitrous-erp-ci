// CEL-08: telas de pós-venda, comissões, metas, canais e conversas no celular (390 e 360 px, claro e escuro),
// conferindo fluxos principais, nomes longos e valores altos (R$ 1.234.567,89), texto a 200%, erros de consulta
// com «Tentar novamente» e preservação do computador e do tablet.
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { assentar } from "./helpers/esperas";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const DATA_FIXA = "2026-12-15";

test("CEL-08: devolução, comissões, metas, vales, garantia, flex, canais e conversas no celular", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { celular, toque } = perfil(info);
  const { email, get, post } = await empresaPorApi(
    request,
    { prefixo: "cel08", empresa: "Distribuidora Celular Oito", nome: "Admin Cel08", base },
    info,
  );
  const loja = (await get("/lojas"))[0].id;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao);

  const vendedor = await post("/funcionarios", {
    nome: "Aleksandra Wiśniewska-Kowalczyk Representações",
    lojas: [loja],
    acesso: { permitir: false },
    comissao_pct: "3.5",
  });
  const cliente = await post("/clientes", {
    tipo_pessoa: "PF",
    nome: "Mercadinho São Jorge Comércio de Alimentos e Bebidas Ltda",
    documento: "52998224725",
  });
  const produto = await post("/produtos", {
    nome: "Arroz Integral Orgânico Tipo 1 Pacote Econômico 5 kg",
    unidade_id: unidade,
    custo: "10,00",
    precos: [{ tabela_id: tabela.id, valor: "12345.67" }],
    lojas: [{ loja_id: loja, atual: "200" }],
  });
  const venda = await post("/vendas", {
    cliente_id: cliente.id,
    vendedor_id: vendedor.id,
    data: DATA_FIXA,
    itens: [{ item_id: produto.id, quantidade: "100", valor_unit: "12345.67" }],
  });
  // o vale da devolução sai só do que o cliente já pagou: sem a baixa, o valor é todo abatido das contas a receber
  for (const conta of (await get(`/financeiro/contas-a-receber?origem=venda&origem_id=${venda.id}`)).items) await post(`/financeiro/contas-a-receber/${conta.id}/baixas`, {});
  await post("/vales-compra", { cliente_id: cliente.id, valor: "1234567.89", observacao: "Vale alto para teste de quebra" });

  await entrar(page, email, { exato: true, titulo: "Admin" });

  // 1. Devolução em passos (com stepper no celular)
  await test.step("devolução em passos a partir da venda", async () => {
    await page.goto(`/vendas/devolucoes/nova?venda=${venda.numero_venda}`);
    const qtdCampo = page.getByLabel(/Quantidade a devolver de Arroz/);
    await expect(qtdCampo).toBeVisible();
    if (celular) {
      await expect(page.locator(".c8-cel")).toBeVisible();
      await page.getByRole("button", { name: /Aumentar quantidade de Arroz/ }).click();
      await expect(qtdCampo).toHaveValue("1");
      await page.getByRole("button", { name: /Aumentar quantidade de Arroz/ }).click();
      await expect(qtdCampo).toHaveValue("2");
      await page.getByRole("button", { name: /Diminuir quantidade de Arroz/ }).click();
      await expect(qtdCampo).toHaveValue("1");
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "devolução nova 100%" });
      await aplicarTema(page, "dark");
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "devolução nova escuro" });
      await aplicarTema(page, "light");
    } else {
      await qtdCampo.fill("1");
    }
    await page.getByTestId("destino-vale").click();
    await page.getByTestId("confirmar-devolucao").click();
    await expect(page.getByTestId("devolucao-feita")).toBeVisible();
    await expect(page.getByTestId("codigo-vale")).toBeVisible();
  });

  // 2. Lista de devoluções + detalhe em folha no celular
  await test.step("lista de devoluções e detalhe", async () => {
    await page.goto("/vendas/devolucoes");
    await expect(page.getByTestId("linha-devolucao").first()).toBeVisible();
    if (celular) {
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "devoluções lista" });
      await page.getByTestId("linha-devolucao").first().getByRole("button").first().click();
      await expect(page.getByRole("dialog")).toBeVisible();
      await expect(page.getByRole("dialog")).toContainText("Arroz Integral");
      await page.getByRole("dialog").getByRole("button", { name: "Fechar" }).first().click();
    }
  });

  // 3. Comissões (totais + detalhe do vendedor no celular) + fechamentos
  await test.step("comissões e fechamentos", async () => {
    await page.goto("/vendas/comissoes");
    await expect(page.getByRole("heading", { level: 1, name: "Comissões" })).toBeVisible();
    await expect(page.getByTestId("comissoes-fechamentos")).toBeVisible();
    if (celular) {
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "comissões claro" });
      await aplicarTema(page, "dark");
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "comissões escuro" });
      await aplicarTema(page, "light");
    }
    await page.getByTestId("comissoes-fechamentos").click();
    await expect(page.getByRole("heading", { level: 1, name: "Fechamento de comissões" })).toBeVisible();
    if (celular) await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "fechamento comissões" });
  });

  // 4. Metas, Vale-compras, Garantia, Saldo flex, Canais e Conversas — layout em claro/escuro e 200% no celular
  const rotasLayout = [
    "/vendas/auxiliares?aba=metas",
    "/vendas/vale-compras",
    "/vendas/garantia",
    "/vendas/flex",
    "/canais/pedidos",
    "/canais/etiquetas",
    "/canais/perguntas",
    "/vendas/conversas",
  ];
  for (const rota of rotasLayout) {
    await test.step(`layout ${rota}`, async () => {
      await page.goto(rota);
      await assentar(page);
      if (celular) {
        await expect(page.locator(".c8-cel")).toBeVisible();
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: `${rota} claro` });
        await aplicarTema(page, "dark");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: `${rota} escuro` });
        await aplicarTema(page, "light");
      }
    });
  }

  // 5. Texto a 200% no celular em vale-compras (valor R$ 1.234.567,89 + nome longo)
  if (celular) {
    await test.step("texto a 200% com valor alto e nome longo", async () => {
      await page.goto("/vendas/vale-compras");
      await expect(page.getByTestId("linha-vale").first()).toContainText("1.234.567,89");
      await page.addStyleTag({ content: "html { font-size: 32px !important; }" });
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 2, mensagem: "vale-compras a 200%" });
    });
  }

  // 6. Erros de consulta (500 → ErroCarregar + Tentar novamente) nas telas do celular
  if (celular) {
    const erros: CasoDeErro[] = [
      { nome: "devoluções", url: "/vendas/devolucoes", api: /\/v1\/devolucoes(\?|$)/, depois: (p) => p.getByTestId("linha-devolucao").first() },
      { nome: "comissões", url: "/vendas/comissoes", api: /\/v1\/vendas\/comissoes(\?|$)/, depois: (p) => p.getByRole("heading", { level: 1, name: "Comissões" }), ausente: false },
      { nome: "fechamentos", url: "/vendas/comissoes/fechamentos", api: /\/v1\/vendas\/comissoes\/fechamentos(\?|$)/, depois: (p) => p.getByText("Nenhum fechamento ainda") },
      { nome: "pedidos dos canais", url: "/canais/pedidos", api: /\/v1\/canais\/pedidos(\?|$)/, depois: (p) => p.getByText("Nenhum pedido importado ainda"), atualizaSozinha: true },
      { nome: "etiquetas dos canais", url: "/canais/etiquetas", api: /\/v1\/canais\/pedidos\/etiquetas(\?|$)/, depois: (p) => p.getByText("Nenhum pedido com envio ainda"), atualizaSozinha: true },
      { nome: "perguntas dos canais", url: "/canais/perguntas", api: /\/v1\/canais\/perguntas(\?|$)/, depois: (p) => p.getByText("Nenhuma pergunta aguardando resposta"), atualizaSozinha: true },
      { nome: "conversas", url: "/vendas/conversas", api: /\/v1\/conversas(\?|$)/, depois: (p) => p.getByText("Nenhuma conversa"), atualizaSozinha: true },
    ];
    for (const c of erros) {
      await test.step(`erro 500 em ${c.nome}`, () => conferirErroDeLista(page, c, { toque }));
    }
  }
});
