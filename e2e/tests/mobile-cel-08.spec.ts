// CEL-08: telas de pós-venda, comissões, metas, canais e conversas no celular (390 e 360 px, claro e escuro),
// conferindo fluxos principais, nomes longos e valores altos (R$ 1.234.567,89), texto a 200%, erros de consulta
// com «Tentar novamente» e preservação do computador e do tablet.
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { hoje } from "./datas";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { assentar } from "./helpers/esperas";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const DATA_FIXA = "2026-12-15";

test("CEL-08: devolução, comissões, metas, vales, garantia, flex, canais e conversas no celular", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { celular, toque, largura } = perfil(info);
  const { email, get, post, put } = await empresaPorApi(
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
    garantia_meses: 12,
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
  await post("/metas-venda", { mes: hoje().slice(0, 7), loja_id: loja, valor: "1234567.89" }); // data-real: a tela abre no mês corrente
  // duas conversas de WhatsApp pelo provedor de teste (nada sai para cliente de verdade)
  await put("/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  await post("/canais-mensagem/whatsapp/conectar");
  await post("/teste/mensageria/entrada", { contato: "(75) 99999-0301", texto: "Bom dia, tem arroz de 5 kg?" });
  await post("/teste/mensageria/entrada", { contato: "(75) 99999-0302", texto: "Qual o horário de entrega?" });

  await entrar(page, email, { exato: true, titulo: "Admin" });

  // 1. Devolução em passos (com stepper no celular)
  await test.step("devolução em passos a partir da venda", async () => {
    await page.goto(`/vendas/devolucoes/nova?venda=${venda.numero_venda}`);
    if (celular) {
      await expect(page.locator(".c8-cel")).toBeVisible();
      const numero = page.getByLabel(/Quantidade a devolver de Arroz/);
      const mais = page.getByRole("button", { name: /^Mais Arroz/ });
      const menos = page.getByRole("button", { name: /^Menos Arroz/ });
      await expect(menos).toBeDisabled();
      // alvos de 44 px no menos, no mais, no número e no «Tudo»
      for (const alvo of [menos, mais, numero, page.getByRole("button", { name: /Devolver tudo de Arroz/ })]) expect((await alvo.boundingBox())!.height).toBeGreaterThanOrEqual(43.5);
      await mais.click();
      await expect(numero).toHaveValue("1");
      await mais.click();
      await expect(numero).toHaveValue("2");
      await menos.click();
      await expect(numero).toHaveValue("1");
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "devolução nova 100%" });
      await aplicarTema(page, "dark");
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "devolução nova escuro" });
      await aplicarTema(page, "light");
    } else {
      await page.getByLabel(/Quantidade a devolver de Arroz/).fill("1");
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
      await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).first().click(); // exato: a alça se chama «Arrastar para fechar»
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
        if (rota.endsWith("aba=metas")) await expect(page.getByTestId("linha-meta")).toContainText("1.234.567,89");
        if (rota === "/vendas/vale-compras") await expect(page.getByTestId("linha-vale").first()).toBeVisible();
        if (rota === "/vendas/garantia") {
          await page.getByTestId("garantia-numero").fill(String(venda.numero_venda));
          await expect(page.getByTestId("linha-garantia")).toContainText("Arroz Integral");
        }
        if (rota === "/vendas/conversas") await expect(page.getByTestId("conversa-item")).toHaveCount(2);
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: `${rota} claro` });
        await aplicarTema(page, "dark");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: `${rota} escuro` });
        await aplicarTema(page, "light");
      }
    });
  }

  // computador e celular: a resposta atrasada de uma conversa não apaga o texto da outra, e a mensagem enviada fica à direita
  await test.step("conversas: resposta atrasada e lado das mensagens", async () => {
    await page.goto("/vendas/conversas");
    const item = (texto: string) => page.getByTestId("conversa-item").filter({ hasText: texto });
    const campo = page.getByLabel("Resposta ao contato");
    const voltar = async () => {
      if (largura <= 900) await page.getByRole("button", { name: "Voltar à lista" }).click();
    };
    let liberar!: () => void;
    const segura = new Promise<void>((r) => (liberar = r));
    const envio = /\/v1\/conversas\/[^/]+\/responder$/;
    await page.route(envio, async (rota) => {
      await segura;
      await rota.continue();
    });
    await item("tem arroz").click();
    await campo.fill("Temos sim, vou separar.");
    await page.getByTestId("conversa-enviar").click();
    await voltar();
    await item("horário de entrega").click();
    await campo.fill("Rascunho para o segundo contato");
    const resposta = page.waitForResponse(envio);
    liberar();
    await resposta;
    await assentar(page);
    await expect(campo).toHaveValue("Rascunho para o segundo contato");
    await page.unroute(envio);

    await voltar();
    await item("tem arroz").or(item("vou separar")).click();
    const entrada = page.locator('.cv-bolha[data-direcao="entrada"]').first();
    const saida = page.locator('.cv-bolha[data-direcao="saida"]').first();
    await expect(saida).toContainText("vou separar");
    await expect(campo).toHaveValue("");
    const [e, s] = [(await entrada.boundingBox())!, (await saida.boundingBox())!];
    expect(s.x, "a mensagem enviada começa depois da recebida").toBeGreaterThan(e.x);
    expect(s.x + s.width, "a mensagem enviada encosta à direita").toBeGreaterThan(e.x + e.width);
  });

  // 5. Texto a 200% no celular em vale-compras (valor R$ 1.234.567,89 + nome longo)
  if (celular) {
    await test.step("texto a 200% com valor alto e nome longo", async () => {
      await page.goto("/vendas/vale-compras");
      await expect(page.getByTestId("linha-vale").filter({ hasText: "1.234.567,89" })).toBeVisible();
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
      { nome: "etiquetas dos canais", url: "/canais/etiquetas", api: /\/v1\/canais\/pedidos\/etiquetas(\?|$)/, depois: (p) => p.getByText("Nenhum pedido com esse filtro"), atualizaSozinha: true },
      { nome: "perguntas dos canais", url: "/canais/perguntas", api: /\/v1\/canais\/perguntas(\?|$)/, depois: (p) => p.getByText("Nenhuma pergunta aguardando resposta"), atualizaSozinha: true },
      { nome: "conversas", url: "/vendas/conversas", api: /\/v1\/conversas(\?|$)/, depois: (p) => p.getByTestId("conversa-item").first(), atualizaSozinha: true },
    ];
    for (const c of erros) {
      await test.step(`erro 500 em ${c.nome}`, () => conferirErroDeLista(page, c, { toque }));
    }

    // fechamento pago em parte: «a pagar» é o que falta e «pagas» é o que já saiu
    await test.step("cartões de comissões com fechamento pago em parte", async () => {
      const { fechamentos } = await post("/vendas/comissoes/fechamento", { de: DATA_FIXA, ate: hoje() }); // data-real: a comissão liberada pelo recebimento de hoje entra no período
      const fechamento = fechamentos[0];
      await post(`/financeiro/contas-a-pagar/${fechamento.lancamento_id}/baixas`, { data: hoje(), valor: "4,00" }); // data-real: a baixa não pode ser no futuro nem antes do fechamento
      await page.goto("/vendas/comissoes/fechamentos");
      const cartao = (titulo: string) => page.locator(".c8-resumo-card").filter({ hasText: titulo });
      const falta = ((Math.round(Number(fechamento.total) * 100) - 400) / 100).toLocaleString("pt-BR", { minimumFractionDigits: 2 });
      await expect(cartao("Comissões a pagar")).toContainText(falta);
      await expect(cartao("Comissões pagas")).toContainText(/R\$\s4,00/);
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "fechamento pago em parte" });
    });
  }
});
