import { TEMPO } from "./helpers/tempos";
import { expect, test, type Browser, type BrowserContext, type Page, type Request, type TestInfo } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { verificaLayout } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, type OpcoesContexto } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";

// CRM de campo, fase 3: oportunidades (funil por cliente, com motivo de perda e «Gerar pedido») e execução no ponto de venda do cliente
// (foto de gôndola, checklist e pesquisa, que funciona sem sinal), com os alertas antes da visita no Cliente 360 e na rota.
// Os mapas são falsos (NITROUS_MAPAS_FAKE). Sem asserção amarrada ao nome do perfil: só isMobile/largura.

// data-real-arquivo: a rota de hoje e a próxima ação vencida são relativas ao dia do servidor (preparo e asserção saem da mesma base)
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .op-abas button, .op-acoes .btn, .ex-seg button, .sheet .btn" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const diaIso = (n: number) => somarDias(hoje(), n);

async function contexto(browser: Browser, info: TestInfo, extra: OpcoesContexto = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, extra);
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

test.describe.serial("CRM de campo, fase 3", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let h: { Authorization: string };
  let vendedorId = "";
  let clienteId = "";
  let campanhaId = "";
  let concluidaId = ""; // a execução que o primeiro teste conclui: a visita seguinte tem de ganhar outro id
  let emailVend = "";
  const tokenVend = async () => (await apiLogada(pv.request, emailVend)).cabecalho;
  const cliente = `Mercearia Fase3 ${run}`;
  const clienteBusca = `Armazém Fase3 ${run}`; // fora da rota de hoje: a busca da carteira só traz quem ainda não está nela
  const campanha = `Campanha de café ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    const emailAdmin = emailUnico("crm3.admin", info);
    await cadastrarEmpresa(pg, `CRM3 ${run} ${info.project.name}`, emailAdmin, { nome: "Admin CRM3" });
    const { cabecalho, post } = await apiLogada(pg.request, emailAdmin);
    h = cabecalho;
    emailVend = emailUnico("crm3.vend", info);
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor CRM3", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "cadastros.clientes.ver"] })).id as string;
    vendedorId = (await post("/funcionarios", { nome: "Vera Vendedora", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua Fase 3", numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
    await post("/clientes", { tipo_pessoa: "PF", nome: clienteBusca, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua Fase 3", numero: "20", bairro: "Centro", cidade: "Salvador", uf: "BA" }] });
    await post("/motivos-perda", { nome: "Preço" });
    const camp = await post("/crm-campo/execucao/campanhas", { nome: campanha, itens: [
      { tipo: "presenca", texto: "Material de ponto de venda" },
      { tipo: "presenca", texto: "Ponta de gôndola" },
      { tipo: "preco", texto: "Preço do café concorrente" },
      { tipo: "sim_nao", texto: "Promoção do concorrente ativa?", obrigatorio: true },
    ] });
    campanhaId = camp.id as string;
    // QUAL-58: a rota é a do dia em que a tela abre. Com a de amanhã também montada, a virada da meia-noite no meio do spec não a esvazia
    for (const dia of [hoje(), diaIso(1)]) await post("/rotas-visita", { vendedor_id: vendedorId, data: dia, nome: "Centro", paradas: [{ cliente_id: clienteId }] });
    // uma oportunidade com a próxima ação vencida: vira alerta antes da visita
    const op = await post("/crm-campo/oportunidades", { titulo: "Contrato quinzenal", vendedor_id: vendedorId, cliente_id: clienteId, valor: "41500", proxima_acao: "Ligar sobre o desconto", proxima_acao_em: diaIso(-2) });
    expect(op.proxima_vencida).toBe(true);
    vend = await contexto(browser, info);
    pv = await vend.newPage();
    await entrar(pv, emailVend);
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("os alertas aparecem na rota e no Cliente 360 antes da visita", async () => {
    await pv.goto("/campo/rota");
    const parada = pv.getByTestId("campo-parada").filter({ hasText: cliente });
    await expect(parada.getByTestId("campo-parada-alertas-crm")).toContainText("1 alerta do CRM");
    await parada.getByTestId("campo-parada-360").click();
    await expect(pv.getByTestId("crm-360")).toBeVisible();
    await expect(pv.getByTestId("crm-alerta-warn").filter({ hasText: "Contrato quinzenal" })).toBeVisible();
    await expect(pv.getByTestId("crm-oportunidades")).toContainText("Contrato quinzenal");
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
  });

  test("o vendedor abre uma oportunidade no Cliente 360, move, perde com motivo e ganha com «Gerar pedido»", async () => {
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").filter({ hasText: cliente }).getByTestId("campo-parada-360").click();
    await pv.getByTestId("crm-360-oportunidade").click();
    await expect(pv.getByTestId("op-form")).toBeVisible();
    await expect(pv.getByTestId("op-cliente")).toContainText(cliente);
    await pv.getByTestId("op-titulo").fill("Implantar gôndola de café");
    await pv.getByTestId("op-valor").fill("18400,00");
    await pv.getByTestId("op-acao").fill("Retornar com a proposta");
    await pv.getByTestId("op-acao-em").fill(diaIso(3));
    await pv.getByTestId("op-salvar").click();
    await expect(pv.getByText("Oportunidade aberta")).toBeVisible();

    await pv.goto("/campo/oportunidades");
    await expect(pv.getByTestId("campo-oportunidades")).toBeVisible();
    const cartao = pv.getByTestId("op-cartao").filter({ hasText: "Implantar gôndola de café" });
    await expect(cartao).toContainText("R$ 18.400,00");
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    // mover para Negociação
    await cartao.getByTestId("op-mover").click();
    await pv.getByTestId("op-mover-opcao").filter({ hasText: "Negociação" }).click();
    await pv.getByTestId("op-aba").filter({ hasText: "Negociação" }).click();
    await expect(pv.getByTestId("op-cartao").filter({ hasText: "Implantar gôndola de café" })).toBeVisible();
    // perder pede o motivo (obrigatório)
    await pv.getByTestId("op-cartao").filter({ hasText: "Implantar gôndola de café" }).getByTestId("op-mover").click();
    await pv.getByTestId("op-mover-opcao").filter({ hasText: "Perdido" }).click();
    await expect(pv.getByTestId("op-perdida")).toBeVisible();
    await expect(pv.getByTestId("op-perdida-confirmar")).toBeDisabled();
    await pv.getByRole("button", { name: "Preço", exact: true }).click();
    await pv.getByTestId("op-perdida-confirmar").click();
    await expect(pv.getByText("Oportunidade marcada como perdida")).toBeVisible();
    await pv.getByTestId("op-aba").filter({ hasText: "Perdido" }).click();
    await expect(pv.getByTestId("op-cartao").filter({ hasText: "Implantar gôndola de café" })).toContainText("Preço");
    // outra oportunidade, ganha em um toque: oferece «Gerar pedido»
    await pv.getByTestId("op-nova").click();
    await pv.getByTestId("op-cliente-busca").fill(clienteBusca.slice(0, 12));
    await pv.getByTestId("op-cliente-opcao").first().click();
    await pv.getByTestId("op-titulo").fill("Pacote de fim de ano");
    await pv.getByTestId("op-salvar").click();
    await expect(pv.getByText("Oportunidade aberta")).toBeVisible();
    await pv.getByTestId("op-aba").first().click();
    await pv.getByTestId("op-cartao").filter({ hasText: "Pacote de fim de ano" }).getByTestId("op-ganha").click();
    // o cartão sai da etapa aberta e a folha «Oportunidade ganha» oferece «Gerar pedido» (o «op-ganha» também é o botão de cada cartão: escopo na folha)
    await expect(pv.getByTestId("op-cartao").filter({ hasText: "Pacote de fim de ano" })).toHaveCount(0);
    await expect(pv.getByRole("dialog", { name: "Oportunidade ganha" })).toBeVisible();
    await expect(pv.getByTestId("op-gerar-pedido")).toHaveAttribute("href", /\/orcamentos\/novo\?.*oportunidade=/);
  });

  test("a execução no PDV funciona sem sinal e sobe sozinha quando o sinal volta", async () => {
    // abre a rota uma vez com sinal (a campanha vem baixada) e faz o check-in
    await pv.goto("/campo/rota");
    await expect(pv.getByTestId("campo-parada").filter({ hasText: cliente })).toBeVisible();
    await vend.setOffline(true);
    await pv.goto("/campo/execucao/" + clienteId + "?nome=" + encodeURIComponent(cliente));
    await expect(pv.getByTestId("campo-execucao")).toBeVisible();
    await expect(pv.getByTestId("ex-checklist")).toBeVisible();
    await expect(pv.locator(".ex-lgpd")).toContainText("Não inclua pessoas");
    await pv.getByTestId("ex-foto-input").setInputFiles({ name: "gondola.png", mimeType: "image/png", buffer: PNG });
    await expect(pv.getByTestId("ex-foto")).toHaveCount(1);
    await pv.getByTestId("ex-item").filter({ hasText: "Material de ponto de venda" }).getByRole("button", { name: "Presente" }).click();
    await pv.getByTestId("ex-item").filter({ hasText: "Ponta de gôndola" }).getByRole("button", { name: "Ausente" }).click();
    await expect(pv.getByTestId("ex-ruptura")).toContainText("1 item ausente");
    await pv.getByLabel("Preço do café concorrente").fill("14,90");
    // a pergunta obrigatória barra «Concluir»
    await expect(pv.getByTestId("ex-concluir")).toBeDisabled();
    await pv.getByTestId("ex-item").filter({ hasText: "Promoção do concorrente" }).getByRole("button", { name: "Sim" }).click();
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    await pv.getByTestId("ex-concluir").click();
    await expect(pv.getByTestId("campo-rota")).toBeVisible();
    // nada subiu ainda
    const antes = await (await pg.request.get(`/v1/crm-campo/execucoes/resumo`, { headers: h })).json();
    expect(antes.concluidas).toBe(0);
    await vend.setOffline(false);
    await expect.poll(async () => (await (await pg.request.get(`/v1/crm-campo/execucoes/resumo`, { headers: h })).json()).concluidas, { timeout: 60_000 }).toBe(1);
    // a foto sobe depois da execução: espera a fila terminar
    const lista = async () => (await (await pg.request.get(`/v1/crm-campo/execucoes?com_ruptura=true`, { headers: h })).json()).items;
    await expect.poll(async () => (await lista())[0]?.fotos_qtd, { timeout: 30_000 }).toBe(1);
    const r = { items: await lista() };
    expect(r.items).toHaveLength(1);
    concluidaId = r.items[0].id;
    const resumo = await (await pg.request.get(`/v1/crm-campo/execucoes/resumo`, { headers: h })).json();
    expect(resumo.rupturas[0].texto).toBe("Ponta de gôndola");
    expect(resumo.precos[0].media).toBe("14.90");
    // o 360 passa a alertar a ruptura na próxima visita
    const c360 = await (await pv.request.get(`/v1/crm-campo/clientes/${clienteId}/360`, { headers: await tokenVend() })).json();
    expect(c360.alertas.some((a: { tipo: string }) => a.tipo === "ruptura")).toBeTruthy();
  });

  // CAMPO-02: a execução recusada também se descarta pela «Sincronização»
  test("execução recusada: «Tentar de novo» mantém a recusa visível e «Descartar» apaga do aparelho", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // sem sinal, recusa, nova tentativa e descarte
    const rota = /\/v1\/campo\/execucoes(\?|$)/;
    let idRecusado = "";
    await vend.route(rota, (r) => {
      if (r.request().method() !== "POST") return r.fallback();
      idRecusado = r.request().postDataJSON().id;
      return r.fulfill(respostaProblema(422, "Recusado", { detail: "Execução recusada no teste" }));
    });
    await pv.goto("/campo/rota");
    await expect(pv.getByTestId("campo-parada").filter({ hasText: cliente })).toBeVisible();
    await vend.setOffline(true);
    await pv.goto("/campo/execucao/" + clienteId + "?nome=" + encodeURIComponent(cliente));
    await expect(pv.getByTestId("ex-checklist")).toBeVisible();
    // o mesmo cliente e a mesma campanha da execução concluída: a tela abre em branco, o rascunho concluído não volta
    await expect(pv.getByTestId("ex-foto")).toHaveCount(0);
    await expect(pv.getByTestId("campo-execucao").getByRole("button", { pressed: true })).toHaveCount(0);
    await pv.getByTestId("ex-item").filter({ hasText: "Promoção do concorrente" }).getByRole("button", { name: "Sim" }).click();
    await pv.getByTestId("ex-foto-input").setInputFiles({ name: "gondola.png", mimeType: "image/png", buffer: PNG });
    await expect(pv.getByTestId("ex-foto")).toHaveCount(1);
    await pv.getByTestId("ex-concluir").click();
    await expect(pv.getByTestId("campo-rota")).toBeVisible();
    const recusa = pv.waitForResponse((r) => rota.test(r.url()) && r.status() === 422, { timeout: 60_000 });
    await vend.setOffline(false);
    await recusa;
    expect(idRecusado).not.toBe("");
    expect(idRecusado).not.toBe(concluidaId);
    await pv.goto("/campo");
    await pv.getByTestId("campo-atualizar").click(); // a recusa não tem faixa: a fila abre pelo «Atualizar»
    const folha = pv.getByTestId("campo-sincronia");
    // uma foto da gôndola pode estar na mesma fila: o teste olha só a linha da execução
    const linhas = folha.getByTestId("campo-sincronia-na-fila").filter({ hasText: "execução no ponto de venda" });
    await expect(linhas).toContainText("Execução recusada no teste");
    await linhas.getByRole("button", { name: "Tentar novamente" }).click();
    await expect(linhas).toContainText("Execução recusada no teste");
    await linhas.getByRole("button", { name: "Descartar" }).click();
    await pv.getByRole("dialog", { name: "Descartar o envio?" }).getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(linhas).toHaveCount(0);
    // CAMPO-03: a foto da execução descartada continua na fila e a linha diz de que cliente é
    await expect(folha.getByTestId("campo-sincronia-na-fila").filter({ hasText: `${cliente} · foto da gôndola` }).first()).toBeVisible();
    await vend.unroute(rota);
  });

  test("o supervisor vê o funil, a ruptura e as campanhas em Vendas › CRM de campo", async () => {
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Oportunidades" }).click();
    await expect(pg.getByTestId("crm-oportunidades")).toBeVisible();
    await expect(pg.getByTestId("op-kpis")).toContainText("Em aberto");
    await expect(pg.getByTestId("op-coluna-Proposta")).toContainText("Contrato quinzenal");
    await expect(pg.getByTestId("op-coluna-Perdido")).toContainText("Implantar gôndola de café");
    await expect(pg.getByTestId("op-coluna-Ganho")).toBeVisible();
    // mover pelo teclado: «Mover para…» (o mesmo caminho do arrastar)
    await pg.getByTestId("op-coluna-Proposta").getByTestId("op-cartao").filter({ hasText: "Contrato quinzenal" }).getByTestId("op-mover").click();
    await pg.getByTestId("op-mover-opcao").filter({ hasText: "Negociação" }).click();
    await expect(pg.getByTestId("op-coluna-Negociação")).toContainText("Contrato quinzenal");
    // etapas configuráveis
    await pg.getByTestId("op-config").click();
    await pg.getByTestId("op-etapa-nova").fill("Visita técnica");
    await pg.getByTestId("op-etapa-criar").click();
    await expect(pg.getByRole("textbox", { name: "Nome da etapa Visita técnica" })).toHaveCount(1); // a linha nova da lista (o nome vem pelo rótulo, não pelo atributo «value»)
    await pg.keyboard.press("Escape");
    if (test.info().project.use.isMobile) await verificaLayout(pg, { navegacao: ".top, .gv, .op-acoes .btn" });

    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Execução no ponto de venda" }).click();
    await expect(pg.getByTestId("crm-exec-resultados")).toBeVisible();
    await expect(pg.getByTestId("ex-kpi-concluidas")).toHaveText("1");
    await expect(pg.getByTestId("ex-rupturas")).toContainText("Ponta de gôndola");
    await expect(pg.getByTestId("ex-precos")).toContainText("R$ 14,90");
    await pg.getByTestId("ex-linha").first().click();
    await expect(pg.getByTestId("ex-detalhe")).toContainText("Ausente");
    await expect(pg.getByTestId("ex-detalhe").locator("img")).toHaveCount(1);
    await pg.keyboard.press("Escape");
    await pg.getByRole("tab", { name: "Campanhas" }).click();
    await expect(pg.getByTestId("camp-card").filter({ hasText: campanha })).toContainText("Vigente");
    // o vendedor não monta campanha nem vê o funil dos colegas
    const proibido = await pv.request.post(`/v1/crm-campo/execucao/campanhas`, { headers: await tokenVend(), data: { nome: "x", itens: [] } });
    expect(proibido.status()).toBe(403);
    expect(campanhaId).not.toBe("");
  });

  // CAMPO-04: a mesma execução concluída com outro conteúdo não some calada. O aparelho mostra a recusa e as respostas, não oferece
  // insistir (nunca daria certo) e não manda as fotos desta tentativa para a execução que já estava concluída
  test("segundo «Concluir» com outro conteúdo é recusado: respostas à vista, sem «Tentar de novo» e sem mandar a foto", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // sem sinal, conflito, conferência e descarte
    const rota = /\/v1\/campo\/execucoes(\?|$)/;
    let id = "";
    let antes = 0;
    const fotosMandadas: string[] = [];
    const ouvir = (r: Request) => {
      if (r.method() === "POST" && r.url().includes("/fotos/")) fotosMandadas.push(r.url());
    };
    vend.on("request", ouvir);
    await vend.route(rota, async (r) => {
      if (r.request().method() !== "POST") return r.fallback();
      const corpo = r.request().postDataJSON();
      id = corpo.id;
      // antes deste envio, o servidor já recebe a mesma execução com outra observação (como se outro envio tivesse chegado primeiro)
      if (!antes) antes = (await r.fetch({ postData: { ...corpo, nota: "Observação do primeiro envio" }, headers: { ...r.request().headers(), "idempotency-key": crypto.randomUUID() } })).status();
      return r.continue();
    });
    await pv.goto("/campo/rota");
    await expect(pv.getByTestId("campo-parada").filter({ hasText: cliente })).toBeVisible();
    await vend.setOffline(true);
    await pv.goto("/campo/execucao/" + clienteId + "?nome=" + encodeURIComponent(cliente));
    await expect(pv.getByTestId("ex-checklist")).toBeVisible();
    await pv.getByTestId("ex-item").filter({ hasText: "Material de ponto de venda" }).getByRole("button", { name: "Ausente" }).click();
    await pv.getByLabel("Preço do café concorrente").fill("13,75");
    await pv.getByTestId("ex-item").filter({ hasText: "Promoção do concorrente" }).getByRole("button", { name: "Sim" }).click();
    await pv.getByTestId("ex-foto-input").setInputFiles({ name: "gondola.png", mimeType: "image/png", buffer: PNG });
    await expect(pv.getByTestId("ex-foto")).toHaveCount(1);
    await pv.getByTestId("ex-concluir").click();
    await expect(pv.getByTestId("campo-rota")).toBeVisible();
    const recusa = pv.waitForResponse((r) => rota.test(r.url()) && r.status() === 409, { timeout: 60_000 });
    await vend.setOffline(false);
    await recusa;
    expect(antes).toBe(200);
    await pv.goto("/campo");
    await pv.getByTestId("campo-atualizar").click();
    const folha = pv.getByTestId("campo-sincronia");
    const linhas = folha.getByTestId("campo-sincronia-na-fila").filter({ hasText: "execução no ponto de venda" });
    await expect(linhas).toContainText("já foi concluída com respostas diferentes");
    await expect(linhas.getByRole("button", { name: "Descartar" })).toBeVisible();
    await expect(linhas.getByRole("button", { name: "Tentar novamente" })).toHaveCount(0);
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    // as respostas e a foto que o vendedor deu continuam à vista
    await linhas.getByRole("button", { name: "Ver respostas" }).click();
    const recusada = pv.getByTestId("campo-execucao-recusada");
    await expect(recusada).toContainText("já foi concluída com respostas diferentes");
    await expect(recusada.getByRole("listitem").filter({ hasText: "Material de ponto de venda" })).toContainText("Ausente");
    await expect(recusada.getByRole("listitem").filter({ hasText: "Preço do café concorrente" })).toContainText("13,75");
    await expect(recusada.getByRole("listitem").filter({ hasText: "Promoção do concorrente" })).toContainText("Sim");
    await expect(recusada.getByTestId("campo-recusa-foto")).toHaveCount(1);
    await expect(recusada.getByRole("button", { name: "Tentar novamente" })).toHaveCount(0);
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    // a foto desta tentativa não foi para a execução que já estava no sistema
    const salvo = await (await pg.request.get(`/v1/crm-campo/execucoes/${id}`, { headers: h })).json();
    expect(salvo.nota).toBe("Observação do primeiro envio");
    expect(salvo.fotos).toHaveLength(0);
    expect(fotosMandadas.filter((u) => u.includes(id))).toEqual([]);
    // «Descartar» pede confirmação e apaga a tentativa inteira
    await recusada.getByRole("button", { name: "Descartar" }).click();
    await pv.getByRole("dialog", { name: "Descartar a execução?" }).getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(recusada).toHaveCount(0);
    await expect(folha).toBeVisible();
    await expect(linhas).toHaveCount(0);
    expect(fotosMandadas.filter((u) => u.includes(id))).toEqual([]);
    vend.off("request", ouvir);
    await vend.unroute(rota);
  });
});
