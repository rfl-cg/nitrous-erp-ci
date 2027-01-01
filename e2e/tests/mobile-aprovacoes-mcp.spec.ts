import { provarPergunta } from "./helpers/acesso";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { aplicarTema, medirLayout } from "./helpers/layout";
import { entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

// P-01b: escrita pelo MCP com aprovação humana. Um agente (chave de API) pede para criar clientes; o dono revisa na tela,
// aprova um e rejeita outro, outra pessoa sem a permissão da ação vê a recusa e o pedido segue pendente até a dona aprovar, e as regras se alteram na aba Regras.
// A fila e o histórico são tabela no computador e cartões no toque (as linhas levam as classes am-item e am-item-h nos dois).
// Roda no computador e nos perfis de celular e tablet.


async function agentePede(request: APIRequestContext, chave: string, nome: string) {
  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome, justificativa_pedido: "Pedido por e-mail do cliente" } } },
  });
  expect(res.ok()).toBeTruthy();
  const texto = await res.text();
  expect(texto).toContain("aguardando_aprovacao");
  return texto;
}

test("aprovações do MCP: pedir, revisar, aprovar, rejeitar, falha de permissão e regras", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const { email, cabecalho: h, post, get } = await empresaPorApi(request, { prefixo: "mcp", empresa: "Aprovações MCP E2E", nome: "Dona MCP" }, info);
  const total = async (q: string) => (await get(`/clientes?q=${encodeURIComponent(q)}`)).total as number;

  // regra explícita: cadastros pedem aprovação (o padrão do produto)
  const put = await request.put("/v1/config/mcp", { headers: h, data: { expira_horas: 24, dono_aprova: true, regras: [{ classe: "cadastros", modo: "pedir" }] } });
  expect(put.ok(), await put.text()).toBeTruthy();
  const chave = (await post("/chaves-api", { nome: "Claude Desktop E2E", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  const lojas = await get("/lojas");

  // aprovador sem a permissão de criar cliente: aprova, mas a execução é recusada
  const grupo = (await post("/grupos-acesso", { nome: "Aprovador sem cadastro", permissoes: ["mcp.aprovar", "mcp.aprovacoes.ver"] })).id as string;
  const emailAp = `aprovador.${sufixo}@nitrous.test`;
  await post("/funcionarios", {
    nome: "Aprovador Sem Cadastro",
    email: emailAp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  await agentePede(request, chave, "Cliente Aprovado E2E");
  await agentePede(request, chave, "Cliente Rejeitado E2E");
  await agentePede(request, chave, "Cliente Recusado E2E");
  expect(await total("E2E")).toBe(0);

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.locator(".am-item")).toHaveCount(3);
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);

  // revisar e aprovar
  await page.locator(".am-item").filter({ hasText: "Criar cliente" }).first().click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Criar cliente");
  await expect(page.getByTestId("am-diff")).toContainText("Cliente");
  await expect(page.getByTestId("am-justificativa")).toContainText("Pedido por e-mail do cliente");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  await expect(page.getByTestId("am-decisao")).toBeInViewport();
  const nome = (await page.getByTestId("am-diff").textContent()) ?? "";
  const aprovado = /Cliente (Aprovado|Rejeitado|Recusado) E2E/.exec(nome)?.[0] ?? "";
  expect(aprovado).not.toBe("");
  await page.getByTestId("am-aprovar").click();
  await page.getByTestId("am-confirmar-aprovar").click();
  await expect(page.getByTestId("am-desfecho")).toContainText("Aprovado");
  expect(await total(aprovado)).toBe(1);

  // rejeitar exige o motivo, que o agente vê
  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.locator(".am-item")).toHaveCount(2);
  await page.locator(".am-item").first().click();
  const rejeitado = /Cliente (Aprovado|Rejeitado|Recusado) E2E/.exec((await page.getByTestId("am-diff").textContent()) ?? "")?.[0] ?? "";
  await page.getByTestId("am-rejeitar").click();
  await page.getByTestId("am-confirmar-rejeitar").click();
  await expect(page.getByRole("alert")).toContainText("motivo");
  await page.getByTestId("am-motivo").fill("Cliente já cadastrado");
  await page.getByTestId("am-confirmar-rejeitar").click();
  await expect(page.getByTestId("am-desfecho")).toContainText("Rejeitado");
  await expect(page.getByTestId("am-desfecho")).toContainText("Cliente já cadastrado");
  expect(await total(rejeitado)).toBe(0);

  // outra pessoa, sem a permissão de criar cliente: aprova, mas a regra do sistema recusa e nada é gravado
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctx.newPage();
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    await ap.goto("/configuracoes/aprovacoes-mcp");
    await expect(ap.locator(".am-item")).toHaveCount(1);
    await ap.getByTestId("am-revisar").click();
    await ap.getByTestId("am-aprovar").click();
    await ap.getByTestId("am-confirmar-aprovar").click();
    await expect(ap.getByTestId("am-recusa")).toContainText("permissão");
    await expect(ap.getByTestId("am-recusa")).toContainText("continua pendente");
    await ap.getByTestId("am-entendi").click();
    // o 403 devolve o pedido: ele segue na fila para outra pessoa decidir
    await expect(ap.locator(".am-item")).toHaveCount(1);
    await ap.goto("/configuracoes/aprovacoes-mcp?aba=historico");
    await expect(ap.locator(".am-item-h")).toHaveCount(2);
    // quem não tem config.mcp vê as regras, mas não as altera
    await ap.goto("/configuracoes/aprovacoes-mcp?aba=regras");
    await expect(ap.getByTestId("am-regras")).toBeVisible();
    await expect(ap.getByTestId("am-salvar-regras")).toHaveCount(0);
  } finally {
    await ctx.close();
  }
  expect(await total("Recusado")).toBe(0);

  // a dona (que tem a permissão) aprova o mesmo pedido, que seguia pendente: agora executa
  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.locator(".am-item")).toHaveCount(1);
  await page.getByTestId("am-revisar").click();
  await page.getByTestId("am-aprovar").click();
  await page.getByTestId("am-confirmar-aprovar").click();
  await expect(page.getByTestId("am-desfecho")).toContainText("Aprovado");
  expect(await total("Recusado")).toBe(1);

  // histórico: dois aprovados e um rejeitado; nenhum «não executado», porque a falta de permissão devolve o pedido à fila
  await page.goto("/configuracoes/aprovacoes-mcp?aba=historico");
  await expect(page.locator(".am-item-h")).toHaveCount(3);
  await expect(page.locator(".am-item-h").filter({ hasText: "Rejeitado" })).toHaveCount(1);
  await expect(page.locator(".am-item-h").filter({ hasText: "não executado" })).toHaveCount(0);

  // regras: liberar cadastros e conferir que o agente passa a gravar na hora
  await page.goto("/configuracoes/aprovacoes-mcp?aba=regras");
  await expect(page.getByTestId("am-regra-fiscal").getByRole("combobox")).toHaveValue("bloquear");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  await page.getByTestId("am-regra-cadastros").getByRole("combobox").selectOption("liberar");
  await page.getByTestId("am-salvar-regras").click();
  await expect(page.getByText("Regras salvas.")).toBeVisible();
  await page.reload();
  await expect(page.getByTestId("am-regra-cadastros").getByRole("combobox")).toHaveValue("liberar");
  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Cliente Liberado E2E" } } },
  });
  expect(await res.text()).not.toContain("aguardando_aprovacao");
  expect(await total("Liberado")).toBe(1);
});

// PERM-30b: a execução aprovada para na alçada e a tela leva ao documento que já tem o pedido de aprovação aberto.
test("aprovações do MCP: a falha por alçada leva ao documento com o pedido de aprovação", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "mcpal", empresa: "MCP Alçada E2E", nome: "Dona Alçada MCP" }, info);
  const conta = (await api.post("/financeiro/contas-a-pagar", {
    descricao: "Aluguel pelo agente", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "1.000,00",
    plano_conta_id: await planoDeContas(api, "despesa"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api),
  })).id as string;
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "pagamento", limite: "500,00", ativo: true });
  await api.post("/aprovacoes", { tipo: "pagamento", alvo_id: conta, motivo: "Pagamento do mês" });
  const put = await request.put("/v1/config/mcp", { headers: api.cabecalho, data: { expira_horas: 24, dono_aprova: true, regras: [{ classe: "financeiro", modo: "pedir" }] } });
  expect(put.ok(), await put.text()).toBeTruthy();
  const chave = (await api.post("/chaves-api", { nome: "Agente Alçada E2E", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "baixar_lancamento", arguments: { tipo: "pagar", id: conta, campos: {} } } },
  });
  expect(await res.text()).toContain("aguardando_aprovacao");

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/aprovacoes-mcp");
  await page.getByTestId("am-revisar").click();
  await page.getByTestId("am-aprovar").click();
  await page.getByTestId("am-confirmar-aprovar").click();
  const link = page.getByRole("dialog").getByTestId("am-aprovacao-link");
  await expect(link).toBeVisible();
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  await link.click();
  await expect(page).toHaveURL(new RegExp(`/financeiro/contas-a-pagar/${conta}`));
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Aluguel pelo agente");
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
});

// PERM-13b: a busca olha os pedidos de alçada já carregados; com mais esperando, «Carregar mais» continua e a tela não diz que não há nenhum.
test("fila: busca sem resultado nos carregados mantém o Carregar mais", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "apr-busca", empresa: "Fila Busca E2E", nome: "Dona Busca" }, info);
  const linha = (id: number, solicitante: string) => ({
    id: `00000000-0000-4000-8000-00000000000${id}`, tipo: "venda", rota: `/vendas/00000000-0000-4000-8000-00000000000${id}`, solicitante, alvo_numero: id, valor: "100.00",
    alvo_descricao: "Pedido", loja_nome: "Matriz", solicitada_em: "2026-01-10T12:00:00Z", expira_em: null, pode_decidir: false, acima_do_maximo: false,
  });
  // duas páginas sem precisar criar centenas de pedidos: o total diz que há mais
  await page.route(/\/v1\/aprovacoes\?/, (rota) => {
    const pagina = Number(new URL(rota.request().url()).searchParams.get("page") ?? 1);
    return rota.fulfill({ json: { items: [pagina === 1 ? linha(1, "Ana Primeira") : linha(2, "Zeca Segundo")], total: 201, page: pagina, per_page: 200 } });
  });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.getByTestId("am-linha-alcada")).toHaveCount(1);
  await page.getByLabel("Buscar agente ou pedido").fill("Zeca");
  await expect(page.getByText("Nenhum resultado nos pedidos carregados")).toBeVisible();
  await expect(page.getByText("Nenhum pedido aguardando")).toHaveCount(0);
  await page.getByTestId("carregar-mais").click();
  await expect(page.getByTestId("am-linha-alcada")).toContainText("Zeca Segundo");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
});

// PERM-13: o editor de níveis e prazos da alçada abre, salva o fluxo e cabe em todas as larguras (computador, tablet e celular).
test("alçada: níveis e prazos abrem e salvam, sem rolagem lateral", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, put, get, post } = await empresaPorApi(request, { prefixo: "alc", empresa: "Alçada Fluxo E2E", nome: "Dona Alçada" }, info);
  await put("/config/alcada", { tipo: "venda", limite_desconto: "5,00", ativo: true });
  const grupo = (await post("/grupos-acesso", { nome: "Quem cobre", permissoes: ["alcada.aprovar", "alcada.ver"] })).id as string;
  await post("/funcionarios", { nome: "Sara Substituta", email: `sara.${email}`, lojas: [(await get("/lojas"))[0].id], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/alcada");
  await expect(page.getByTestId("alcada-regra")).toBeVisible();
  await page.getByTestId("alcada-fluxo-abrir").click();
  await expect(page.getByTestId("alcada-fluxo-editor")).toBeVisible();
  await expect(page.getByTestId("fluxo-nivel").first()).toBeVisible();
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  const salvou = page.waitForResponse((r) => r.url().includes("/config/alcada") && r.request().method() === "PUT");
  await provarPergunta(page, () => page.getByTestId("salvar-fluxo").click(), "Alterar fluxo", () => get("/config/alcada"));
  expect((await salvou).ok()).toBeTruthy();

  const bloco = page.getByTestId("alcada-substitutos");
  await bloco.getByRole("combobox", { name: "Titular" }).selectOption({ label: "Dona Alçada" });
  await bloco.getByRole("combobox", { name: "Substituto" }).selectOption({ label: "Sara Substituta" });
  const emDias = (dias: number) => new Date(Date.now() + dias * 86_400_000).toISOString().slice(0, 16); // data-real: período futuro pelo relógio do servidor
  await bloco.getByLabel("Início").fill(emDias(1));
  await bloco.getByLabel("Fim").fill(emDias(5));
  await provarPergunta(page, () => page.getByTestId("salvar-substituto").click(), "Cadastrar substituto", () => get("/config/alcada/substitutos"));
  await expect(bloco.getByTestId("substituto")).toContainText("Sara Substituta no lugar de Dona Alçada");
});

// PERM-30: a chave de API tem a lista própria de IPs. A tela de chaves pede os IPs (computador e toque), a lista mostra «Só de …» e uma
// chave presa a outro IP é recusada no MCP; a chave sem lista continua entrando.
test("chaves de API: IPs permitidos na criação, na lista e no uso", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "chip", empresa: "Chaves IP E2E", nome: "Dona Chaves IP" }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/chaves-api");

  const criar = async (nome: string, ips: string) => {
    await page.getByTestId("nova-chave").click();
    const janela = page.getByRole("dialog");
    await janela.getByLabel("Nome").fill(nome);
    if (ips) await janela.getByTestId("chave-ips").fill(ips);
    // o campo cabe na janela e não gera rolagem lateral em nenhuma largura
    const caixa = (await janela.boundingBox())!;
    const campo = (await janela.getByTestId("chave-ips").boundingBox())!;
    expect(campo.x + campo.width).toBeLessThanOrEqual(caixa.x + caixa.width);
    expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
    await janela.getByRole("button", { name: "Criar chave" }).click();
    const chave = ((await page.getByTestId("chave-criada").textContent()) ?? "").trim();
    expect(chave).toMatch(/^nk_/);
    await page.getByRole("button", { name: "Chave salva" }).click();
    return chave;
  };
  const chamar = (chave: string) =>
    request.post("/mcp", {
      headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/list" },
    });

  const presa = await criar("Agente preso", "203.0.113.9, 198.51.100.0/24");
  const livre = await criar("Agente livre", "");
  await expect(page.getByTestId("chave-ips-lista")).toHaveCount(1);
  await expect(page.getByTestId("chave-ips-lista")).toContainText("Somente de 203.0.113.9, 198.51.100.0/24");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);

  const recusada = await chamar(presa);
  expect(recusada.ok()).toBeFalsy();
  expect(await chamar(livre)).toBeOK();
});

// Q14: a execução para no limite do vendedor e quem aprova com código de gerente libera e executa num clique.
test("aprovações do MCP: liberar o limite do vendedor e executar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const api = await empresaPorApi(request, { prefixo: "mcplib", empresa: "Liberar Limite E2E", nome: "Dona Liberar" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = (await api.post("/produtos", { nome: "Arroz liberar", custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Liberar", documento: "52998224725" })).id as string;
  const grupo = async (nome: string, permissoes: string[]) => (await api.post("/grupos-acesso", { nome, permissoes })).id as string;
  const vendas = ["vendas.orcamentos.criar", "vendas.orcamentos.ver", "cadastros.clientes.ver", "itens.produtos.ver"];
  const emailVend = `vendedora.${sufixo}@nitrous.test`;
  const emailGer = `gerente.${sufixo}@nitrous.test`;
  await api.post("/funcionarios", { nome: "Vera Vendedora", email: emailVend, lojas: [loja], desconto_max_pct: "5", acesso: { permitir: true, grupo_id: await grupo("Vendas com agente", [...vendas, "config.chaves_api"]), senha: SENHA } });
  await api.post("/funcionarios", {
    nome: "Marta Gerente", email: emailGer, lojas: [loja], codigo_gerente: "7070",
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: await grupo("Gerência de agentes", [...vendas, "mcp.aprovar", "mcp.aprovacoes.ver"]), senha: SENHA },
  });
  const put = await request.put("/v1/config/mcp", { headers: api.cabecalho, data: { expira_horas: 24, dono_aprova: true, liberar_limite: true, regras: [{ classe: "vendas_compras", modo: "pedir" }] } });
  expect(put.ok(), await put.text()).toBeTruthy();
  const sessao = await request.post("/v1/auth/login?modo=token", { data: { email: emailVend, senha: SENHA } });
  expect(sessao.ok(), await sessao.text()).toBeTruthy();
  const chaveRes = await request.post("/v1/chaves-api", { headers: { Authorization: `Bearer ${(await sessao.json()).access_token}` }, data: { nome: "Agente da Vera", escopos: ["mcp:read", "mcp:write"] } });
  expect(chaveRes.ok(), await chaveRes.text()).toBeTruthy();
  const chave = (await chaveRes.json()).chave as string;
  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_orcamento", arguments: { cliente_id: cliente, data: "2026-11-08", condicao: "avista", itens: [{ item_id: produto, quantidade: "2", desconto: "10", desconto_tipo: "percentual" }] } } },
  });
  expect(await res.text()).toContain("aguardando_aprovacao");

  await entrar(page, emailGer, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/aprovacoes-mcp");
  await page.getByTestId("am-revisar").click();
  await page.getByTestId("am-aprovar").click();
  await page.getByTestId("am-confirmar-aprovar").click();
  await expect(page.getByRole("dialog").getByTestId("am-recusa")).toContainText("acima do seu limite");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  await page.getByRole("dialog").getByTestId("am-liberar").click();
  await expect(page.getByText("Limite liberado e pedido executado.")).toBeVisible();
  await expect(page.getByTestId("am-desfecho")).toContainText("Aprovado");
  expect((await api.get("/orcamentos")).total).toBe(1);
});

// Q11: a empresa define o valor por item; quem aprova marca os pedidos, digita a frase e aprova os dois de uma vez.
test("aprovações: lote só abaixo do valor por item, com confirmação digitada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const api = await empresaPorApi(request, { prefixo: "lote", empresa: "Lote E2E", nome: "Dona Lote" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;
  const prod = (await api.post("/produtos", { nome: "Arroz lote", unidade_id: unidade, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Lote", razao_social: "Fornecedor Lote Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const situacao = (await api.get("/situacoes-compra"))[0].id as string;
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "compra", limite: "100,00", ativo: true });
  for (const quantidade of ["12", "15", "60"]) {
    const compra = (await api.post("/compras-produtos", { fornecedor_id: forn, data_emissao: "2026-11-08", situacao_id: situacao, itens: [{ item_id: prod, quantidade, custo_unit: "10,00" }] })).id as string;
    await api.post("/aprovacoes", { tipo: "compra", alvo_id: compra });
  }
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores do lote", permissoes: ["alcada.aprovar", "alcada.ver", "estoque.compras.ver"] })).id as string;
  const emailAp = `lote.${sufixo}@nitrous.test`;
  await api.post("/funcionarios", {
    nome: "Gerente do Lote", email: emailAp, lojas: [loja],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  // a dona define o valor por item; vazio (o padrão) não mostra o lote
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/alcada");
  await page.getByLabel("Valor por item para aprovar em lote").fill("500,00");
  expect(await medirLayout(page, { navegacao: ".asst-nao-existe" })).toEqual([]);
  await provarPergunta(page, () => page.getByTestId("salvar-lote").click(), "Alterar opções", () => api.get("/config/alcada/opcoes"));
  await expect(page.getByText("Opções salvas.")).toBeVisible();

  const ctx = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctx.newPage();
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    await ap.goto("/configuracoes/aprovacoes-mcp");
    await expect(ap.getByTestId("am-linha-alcada")).toHaveCount(3);
    await ap.getByTestId("am-lote").click();
    await expect(ap.getByTestId("am-lote-item")).toHaveCount(2); // o de R$ 600 fica de fora
    await expect(ap.getByTestId("am-lote-confirmar")).toBeDisabled();
    for (const item of await ap.getByTestId("am-lote-item").all()) await item.locator("input").check();
    await expect(ap.getByTestId("am-lote-total")).toContainText("270,00");
    await expect(ap.getByTestId("am-lote-confirmar")).toBeDisabled();
    await ap.getByTestId("am-lote-frase").fill("APROVAR 2");
    expect(await medirLayout(ap, { navegacao: ".asst-nao-existe" })).toEqual([]);
    await ap.getByTestId("am-lote-confirmar").click();
    await expect(ap.getByText("2 pedido(s) aprovado(s).")).toBeVisible();
    await expect(ap.getByTestId("am-linha-alcada")).toHaveCount(1);
    await expect(ap.getByTestId("am-lote")).toHaveCount(0);
  } finally {
    await ctx.close();
  }
});

// A execução interrompida só nasce quando o servidor reinicia no meio dela: o detalhe é o real, com o desfecho dublado.
test("aprovações do MCP: execução interrompida diz quem aprovou, sem afirmar que não executou", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "mcpint", empresa: "MCP Interrompida E2E", nome: "Dona Interrompida" }, info);
  const put = await request.put("/v1/config/mcp", { headers: api.cabecalho, data: { expira_horas: 24, dono_aprova: true, regras: [{ classe: "cadastros", modo: "pedir" }] } });
  expect(put.ok(), await put.text()).toBeTruthy();
  const chave = (await api.post("/chaves-api", { nome: "Agente Interrompido E2E", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  await agentePede(request, chave, "Cliente Interrompido E2E");
  await page.route(/\/v1\/aprovacoes-mcp\/[0-9a-f-]{36}$/, async (rota) => {
    const resposta = await rota.fetch();
    await rota.fulfill({
      response: resposta,
      json: {
        ...(await resposta.json()), estado: "falhou", pode_decidir: false, desfecho: "Aprovado, mas a execução foi interrompida",
        erro_execucao: "A execução foi interrompida (o servidor reiniciou). Nada foi repetido: confira o resultado e peça de novo, se precisar.",
        decisor: "Maria Aprovadora", decidida_em: "2026-11-08T13:00:00Z",
      },
    });
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/configuracoes/aprovacoes-mcp");
  await page.getByTestId("am-revisar").click();
  const desfecho = page.getByTestId("am-desfecho");
  await expect(desfecho).toContainText(/Aprovado, mas a execução foi interrompida · aprovado por Maria Aprovadora · \d{2}\/\d{2}/);
  await expect(desfecho).toContainText("confira o resultado");
  await expect(page.getByText("não executado")).toHaveCount(0);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    expect(await medirLayout(page, { navegacao: ".asst-nao-existe", conteudo: ".am-desfecho, .am-desfecho *, .status" })).toEqual([]);
  }
});
