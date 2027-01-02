import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { abrirQuadroSemLocalizacao, desenharAssinatura } from "./helpers/assinatura-quadro";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { sqlNoBanco } from "./helpers/banco";
import { verificaLayout } from "./helpers/layout";
import { abrirItensDoPedido, abrirAbaDosPedidos, adicionarAoPedido, assinarDaRevisao, botaoEnviar, cartaoRascunho, concluirCelular, ctaDoPasso, enviarDaRevisao, folhaCliente, linhaCat, montarPedido, noCelular, pagarERevisar, salvarDaRevisao, totalDoPedido } from "./helpers/pedido-passos";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { ehCelular } from "./helpers/navegacao";

// Correções da revisão do fecho da venda: código do gerente no «Enviar agora», pedido aguardando aprovação, o cartão na aba onde a pessoa
// está, «Deixar N» descontando o que já está no pedido, «1.000» como mil e o celular do cliente na cópia.
// Cada caso monta a própria empresa: um não depende do outro.

const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .sheet .btn, .cp-fecho .btn, .cp-stp button, .cp-deixar" };
const run = Date.now().toString(36);
const cafe = `Café CORR ${run}`;
const arroz = `Arroz CORR ${run}`;
const cliente = `Cliente CORR ${run}`;

test.describe("Modo vendedor: correções do fecho da venda", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let H: Record<string, string> = {};
  let idCliente = "";
  let adm = "";

  const cartao = () => page.getByTestId("campo-card-envio");
  const orcamentos = async () => ((await (await page.request.get(`/v1/orcamentos?cliente_id=${idCliente}&per_page=50`, { headers: H })).json()) as { items: unknown[] }).items.length;
  const titulo = (nome: string) => cartao().getByRole("heading", { name: nome });

  const assinar = async () => {
    await assinarDaRevisao(page);
    await abrirQuadroSemLocalizacao(page);
    await desenharAssinatura(page, toque);
    await page.getByTestId("assinatura-confirmar").click();
    await expect(page.getByTestId("campo-assinado-folha")).toBeVisible();
  };

  /** Pedido com desconto acima do limite do vendedor, liberado na revisão com o código do gerente. */
  const montarComCodigo = async () => {
    await adicionarAoPedido(page, cafe);
    if (noCelular(page)) {
      // no celular o desconto da linha e o do pedido são acertados na revisão
      await concluirCelular(page, cliente);
      await page.getByTestId("campo-linha").getByLabel(`Desconto % de ${cafe}`).fill("10");
      await page.getByTestId("campo-mais-opcoes").click();
      await page.getByTestId("campo-desconto-geral").fill("10");
      await page.keyboard.press("Escape");
    } else {
      await page.goto("/campo/pedido");
      await page.getByTestId("campo-linha").getByLabel(`Desconto % de ${cafe}`).fill("10");
      await page.getByTestId("campo-mais-opcoes").click();
      await page.getByTestId("campo-desconto-geral").fill("10");
      await page.getByTestId("campo-cliente-card").click();
      await folhaCliente(page).getByRole("option", { name: new RegExp(cliente) }).click();
      await page.getByTestId("campo-cliente-usar").click();
      await pagarERevisar(page, cliente);
    }
    await expect(page.getByTestId("campo-pontos")).toContainText("código de gerente");
    await page.getByTestId("campo-codigo-gerente").fill("7070");
    await page.getByTestId("campo-codigo-aplicar").click();
    await expect(page.getByTestId("campo-sem-pontos")).toContainText("Nenhuma pendência");
  };

  /** O sistema responde que o orçamento entrou, mas espera aprovação (PERM-09). */
  const comAprovacao = () =>
    page.route("**/v1/orcamentos", async (r) => {
      if (r.request().method() !== "POST") return r.continue();
      const resposta = await r.fetch();
      await r.fulfill({ response: resposta, json: { ...(await resposta.json()), aviso_aprovacao: "Aguardando aprovação" } });
    });

  /** Digita a quantidade na linha do pedido. */
  const digitarNoPedido = async (nome: string, valor: string) => {
    const linha = page.getByTestId("campo-linha").filter({ hasText: nome });
    await linha.getByTestId("campo-qtd").click();
    await linha.getByTestId("campo-qtd-campo").fill(valor);
    await linha.getByTestId("campo-qtd-campo").press("Enter");
  };

  test.beforeEach(async ({ browser }, info) => {
    toque = perfil(info).toque;
    const emails = emailsUnicos("corr", info);
    const admin = emails("admin");
    adm = admin;
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Corr ${run} ${info.project.name} ${info.line}`, admin, { nome: "Admin Corr" });
    const { cabecalho, post } = await apiLogada(page.request, admin);
    H = cabecalho;
    const loja = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id as string;
    const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: H })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await post("/produtos", { nome: cafe, precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "500" }] });
    await post("/produtos", { nome: arroz, precos: [{ tabela_id: tabela, valor: "3.00" }], lojas: [{ loja_id: loja, atual: "8" }] });
    const permissoes = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar"];
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor das correções", permissoes })).id as string;
    const vendedor = (await post("/funcionarios", { nome: "Vera Vendedora", email: emails("vend"), lojas: [loja], desconto_max_pct: "10", acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    await post("/funcionarios", { nome: "Marta Gerente", email: emails("ger"), lojas: [loja], codigo_gerente: "7070", acesso: { permitir: false } });
    idCliente = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, vendedor_id: vendedor, telefone: "(75) 3333-0003", celular: "(75) 98888-0004" })).id as string;
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterEach(async () => {
    await ctx?.close();
  });

  test("«Enviar agora» leva o código do gerente aplicado na revisão", async () => {
    await montarComCodigo();
    await assinar();
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(titulo("Pedido enviado")).toBeVisible();
    expect(await orcamentos()).toBe(1);
  });

  test("«Colocar na fila» leva o código do gerente, só na memória", async () => {
    await montarComCodigo();
    await assinar();
    await ctx.setOffline(true);
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(titulo("Aguardando envio")).toBeVisible();
    await ctx.setOffline(false);
    await expect(cartao()).toHaveAttribute("data-estado", "enviado", { timeout: 30_000 });
    expect(await orcamentos()).toBe(1);
  });

  test("aguardando aprovação: o cartão diz isso e não oferece a cópia", async () => {
    await montarPedido(page, cliente, cafe);
    await comAprovacao();
    await botaoEnviar(page).click();
    if (noCelular(page)) {
      // a tela «Pedido enviado» do celular diz o mesmo que o cartão e não oferece a cópia
      await expect(page.getByRole("heading", { name: "Aguardando aprovação" })).toBeVisible();
      await expect(page.getByTestId("campo-enviado-copia")).toHaveCount(0);
      await page.getByTestId("campo-enviado-pedidos").click();
    }
    await expect(titulo("Aguardando aprovação")).toBeVisible();
    await expect(cartao()).not.toContainText("Pedido enviado");
    await expect(page.getByTestId("campo-card-copia")).toHaveCount(0);
    await expect(page.getByTestId("campo-card-novo")).toBeVisible();
  });

  test("aguardando aprovação também quando o pedido sobe da fila", async () => {
    await montarPedido(page, cliente, cafe);
    await assinar();
    await ctx.setOffline(true);
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(titulo("Aguardando envio")).toBeVisible();
    await comAprovacao();
    await ctx.setOffline(false);
    await expect(cartao()).toHaveAttribute("data-estado", "enviado", { timeout: 30_000 });
    await page.getByTestId("campo-sincronia-fechar").click(); // o resumo da sincronia cobre a tela
    await expect(titulo("Aguardando aprovação")).toBeVisible();
    await expect(page.getByTestId("campo-card-copia")).toHaveCount(0);
  });

  test("aguardando aprovação: «No sistema» não oferece a cópia e o cartão acompanha a decisão", async () => {
    let esperando = true;
    await page.clock.install();
    // o pedido de aprovação aberto aparece na lista do sistema até o escritório decidir
    await page.route(/\/v1\/orcamentos\?/, async (r) => {
      const resposta = await r.fetch();
      const corpo = (await resposta.json()) as { items: Record<string, unknown>[] };
      await r.fulfill({ response: resposta, json: { ...corpo, items: corpo.items.map((i) => ({ ...i, aguardando_aprovacao: esperando })) } });
    });
    await montarPedido(page, cliente, cafe);
    await comAprovacao();
    await enviarDaRevisao(page);
    await expect(titulo("Aguardando aprovação")).toBeVisible();
    await abrirAbaDosPedidos(page, "No sistema");
    const linha = page.getByTestId("campo-no-sistema");
    await expect(linha).toContainText("Aguardando aprovação");
    await expect(page.getByTestId("campo-copia-cliente")).toHaveCount(0);
    if (toque) await verificaLayout(page, LAYOUT);

    // aprovado: a lista se atualiza quando o sinal volta (sem consulta nova de tempos em tempos) e o cartão acompanha
    esperando = false;
    await page.clock.fastForward("00:30");
    await ctx.setOffline(true);
    await ctx.setOffline(false);
    await expect(titulo("Pedido enviado")).toBeVisible();
    await expect(linha).not.toContainText("Aguardando aprovação");
    await expect(page.getByTestId("campo-card-copia")).toBeVisible();
    await expect(page.getByTestId("campo-copia-cliente")).toBeVisible();
  });

  test("aprovação recusada: o cartão e «No sistema» dizem o que fazer e não oferecem a cópia", async () => {
    // sem simulação: o pedido de aprovação do campo só se abre com o acesso no modo «ativo»
    const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${adm}')`, process.env.E2E_DB_LIMITES);
    test.skip(!ativo, "sem E2E_DB_LIMITES para ligar o módulo");
    await page.clock.install();
    // a regra pede aprovação de qualquer venda acima de R$ 1,00 e o escritório recusa de verdade
    const regra = await page.request.put("/v1/config/alcada", { headers: H, data: { tipo: "venda", limite: "1,00", ativo: true } });
    expect(regra.ok(), await regra.text()).toBeTruthy();
    await montarPedido(page, cliente, cafe);
    await enviarDaRevisao(page);
    await expect(titulo("Aguardando aprovação")).toBeVisible();
    await abrirAbaDosPedidos(page, "No sistema");
    const linha = page.getByTestId("campo-no-sistema");
    await expect(linha).toContainText("Aguardando aprovação");
    await expect(page.getByTestId("campo-copia-cliente")).toHaveCount(0);

    const pendentes = (await (await page.request.get("/v1/aprovacoes?estado=pendente", { headers: H })).json()) as { items: { id: string }[] };
    const recusa = await page.request.post(`/v1/aprovacoes/${pendentes.items[0].id}/rejeitar`, { headers: H, data: { motivo: "Abaixo do mínimo" } });
    expect(recusa.ok(), await recusa.text()).toBeTruthy();
    await page.clock.fastForward("00:30");
    await ctx.setOffline(true);
    await ctx.setOffline(false);
    await expect(titulo("Aprovação recusada")).toBeVisible();
    await expect(cartao()).toContainText("Contate o escritório antes de enviar este pedido ao cliente.");
    await expect(cartao()).not.toContainText("Pedido enviado");
    await expect(linha).toContainText("Aprovação recusada");
    await expect(linha).toContainText("Contate o escritório antes de enviar este pedido ao cliente.");
    await expect(page.getByTestId("campo-card-copia")).toHaveCount(0);
    await expect(page.getByTestId("campo-copia-cliente")).toHaveCount(0);
    if (toque) await verificaLayout(page, LAYOUT);
  });

  for (const caminho of ["pela linha da lista", "pela folha do rascunho"] as const) {
    test(`enviar ${caminho}: o cartão aparece na aba em que a pessoa está`, async () => {
      await montarPedido(page, cliente, cafe);
      await salvarDaRevisao(page);
      if (caminho === "pela linha da lista") await cartaoRascunho(page, cliente).getByTestId("campo-rascunho-enviar").click();
      else {
        await page.getByRole("button", { name: `Abrir rascunho de ${cliente}` }).click();
        await page.getByTestId("campo-folha-enviar").click();
      }
      await expect(titulo("Pedido enviado")).toBeFocused();
      // o cartão fica onde a pessoa está (no celular as duas listas são uma só, sem abas)
      if (!(await ehCelular(page))) await expect(page.getByRole("tab", { name: /Rascunhos/ })).toHaveAttribute("aria-selected", "true");
      if (toque) await verificaLayout(page, LAYOUT);
    });
  }

  test("«Deixar N» na ficha do produto desconta o que já está no pedido", async () => {
    await adicionarAoPedido(page, arroz);
    await abrirItensDoPedido(page);
    await digitarNoPedido(arroz, "5");
    await expect(ctaDoPasso(page)).toBeVisible();
    const abrirFicha = async (qtd: string) => {
      await page.goto("/campo");
      await page.getByRole("searchbox", { name: "Buscar produto" }).fill(arroz);
      await linhaCat(page, arroz).getByRole("button", { name: `Abrir ${arroz}` }).click();
      const ficha = page.getByRole("dialog", { name: arroz });
      await ficha.getByTestId("campo-qtd").click();
      await ficha.getByTestId("campo-qtd-campo").fill(qtd);
      await ficha.getByTestId("campo-qtd-campo").press("Enter");
      await expect(ficha.getByTestId("campo-folha-sem-estoque")).toContainText(`quantidade solicitada: ${qtd}`);
      return ficha;
    };
    // 6 cabem no estoque de 8, mas não junto com os 5 do pedido
    const junto = await abrirFicha("6");
    await expect(junto.getByTestId("campo-folha-sem-estoque")).toContainText("com 5 já no pedido");
    await expect(junto.getByTestId("campo-deixar")).toHaveText("Manter 3");
    const ficha = await abrirFicha("10");
    await expect(ficha.getByTestId("campo-deixar")).toHaveText("Manter 3");
    await ficha.getByTestId("campo-deixar").click();
    await ficha.getByTestId("campo-folha-adicionar").click();
    await abrirItensDoPedido(page);
    await expect(page.getByTestId("campo-linha").getByTestId("campo-qtd")).toHaveText("8");

    // o pedido já tem todo o saldo: não há o que deixar
    await expect((await abrirFicha("10")).getByTestId("campo-deixar")).toHaveCount(0);
  });

  test("«1.000» digitado é mil, «2.5» continua 2,5 e seis dígitos cabem na linha", async () => {
    await adicionarAoPedido(page, cafe);
    await expect(page.getByTestId("campo-resumo")).toBeVisible(); // a busca já trocou os grupos pelo resultado
    const grupo = linhaCat(page, cafe).getByRole("group", { name: `Quantidade de ${cafe}` });
    const numero = grupo.getByTestId("campo-qtd");
    const digitar = async (texto: string) => {
      await numero.click();
      await page.keyboard.type(texto); // tecla a tecla: o ponto passa por «1.», «1.0», «1.00»
      await page.keyboard.press("Enter");
    };
    await digitar("1.000");
    await expect(numero).toHaveText("1.000");
    await expect(totalDoPedido(page)).toHaveText(/R\$\s*10\.000,00/);
    await digitar("2.5");
    await expect(numero).toHaveText("2,5");
    await expect(totalDoPedido(page)).toHaveText(/R\$\s*25,00/);
    await digitar("1.0000"); // um zero a mais depois de «1.000» é dez mil, nunca um
    await expect(numero).toHaveText("10.000");
    await digitar("100000");
    await expect(numero).toHaveText("100.000");
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("a cópia vai para o celular do cliente, no cartão e na lista", async () => {
    await montarPedido(page, cliente, cafe);
    await enviarDaRevisao(page);
    const compartilhar = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    for (const botao of ["campo-card-copia", "campo-copia-cliente"]) {
      await page.getByTestId(botao).click();
      await expect(compartilhar.getByRole("link", { name: "WhatsApp" })).toHaveAttribute("href", /wa\.me\/5575988880004\?/);
      await page.keyboard.press("Escape");
      if (await compartilhar.isVisible()) await compartilhar.getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(compartilhar).toHaveCount(0);
    }
  });
});
