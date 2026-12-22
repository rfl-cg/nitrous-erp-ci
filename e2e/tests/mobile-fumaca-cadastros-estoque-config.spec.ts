import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { apiUrl } from "./api-url";
import { hoje as hojeBR } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { emailUnico, entrar } from "./helpers/empresa";
import { confereRota, vigiarConsole, type RotaFumaca } from "./helpers/fumaca";
import { contextoDoPerfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

// COV-02b — fumaça das rotas de estoque, cadastros, itens, relatórios, configurações, modo vendedor e públicas que nenhum spec abria
// (docs/COBERTURA-ROTAS.md). Mesmo método do COV-02a (helpers/fumaca.ts): cada rota abre com os dados criados por API (token próprio),
// espera o título e confirma sem erro no console, sem rolagem lateral (helpers/layout.ts) e com o foco inicial no lugar (nada de campo
// de texto tomando o foco ao abrir, o que abriria o teclado no toque). Roda no computador e nos perfis de toque (mobile-*.spec.ts).
// `/contador` e `/contador/empresa/$tenantId` já contam como cobertas (aceite do convite com 2FA e carteira em mobile-contabilidade.spec.ts).

const run = Date.now().toString(36) + Math.floor(Math.random() * 1000).toString(36);

test("fumaça: estoque, cadastros, itens, relatórios, configurações, modo vendedor e links públicos abrem limpos", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.outro(420_000));
  // hasTouch e não isMobile: o perfil tablet-1024 é de toque com isMobile:false
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const contexto = await contextoDoPerfil(browser, info);
  const page = await contexto.newPage();
  const erros = vigiarConsole(page);
  const todos: string[] = [];
  try {
    // o preparo usa o `request` à parte: o page.request divide os cookies com a página, e o cookie de sessão da confirmação já a deixaria logada
    const api = await empresaPorApi(request, { prefixo: "fumaca2", empresa: `Fumaça B ${info.project.name} ${run}`, nome: "Admin Fumaça", base, verificarGet: true }, info);
    const { email, get } = api;
    const enviar = (m: "POST" | "PUT", p: string, data: unknown) => api.chamar(m, p, data);
    // a página entra logada (o app guarda a sessão no armazenamento do navegador)
    await entrar(page, email, { aguardarSaida: true });
    await fazerDepois(page);

    // ---- dados ----
    const lojaId = (await get("/lojas"))[0].id as string;
    const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const fornecedor = await enviar("POST", "/fornecedores", { tipo_pessoa: "PJ", nome: `Fornecedor Fumaça ${run}` });
    const transportadora = await enviar("POST", "/transportadoras", { tipo_pessoa: "PJ", nome: `Transportadora Fumaça ${run}` });
    const servico = await enviar("POST", "/servicos", { nome: `Serviço Fumaça ${run}`, valor_venda: "50", lojas: [{ loja_id: lojaId }] });
    const produto = await enviar("POST", "/produtos", { nome: `Produto Fumaça ${run}`, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] });
    const compra = await enviar("POST", "/compras-servicos", { fornecedor_id: fornecedor.id, data_emissao: hojeBR(), itens: [{ item_id: servico.id, quantidade: "1", custo_unit: "10" }] });
    const webhook = await enviar("POST", "/webhooks", { nome: `Webhook Fumaça ${run}`, url: "http://127.0.0.1:9/hook", eventos: ["venda.criada"] });
    const prospeccao = await enviar("POST", "/campo/prospeccoes", { id: randomUUID(), nome: "Mercadinho Fumaça", porte: "P", lat: -12.97, lng: -38.5, foto: "data:image/jpeg;base64,/9j/" });

    // relatório personalizado salvo, sobre a primeira fonte do catálogo, com período relativo (o fixo exige de/até)
    const fontes = (await get("/relatorios-personalizados/fontes")) as { id: string; colunas: { id: string }[] }[];
    const relatorio = await enviar("POST", "/relatorios-personalizados", {
      nome: `Relatório Fumaça ${run}`, visibilidade: "eu", definicao: { fonte: fontes[0]!.id, colunas: fontes[0]!.colunas.slice(0, 2).map((c) => c.id), periodo: "mes_atual" },
    });

    // pedido de escrita de um agente (MCP) aguardando aprovação
    await enviar("PUT", "/config/mcp", { expira_horas: 24, dono_aprova: true, regras: [{ classe: "cadastros", modo: "pedir" }] });
    const chave = (await enviar("POST", "/chaves-api", { nome: `Agente Fumaça ${run}`, escopos: ["mcp:read", "mcp:write"] })).chave as string;
    const pedido = await request.post((await apiUrl(request)) + "/mcp", {
      headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: `Cliente do agente ${run}`, justificativa_pedido: "Fumaça de rotas" } } },
    });
    expect(await pedido.text()).toContain("aguardando_aprovacao");
    const lista = await get("/aprovacoes-mcp");
    const aprovacao = ((lista.items ?? lista) as { id: string }[])[0]!.id;

    // carga de entrega com uma venda; o entregador é o próprio funcionário de quem está logado (abre a carga no modo vendedor)
    const cliente = await enviar("POST", "/clientes", { tipo_pessoa: "PF", nome: `Cliente Entrega ${run}`, documento: "86288366757" });
    const formas = (await get("/formas-pagamento")) as { id: string }[];
    const venda = await enviar("POST", "/vendas", { cliente_id: cliente.id, data: hojeBR(), itens: [{ item_id: produto.id, quantidade: "2" }], parcelas: [{ vencimento: hojeBR(), valor: "20,00", forma_id: formas[0]!.id }] });
    const funcionarios = await get("/funcionarios");
    const eu = ((funcionarios.items ?? funcionarios) as { id: string; email: string }[]).find((f) => f.email === email)!;
    expect(eu, "funcionário do próprio dono").toBeTruthy();
    const caixa = await enviar("POST", "/financeiro/contas-bancarias", { nome: "Caixa entregador", saldo_inicial: "0" });
    const entregue = await enviar("POST", "/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true });
    await enviar("PUT", "/entregas/config", { situacao_entregue_id: entregue.id, entregadores: [{ funcionario_id: eu.id, conta_id: caixa.id }] });
    const carga = await enviar("POST", "/entregas", { entregador_id: eu.id, paradas: [{ pedido_id: venda.id, receber: true }] });

    // cotação: o link do fornecedor vem do detalhe (como em estoque.spec.ts), sem e-mail
    const cotacao = await enviar("POST", "/cotacoes", { data: hojeBR(), fornecedores: [{ fornecedor_id: fornecedor.id, email: emailUnico("fornecedor", info) }], itens: [{ item_id: produto.id, quantidade: "2" }] });
    const tokenCotacao = String((await get(`/cotacoes/${cotacao.id}`)).fornecedores[0].link).split("/").pop();

    const rotas: RotaFumaca[] = [
      // estoque e compras de serviço
      { caminho: `/estoque/compras-servicos/${compra.id}/editar`, titulo: /Editar compra/ },
      // cadastros (a gestão de prospecção só tem <h2>)
      { caminho: `/cadastros/fornecedores/${fornecedor.id}`, titulo: /Fornecedor Fumaça/ },
      { caminho: `/cadastros/fornecedores/${fornecedor.id}/editar`, titulo: "Editar fornecedor" },
      { caminho: "/cadastros/fornecedores/importar", titulo: "Importar fornecedores" },
      { caminho: `/cadastros/transportadoras/${transportadora.id}`, titulo: /Transportadora Fumaça/ },
      { caminho: `/cadastros/transportadoras/${transportadora.id}/editar`, titulo: "Editar transportadora" },
      { caminho: "/cadastros/prospeccao", titulo: "Prospecção", nivel: 2 },
      // itens
      { caminho: `/itens/servicos/${servico.id}`, titulo: /Serviço Fumaça/ },
      { caminho: `/itens/servicos/${servico.id}/editar`, titulo: "Editar serviço" },
      { caminho: "/itens/servicos/importar", titulo: "Importar serviços" },
      // relatórios e configurações
      { caminho: "/relatorios/personalizados/novo", titulo: "Novo relatório" },
      { caminho: `/relatorios/personalizados/${relatorio.id}`, titulo: `Relatório Fumaça ${run}` },
      { caminho: `/configuracoes/aprovacoes-mcp/${aprovacao}`, titulo: "Criar cliente" },
      { caminho: "/configuracoes/condicoes-pagamento/nova", titulo: /condição de pagamento/i },
      { caminho: `/configuracoes/webhooks/${webhook.webhook.id}`, titulo: /Webhook Fumaça/ },
      // modo vendedor (o título do cabeçalho é «Modo vendedor» nas telas de entrega e de carga)
      { caminho: `/campo/entregas/${carga.id}`, titulo: "Modo vendedor", esperar: page.getByTestId("campo-carga") },
      { caminho: `/campo/precos/${produto.id}`, titulo: "Preços dos concorrentes" },
      { caminho: `/campo/prospeccao/${prospeccao.id}`, titulo: "Prospecção" },
    ];
    for (const rota of rotas) {
      todos.push(...(await confereRota(page, rota, erros, minimo)));
    }

    // ---- links públicos, sem sessão (outro contexto, mesmo perfil) ----
    const anonimo = await contextoDoPerfil(browser, info);
    const publica = await anonimo.newPage();
    const errosPublica = vigiarConsole(publica);
    try {
      // os tokens de consentimento e descadastro são assinados no envio de uma campanha; o link de teste (inválido) abre a tela
      // com o aviso, e o único erro de console aceito é o 404 da consulta do link
      const linkInvalido = /Failed to load resource.*404/;
      for (const rota of [
        { caminho: `/cotacao/${tokenCotacao}`, titulo: /Olá, Fornecedor Fumaça/ },
        { caminho: "/consentimento/token-de-teste-invalido", titulo: "Promoções por e-mail", tolera: linkInvalido },
        { caminho: "/d/token-de-teste-invalido", titulo: "Promoções por e-mail", tolera: linkInvalido },
        { caminho: "/contador/entrar", titulo: /entrar|contador/i },
      ] as RotaFumaca[]) todos.push(...(await confereRota(publica, rota, errosPublica, minimo)));
    } finally {
      await anonimo.close();
    }
    expect(todos, "erros no console").toEqual([]);
  } finally {
    await contexto.close();
  }
});
