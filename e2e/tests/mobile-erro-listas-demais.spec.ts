// TD-ERRO-LISTAS-e (a última fatia): telas de cadastros, agenda, preços, relatórios e integrações com a API em 500 mostram
// «Não foi possível carregar» e «Tentar de novo», nunca o vazio («Nenhum envio agendado», «Nenhum preço de concorrente»), o
// formulário vazio (editar cliente) nem o Spinner sem fim (integrações); tentar de novo recarrega e cai no estado de verdade.
// As opções que nunca carregaram (a equipe e a agenda dela no formulário da agenda) avisam na faixa do campo. No Modo vendedor,
// sem rede, a tela de preços segue com o que já tinha carregado; o erro com «Tentar de novo» só aparece quando não há nada
// guardado. Computador e os perfis de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
// UX-26: os tipos de alerta da Segurança avisam na faixa do filtro e as chaves de API que falham mostram o erro, nunca a tabela vazia.
// ROB-77: o vendedor dos filtros de relatório (clientes inativos, carteira em risco, busca avançada), os grupos do relatório personalizado, a cota
// de envios das promoções e a lista «sem produto ligado» dos preços também avisam, em vez de ficarem vazios sem dizer por quê.
//   Sem E2E (precisam de um cadastro salvo com blocos, caro para o ganho; a guarda `check-erro-listas` os cobre): os vendedores e o
//   aviso das colunas escondidas do relatório personalizado salvo, e a prévia (produtos e logomarca) e os produtos do bloco da promoção.
// UX-43: as consultas caladas do Modo vendedor (campo) avisam com «Tentar de novo»: os produtos que o vendedor não vê (catálogo), os perfis
// da conta da venda, o que já foi contado na contagem, o mapa e a ficha da prospecção e o limite de crédito do cliente na revisão do pedido.
//   Sem E2E: a leitura do catálogo do aparelho (`local`), que segue calada de propósito (a consulta ao servidor, ao lado, tem o erro).
// UX-44: as preferências e a lista de pessoas da agenda, as camadas liberadas das configurações da agenda e, no portal do contador, a
// abertura da empresa, os pacotes de XML, o de-para, as pendências e as categorias do crédito de PIS/Cofins também avisam; abrir a empresa
// com a rede caída ou um erro 500 mostra o erro com «Tentar de novo», nunca «não está mais na sua carteira» (só o 403 diz isso).
// UX-25: o editar funcionário também mostra o erro no lugar do formulário vazio, e os tipos de endereço do formulário do cliente
// que nunca carregaram avisam na faixa do campo.
import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { novoNaAgenda } from "./helpers/agenda";
import { convidarEAceitarContador } from "./helpers/contador";
import { apiLogada, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista, respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { montarPedido } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParte } from "./helpers/cadastro";

test("cadastros, agenda, preços, relatórios e integrações: tela que falha mostra o erro com «Tentar de novo», não o vazio", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  const email = `tderroe.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Demais", email);

  // dados de preparo pela API: um cliente, um colega com acesso à agenda e dois produtos com preço de concorrente
  const api = await apiLogada(page.request, email, { verificarGet: true });
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Erro Cadastro", email: `cliente.${info.project.name}.${Date.now()}@nitrous.test` })).id as string;
  const loja = ((await api.get("/lojas")) as { id: string }[])[0].id;
  const grupo = (await api.post("/grupos-acesso", { nome: "Equipe agenda", permissoes: ["agenda.ver", "agenda.editar"] })).id as string;
  const colega = (await api.post("/funcionarios", {
    nome: "Colega Agenda",
    email: `colega.${info.project.name}.${Date.now()}@nitrous.test`,
    lojas: [loja],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  })).id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = async (nome: string, valor: string) => (await api.post("/produtos", { nome, custo: "1,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "10" }] })).id as string;
  const sabao = await produto("Sabão em pó 1 kg", "12.90");
  const amaciante = await produto("Amaciante 2 L", "15.90");
  const concorrente = (await api.post("/precos-concorrentes/empresas", { nome: "Atacado Vizinho" })).id as string;
  const envio = (await api.post("/precos-concorrentes/envios", { empresa_id: concorrente, tipo: "manual" })).id as string;
  await api.post(`/precos-concorrentes/envios/${envio}/gravar`, {
    linhas: [
      { nome: "Sabão em pó 1 kg", preco_centavos: 1190, qtd: 1, unidade: "un", item_id: sabao },
      { nome: "Amaciante 2 L", preco_centavos: 1490, qtd: 1, unidade: "un", item_id: amaciante },
    ],
  });

  // UX-43: uma contagem aberta e uma prospecção para as telas do Modo vendedor
  await api.post("/contagens", { nome: "Contagem Erro Campo" });
  const prospeccao = randomUUID();
  await api.post("/campo/prospeccoes", { id: prospeccao, nome: "Mercadinho Erro Campo", porte: "P", lat: -12.9714, lng: -38.5014, foto: "data:image/jpeg;base64,/9j/" });
  // o mapa pede as peças do OpenStreetMap depois do «Tentar de novo»: responde com um pixel, sem depender da internet
  const PIXEL = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
  await page.route("**/tile.openstreetmap.org/**", (route) => route.fulfill({ contentType: "image/png", body: PIXEL }));

  const abrirAgenda = async (p: Page) => {
    await novoNaAgenda(p);
    await expect(p.getByTestId("agenda-form")).toBeVisible();
    await p.getByTestId("agenda-tipo-compromisso").click();
  };

  const CASOS: CasoDeErro[] = [
    {
      nome: "editar cliente",
      url: `/cadastros/clientes/${cliente}/editar`,
      api: /\/v1\/clientes\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o cadastro do cliente",
      // nunca o formulário vazio, como se fosse um cadastro novo
      depois: (p) => p.getByTestId("nome"),
    },
    {
      nome: "editar funcionário",
      url: `/cadastros/funcionarios/${colega}`,
      api: /\/v1\/funcionarios\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o cadastro do funcionário",
      // nunca o formulário vazio: «Salvar» gravaria por cima do cadastro (UX-25)
      depois: (p) => p.getByTestId("func-nome"),
    },
    {
      nome: "tipos de endereço do cliente",
      url: "/cadastros/clientes/novo?completo=1",
      abrir: (p) => abrirParte(p, "Endereços"), // CEL-04: no celular o formulário é por partes
      api: /\/v1\/tipos-endereco(\?|$)/,
      erro: "Não foi possível carregar os tipos de endereço",
      faixa: true,
      // com a falha o tipo do endereço só tem «Tipo»; depois do «Tentar de novo», os tipos da empresa (UX-25)
      depois: (p) => p.getByLabel("Tipo de endereço").first().filter({ has: p.locator('option:not([value=""])') }),
    },
    {
      nome: "equipe da agenda",
      url: "/agenda",
      api: /\/v1\/agenda\/pessoas(\?|$)/,
      erro: "Não foi possível carregar as pessoas da equipe",
      faixa: true,
      // com a falha o campo «Convidar» aparece com a faixa, sem ninguém; depois do «Tentar de novo», o colega
      depois: (p) => p.getByTestId("agenda-equipe-seletor").getByRole("button", { name: "Colega Agenda" }),
      abrir: abrirAgenda,
    },
    // UX-44: a agenda abre com a visão padrão e avisa na faixa que não leu as preferências nem a lista de pessoas; nas configurações, sem as
    // preferências a tela mostra o erro (salvar mandaria o padrão por cima do que a pessoa tinha) e as camadas liberadas avisam na faixa
    {
      nome: "preferências da agenda",
      url: "/agenda",
      api: /\/v1\/agenda\/preferencias(\?|$)/,
      erro: "Não foi possível carregar as preferências da agenda",
      faixa: true,
      // a agenda segue na tela durante a falha: só a faixa some depois do «Tentar de novo»
      depois: (p) => p.getByTestId("agenda-titulo-visao"),
      ausente: false,
    },
    {
      nome: "pessoas da agenda da equipe",
      url: "/agenda/equipe",
      api: /\/v1\/agenda\/pessoas(\?|$)/,
      erro: "Não foi possível carregar a lista de pessoas",
      faixa: true,
      depois: (p) => p.getByTestId("agenda-titulo-visao"),
      ausente: false,
    },
    {
      nome: "preferências nas configurações da agenda",
      url: "/agenda/configuracoes",
      api: /\/v1\/agenda\/preferencias(\?|$)/,
      erro: "Não foi possível carregar as preferências da agenda",
      // nunca o Spinner sem fim nem o formulário com o padrão
      depois: (p) => p.getByTestId("agenda-prefs"),
    },
    {
      nome: "camadas liberadas nas configurações da agenda",
      url: "/agenda/configuracoes",
      api: /\/v1\/agenda(\?|$)/,
      erro: "Não foi possível carregar as camadas liberadas para o seu grupo",
      faixa: true,
      depois: (p) => p.getByTestId("agenda-prefs"),
      ausente: false,
    },
    {
      nome: "preços dos concorrentes",
      url: "/itens/precos-concorrentes",
      api: /\/v1\/precos-concorrentes\/itens(\?|$)/,
      erro: "Não foi possível carregar os preços dos concorrentes",
      depois: (p) => p.getByTestId("precos-tabela"),
    },
    {
      nome: "preços dos concorrentes sem produto ligado",
      url: "/itens/precos-concorrentes",
      api: /\/v1\/precos-concorrentes\/sem-ligacao(\?|$)/,
      erro: "Não foi possível carregar os produtos sem vínculo",
      // ROB-77: o chip «Sem produto ligado» troca a consulta; os dois produtos do preparo estão ligados, então o estado de verdade é o vazio
      depois: (p) => p.getByText("Todos os produtos estão vinculados"),
      abrir: (p) => p.getByTestId("precos-sem-ligacao").click(),
    },
    // ROB-77: as consultas que falhavam em silêncio em relatórios e marketing. O filtro de vendedor ganha a faixa («Tentar de novo») e
    // continua na tela; a cota de envios das promoções, que se atualiza a cada 5 s, avisa a falha da primeira leitura.
    {
      nome: "vendedores dos clientes inativos",
      url: "/relatorios/cadastros/clientes-inativos",
      api: /\/v1\/funcionarios(\?|$)/,
      erro: "Não foi possível carregar os vendedores",
      faixa: true,
      depois: (p) => p.getByLabel("Vendedor").locator('option:not([value=""])'),
      confere: "anexado",
      // CEL-16A: no celular o campo mora na folha de filtros; o aviso da falha fica na tela
      abrirDepois: celular ? (p) => p.getByRole("button", { name: /^Filtrar( \(\d+\))?$/ }).click() : undefined,
    },
    {
      nome: "vendedores da carteira em risco",
      url: "/relatorios/vendas/carteira-em-risco",
      api: /\/v1\/funcionarios(\?|$)/,
      erro: "Não foi possível carregar os vendedores",
      faixa: true,
      depois: (p) => p.getByLabel("Vendedor").locator('option:not([value=""])'),
      confere: "anexado",
      // CEL-16A: no celular o campo mora na folha de filtros; o aviso da falha fica na tela
      abrirDepois: celular ? (p) => p.getByRole("button", { name: /^Filtrar( \(\d+\))?$/ }).click() : undefined,
    },
    {
      nome: "vendedores da busca avançada de um relatório",
      url: "/relatorios/vendas/comissoes-produtos",
      api: /\/v1\/funcionarios(\?|$)/,
      erro: "Não foi possível carregar os vendedores",
      faixa: true,
      depois: (p) => p.getByTestId("filtro-vendedor_id").locator('option:not([value=""])'),
      confere: "anexado",
      abrir: (p) => p.getByTestId("rel-busca").click(),
    },
    {
      nome: "opções dos filtros da busca avançada de um relatório",
      url: "/relatorios/vendas/comissoes-produtos",
      api: /\/v1\/situacoes-pedido(\?|$)/,
      erro: "Não foi possível carregar as opções dos filtros",
      faixa: true,
      // a consulta termina bem quando uma fonte falha (`falha`): as demais opções seguem, e depois do «Tentar de novo» a situação vem preenchida
      depois: (p) => p.getByTestId("filtro-situacao_id").locator('option:not([value=""])'),
      confere: "anexado",
      abrir: (p) => p.getByTestId("rel-busca").click(),
    },
    {
      nome: "grupos de acesso do relatório personalizado",
      url: "/relatorios/personalizados/novo",
      api: /\/v1\/relatorios-personalizados\/grupos(\?|$)/,
      erro: "Não foi possível carregar os grupos de acesso",
      faixa: true,
      depois: (p) => p.getByTestId("pers-grupos").getByRole("checkbox").first(),
      abrir: async (p) => {
        await p.getByTestId("fonte-contas-a-receber").click();
        await p.getByTestId("fonte-continuar").click();
        await p.getByTestId("pers-salvar").click();
        await p.getByTestId("pers-vis-grupos").check();
      },
    },
    {
      nome: "cota de envios das promoções",
      url: "/marketing/promocoes",
      api: /\/v1\/marketing\/campanhas\/resumo(\?|$)/,
      erro: "Não foi possível carregar a cota de envios",
      faixa: true,
      depois: (p) => p.getByRole("region", { name: "Cota da plataforma" }),
      // o `resumo` relê a cada 5 s: clica no «Tentar de novo» logo que o alerta aparece, antes da leitura automática
      atualizaSozinha: true,
    },
    // UX-43: o Modo vendedor. O catálogo e a conta seguem na tela; a faixa avisa o que ficou sem carregar
    {
      nome: "produtos que o vendedor não vê (catálogo do campo)",
      url: "/campo",
      api: /\/v1\/campo\/catalogo\?(?=.*como_vendedor=true)/,
      erro: "Não foi possível carregar produtos ocultos para o vendedor",
      faixa: true,
      depois: (p) => p.getByRole("list", { name: "Produtos" }).first(),
      ausente: false,
    },
    {
      nome: "perfis da conta da venda",
      url: "/campo",
      api: /\/v1\/campo\/perfis-percentuais(\?|$)/,
      erro: "Não foi possível carregar os perfis salvos",
      faixa: true,
      depois: (p) => p.getByTestId("campo-perc-total"),
      ausente: false,
      abrir: async (p) => {
        await p.getByRole("searchbox", { name: "Buscar produto" }).fill("Sabão em pó 1 kg");
        await p.getByRole("button", { name: "Abrir Sabão em pó 1 kg" }).click();
        await p.getByRole("dialog", { name: "Sabão em pó 1 kg" }).getByTestId("campo-conta-abrir").click();
        await p.getByRole("dialog", { name: "Conta da venda" }).getByTestId("campo-conta-percentuais").click();
      },
    },
    {
      nome: "o que já foi contado na contagem",
      url: "/campo/contagem",
      api: /\/v1\/contagens\/[0-9a-f-]{36}\/minhas(\?|$)/,
      erro: "Não foi possível carregar a contagem já registrada",
      // nunca «Nada contado ainda»: quem contou acharia que perdeu a contagem
      depois: (p) => p.getByText("Nenhum produto contado"),
    },
    {
      nome: "mapa da prospecção",
      url: "/campo/prospeccao",
      api: /\/v1\/campo\/prospeccoes\/mapa(\?|$)/,
      erro: "Não foi possível carregar o mapa",
      faixa: true,
      depois: (p) => p.getByTestId("prospeccao"),
      ausente: false,
    },
    {
      nome: "ficha da prospecção",
      url: `/campo/prospeccao/${prospeccao}`,
      api: /\/v1\/campo\/prospeccoes\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar a prospecção",
      // nunca «Ficha indisponível. Conecte-se…», que mandava a pessoa atrás de um sinal que já tinha
      depois: (p) => p.getByRole("heading", { name: "Mercadinho Erro Campo" }),
    },
    { nome: "envios agendados", url: "/relatorios/agendados", api: /\/v1\/relatorios-agendados(\?|$)/, erro: "Não foi possível carregar os envios agendados", depois: (p) => p.getByText("Nenhum envio agendado") },
    { nome: "integrações", url: "/configuracoes/integracoes", api: /\/v1\/integracoes\/catalogo(\?|$)/, erro: "Não foi possível carregar as integrações", depois: (p) => p.getByRole("heading", { level: 1, name: "Integrações" }) },
    // UX-26: os tipos de alerta da Segurança avisam na faixa do filtro (antes o «Tipo» só tinha «todos»), e as chaves de API que
    // falham mostram o erro, nunca a tabela vazia
    {
      nome: "tipos de alerta da segurança",
      url: "/configuracoes/seguranca",
      api: /\/v1\/config\/seguranca(\?|$)/,
      erro: "Não foi possível carregar os tipos de alerta",
      faixa: true,
      depois: (p) => p.getByLabel("Tipo de alerta").filter({ has: p.locator('option:not([value=""])') }),
    },
    { nome: "chaves de API", url: "/configuracoes/chaves-api", api: /\/v1\/chaves-api(\?|$)/, erro: "Não foi possível carregar as chaves de API", depois: (p) => p.getByText("Nenhuma chave ainda") },
  ];

  // nesta tela o `depois` de alguns casos acha mais de um elemento (o campo «nome» do cliente): confere o primeiro
  for (const c of CASOS) await test.step(`${c.nome}: 500`, () => conferirErroDeLista(page, c, { toque, confere: "primeiro" }));

  // UX-43: a revisão do pedido sem a ficha do cliente não mostra o ponto de crédito; o rascunho montado antes fica guardado no aparelho
  await test.step("revisar o pedido: o limite de crédito que falha avisa, sem esconder o pedido", async () => {
    await montarPedido(page, "Cliente Erro Cadastro", "Sabão em pó 1 kg");
    await conferirErroDeLista(page, {
      nome: "limite de crédito do cliente na revisão",
      url: "/campo/revisar",
      api: /\/v1\/clientes\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o limite de crédito do cliente",
      faixa: true,
      depois: (p) => p.getByTestId("campo-revisar"),
      ausente: false,
    }, { toque });
  });

  await test.step("editar cliente: depois do erro, o formulário vem preenchido", async () => {
    await page.goto(`/cadastros/clientes/${cliente}/editar`);
    await expect(page.getByTestId("nome").first()).toHaveValue("Cliente Erro Cadastro");
  });

  await test.step("editar funcionário: depois do erro, o formulário vem preenchido", async () => {
    await page.goto(`/cadastros/funcionarios/${colega}`);
    await expect(page.getByTestId("func-nome")).toHaveValue("Colega Agenda");
  });

  await test.step("agenda da equipe: depois do erro, a lista de pessoas vem preenchida", async () => {
    await page.goto("/agenda/equipe");
    // no celular e no tablet a lista fica na gaveta «Camadas»
    await expect(page.getByTestId("agenda-titulo-visao")).toBeVisible();
    const camadas = page.getByTestId("agenda-filtros");
    if (await camadas.isVisible()) await camadas.click();
    await expect(page.getByTestId("agenda-lateral").getByText("Colega Agenda")).toBeVisible();
  });

  await test.step("agenda da equipe: a faixa «Ocupado» que falha avisa, sem esconder o convidado", async () => {
    const f = await falharLista(page, /\/v1\/agenda\/disponibilidade(\?|$)/, 1);
    await page.goto("/agenda");
    await abrirAgenda(page);
    await page.getByTestId("agenda-equipe-seletor").getByRole("button", { name: "Colega Agenda" }).click();
    const ocupacao = page.getByTestId("agenda-ocupacao");
    const erro = ocupacao.getByRole("alert").filter({ hasText: "Não foi possível carregar a agenda da equipe" });
    await expect(erro).toBeVisible();
    // sem a falha, a faixa diria «Livre» para cada um, como se ninguém tivesse compromisso
    await expect(ocupacao.getByTestId("agenda-ocupacao-pessoa")).toHaveCount(0);
    await verificaNaTela(erro, "erro da agenda da equipe");
    const tentar = erro.getByRole("button", { name: "Tentar novamente" });
    if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await tentar.click();
    await expect(ocupacao.getByTestId("agenda-ocupacao-pessoa")).toHaveCount(2);
    await expect(erro).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  // o Modo vendedor é do celular e do tablet
  if (toque) await test.step("Modo vendedor sem rede: os preços já consultados seguem na tela; sem nada guardado, o erro com «Tentar de novo»", async () => {
    // o relógio anda sozinho; adiantar 16 s passa o staleTime (15 s, lib/query-client.ts) sem esperar, e a volta à tela
    // refaz a consulta de verdade (sem isto o cache fresco nem tentaria a rede e o caso passaria sem testar nada)
    await page.clock.install();
    await page.goto("/campo/precos");
    await expect(page.getByTestId("campo-precos")).toBeVisible();
    const consultar = page.getByRole("tab", { name: "Consultar produto" }).or(page.getByRole("button", { name: "Consultar produto" })).first();
    await consultar.click();
    const linhaSabao = page.getByTestId("campo-precos").getByText("Sabão em pó 1 kg");
    await expect(linhaSabao).toBeVisible();
    await expect(page.getByTestId("campo-precos").getByText("Amaciante 2 L")).toBeVisible();
    await linhaSabao.click();
    await expect(page.getByTestId("precos-ranking")).toContainText("Atacado Vizinho");

    // a rede cai (Wi-Fi sem internet): toda leitura dos preços aborta até voltar. A rota mais nova vale primeiro, então a lista e o
    // ranking contam as falhas à parte (o envio do encarte, na outra aba, também relê o concorrente e o gasto)
    await page.clock.fastForward(16_000);
    const geral = await falharLista(page, /\/v1\/precos-concorrentes\//, 999, "rede");
    const lista = await falharLista(page, /\/v1\/precos-concorrentes\/itens(\?|$)/, 999, "rede");
    const ranking = await falharLista(page, /\/v1\/precos-concorrentes\/itens\/[0-9a-f-]{36}(\?|$)/, 999, "rede");
    await page.getByRole("link", { name: "‹ Preços dos concorrentes" }).click();
    await consultar.click();
    // a lista velha refaz a consulta: a busca e a repetição da queda de rede (query-client) falham
    await expect.poll(() => lista.falhas()).toBeGreaterThanOrEqual(2);
    // a lista guardada segue, sem trocar por erro nem pela faixa de «desatualizado»
    await expect(linhaSabao).toBeVisible();
    await expect(page.getByTestId("campo-precos").getByText("Amaciante 2 L")).toBeVisible();
    await expect(page.getByRole("alert").filter({ hasText: /Não foi possível/ })).toHaveCount(0);
    await linhaSabao.click();
    await expect.poll(() => ranking.falhas()).toBeGreaterThanOrEqual(2);
    await expect(page.getByTestId("precos-ranking")).toContainText("Atacado Vizinho");
    await expect(page.getByRole("alert").filter({ hasText: /Não foi possível/ })).toHaveCount(0);

    // o amaciante nunca foi aberto neste aparelho: não há nada guardado, então vem o erro com «Tentar de novo»
    await page.getByRole("link", { name: "‹ Preços dos concorrentes" }).click();
    await consultar.click();
    await page.getByTestId("campo-precos").getByText("Amaciante 2 L").click();
    const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar o produto" });
    await expect(erro).toBeVisible();
    await expect(erro).toContainText("Sem conexão. Confira a internet e tente novamente.");
    await verificaNaTela(erro, "erro do ranking sem rede");
    const tentar = erro.getByRole("button", { name: "Tentar novamente" });
    conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    for (const f of [ranking, lista, geral]) await f.parar();
    await tentar.click();
    await expect(page.getByTestId("precos-ranking")).toContainText("Atacado Vizinho");
    await expect(erro).toHaveCount(0);
  });
});

// UX-44: o portal do contador abre sem login por link; os erros dele falam claro, sem tom técnico, e dizem «Tentar de novo».
test("portal do contador: abrir a empresa, pacotes, de-para, pendências e categorias do PIS/Cofins com a API em erro mostram «Tentar de novo»", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque } = perfil(info);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const { email } = await empresaPorApi(request, { prefixo: "ctderro", empresa: `Contador Erro ${sufixo}`, nome: "Dono Contador Erro", base }, info);
  const { ct, ctx, tenantId } = await convidarEAceitarContador(page, request, browser, info, { email, senha: SENHA, emailContador: `ct.erro.${sufixo}@nitrous.test` });
  try {
    const empresa = `/contador/empresa/${tenantId}`;
    const CASOS: CasoDeErro[] = [
      {
        // a internet cai ou a API dá 500 ao abrir: erro com «Tentar de novo», nunca «não está mais na sua carteira»
        nome: "abrir a empresa",
        url: empresa,
        api: /\/v1\/contador\/empresas\/[0-9a-f-]{36}\/sessao(\?|$)/,
        metodo: "POST",
        erro: "Não foi possível carregar a empresa",
        depois: (p) => p.getByTestId("aba-arquivos"),
        vazio: (p) => p.getByText("não está mais na sua carteira"),
      },
      {
        nome: "resumo da empresa",
        url: empresa,
        api: /\/v1\/contador\/resumo(\?|$)/,
        erro: "Não foi possível carregar a empresa",
        depois: (p) => p.getByTestId("aba-arquivos"),
      },
      {
        nome: "pacotes de XML",
        url: empresa,
        api: /\/v1\/contador\/pacotes(\?|$)/,
        erro: "Não foi possível carregar os pacotes de XML",
        depois: (p) => p.getByText("Nenhum pacote deste mês ainda."),
      },
      {
        nome: "categorias do crédito de PIS e Cofins",
        url: empresa,
        api: /\/v1\/contador\/sped\/contribuicoes\/categorias(\?|$)/,
        erro: "Não foi possível carregar as categorias com direito a crédito",
        faixa: true,
        depois: (p) => p.getByTestId("contrib-gerar"),
        ausente: false,
        abrir: (p) => p.getByTestId("aba-sped").click(),
      },
      {
        // sem as regras salvas, gerar mandaria a lista vazia e apagaria as escolhas: os botões ficam desligados até ler
        nome: "regras salvas do crédito de PIS e Cofins",
        url: empresa,
        api: /\/v1\/contador\/sped\/contribuicoes\/regras(\?|$)/,
        erro: "Não foi possível carregar as categorias já selecionadas para o crédito",
        faixa: true,
        depois: (p) => p.locator('[data-testid="contrib-gerar"]:enabled'),
        abrir: (p) => p.getByTestId("aba-sped").click(),
      },
      {
        nome: "contas do de-para",
        url: empresa,
        api: /\/v1\/contador\/depara(\?|$)/,
        erro: "Não foi possível carregar as contas da empresa",
        depois: (p) => p.getByTestId("depara-contas"),
        abrir: (p) => p.getByTestId("aba-plano").click(),
      },
      {
        nome: "pendências com a empresa",
        url: empresa,
        api: /\/v1\/contador\/pendencias(\?|$)/,
        erro: "Não foi possível carregar as pendências",
        depois: (p) => p.getByTestId("pend-lista"),
        abrir: (p) => p.getByTestId("aba-pendencias").click(),
      },
    ];
    for (const c of CASOS) await test.step(`${c.nome}: 500`, () => conferirErroDeLista(ct, c, { toque }));

    // o acesso revogado (403) segue dizendo que a empresa saiu da carteira, sem «Tentar de novo»
    await test.step("abrir a empresa: o 403 segue dizendo que a empresa não está mais na carteira", async () => {
      await ct.route(/\/v1\/contador\/empresas\/[0-9a-f-]{36}\/sessao(\?|$)/, (route) =>
        route.fulfill(respostaProblema(403, "Forbidden", { detail: "Esta empresa não está na sua carteira." })));
      await ct.goto(empresa);
      await expect(ct.getByRole("alert").filter({ hasText: "Esta empresa não está mais na sua carteira." })).toBeVisible();
      await expect(ct.getByRole("button", { name: "Tentar novamente" })).toHaveCount(0);
    });
  } finally {
    await ctx.close();
  }
});
