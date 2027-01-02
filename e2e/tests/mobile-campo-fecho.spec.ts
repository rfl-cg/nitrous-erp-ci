import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { abrirQuadroSemLocalizacao, deixarGuardado, desenharAssinatura } from "./helpers/assinatura-quadro";
import { fotografar } from "./helpers/capturas";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMAS, aplicarTema, verificaLayout } from "./helpers/layout";
import { abrirItensDoPedido, adicionarAoPedido, assinarDaRevisao, cartaoRascunho, enviarDaRevisao, folhaCliente, linhaCat, montarPedido, noCelular, rodapeDoPedido, totalDoPedido } from "./helpers/pedido-passos";
import { ehCelular } from "./helpers/navegacao";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { hoje } from "./datas";

// O fecho da venda no Modo vendedor: a folha «Pedido assinado» (VU-04), o cartão «Pedido enviado» com a próxima parada (VU-12) e a
// quantidade digitada com «Deixar N» no aviso de estoque (VU-17). Nenhuma mensagem sai: «Mandar cópia» só abre o compartilhar.

const DIA = hoje(); // data-real: a rota é a do dia do servidor
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .sheet .btn, .cp-fecho .btn, .cp-stp button, .cp-deixar" };
const BASE = { lat: -12.9714, lng: -38.5014 };

const cafe = `Café FECHO ${run}`;
const arroz = `Arroz FECHO ${run}`;
const suco = `Suco FECHO ${run}`;
const nomes = ["Agora", "Guardado", "Depois", "Toque", "Recusa", "Fechou", "Sinal", "Ultima", "SemRota", "SemFone", "SemCopia", "Direto"].map((n) => `${n} FECHO ${run}`);
const [cAgora, cGuardado, cDepois, cToque, cRecusa, cFechou, cSinal, cUltima, cSemRota, cSemFone, cSemCopia, cDireto] = nomes as [string, string, string, string, string, string, string, string, string, string, string, string];

type Parada = { cliente_id: string };

test.describe.serial("Modo vendedor: fecho da venda (VU-04, VU-12, VU-17)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let H: Record<string, string> = {};
  let emailAdmin = "";
  const ids: Record<string, string> = {};

  const orcamentos = async (cliente: string) =>
    ((await (await page.request.get(`/v1/orcamentos?cliente_id=${ids[cliente]}&per_page=50`, { headers: H })).json()) as { items: unknown[] }).items.length;

  const folha = () => page.getByTestId("campo-assinado-folha");
  const cartao = () => page.getByTestId("campo-card-envio");

  const assinar = async (cliente: string) => {
    await montarPedido(page, cliente, cafe);
    await assinarDaRevisao(page);
    await abrirQuadroSemLocalizacao(page);
    await desenharAssinatura(page, toque);
    await page.getByTestId("assinatura-confirmar").click();
    await expect(folha()).toBeVisible();
  };

  /** Muda as paradas de hoje que o aparelho baixa (rota vazia, só o cliente atual). */
  const rotaDeHoje = (muda: (p: Parada[]) => Parada[]) =>
    page.route("**/v1/campo/rota?*", async (r) => {
      const resposta = await r.fetch();
      const json = (await resposta.json()) as { dias: { paradas: Parada[] }[] };
      await r.fulfill({ response: resposta, json: { ...json, dias: json.dias.map((d) => ({ ...d, paradas: muda(d.paradas) })) } });
    });

  /** Capturas para conferência (só com E2E_CV_FOTOS): as quatro larguras da prévia, claro e escuro. */
  const foto = async (nome: string) => {
    if (!process.env.E2E_CV_FOTOS) return;
    const antes = page.viewportSize()!;
    for (const [largura, altura] of [[390, 844], [360, 780], [820, 1180], [1180, 820]] as const) {
      await page.setViewportSize({ width: largura, height: altura });
      for (const tema of TEMAS) {
        await aplicarTema(page, tema);
        await fotografar(page, `${nome}-${largura}-${tema === "light" ? "claro" : "escuro"}`, test.info());
      }
    }
    await aplicarTema(page, "light");
    await page.setViewportSize(antes);
  };

  test.beforeAll(async ({ browser }, info) => {
    toque = perfil(info).toque;
    const emails = emailsUnicos("fecho", info);
    emailAdmin = emails("admin");
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Fecho ${run} ${info.project.name}`, emailAdmin, { nome: "Admin Fecho" });
    const { cabecalho, post } = await apiLogada(page.request, emailAdmin);
    H = cabecalho;
    const loja = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id as string;
    const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: H })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const produto = async (nome: string, valor: string, saldo: string) =>
      (await post("/produtos", { nome, precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: saldo }] })).id as string;
    await produto(cafe, "10.00", "500");
    await produto(arroz, "3.00", "8");
    const idSuco = await produto(suco, "22.00", "500");
    await post("/promocoes", { nome: "Leve3", tipo: "leve_n_pague_m", escopo: "item", leve_n: 3, pague_m: 2, prioridade: 1, alvos: [{ item_id: idSuco }] });

    const permissoes = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar"];
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor do fecho", permissoes })).id as string;
    const vendedor = (await post("/funcionarios", { nome: "Vera Vendedora", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    for (const [i, nome] of nomes.entries()) {
      const c = { tipo_pessoa: "PF", nome, vendedor_id: vendedor, ...(nome === cSemFone ? {} : { telefone: "(75) 99999-0003" }), enderecos: [{ principal: true, logradouro: `Rua Fecho ${i + 1}`, numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }] };
      ids[nome] = (await post("/clientes", c)).id as string;
      const ancora = await page.request.put(`/v1/rotas-visita/ancoras/${ids[nome]}`, { headers: H, data: { lat: BASE.lat + i / 1000, lng: BASE.lng } });
      expect(ancora.ok(), await ancora.text()).toBeTruthy();
    }
    await post("/rotas-visita", { vendedor_id: vendedor, data: DIA, paradas: [cAgora, cGuardado, cDepois].map((n) => ({ cliente_id: ids[n] })) });

    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("assinou: a folha oferece enviar, sem mandar nada sozinha; «Enviar agora» leva ao cartão com a próxima parada", async () => {
    await assinar(cAgora);
    await expect(page.getByRole("dialog", { name: "Pedido assinado" })).toContainText(cAgora);
    await expect(folha()).toContainText("Envio ao sistema pendente.");
    expect(await orcamentos(cAgora)).toBe(0); // nada sai sem o toque
    if (toque) await verificaLayout(page, LAYOUT);
    await foto("12-assinou");
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(cartao()).toHaveAttribute("data-estado", "enviado");
    await expect(folha()).toHaveCount(0);
    await expect(cartao().getByRole("heading", { name: "Pedido enviado" })).toBeFocused();
    await expect(cartao()).toContainText(/Orçamento nº \d+/);
    if (!(await ehCelular(page))) await expect(page.getByRole("tab", { name: /No sistema/ })).toHaveAttribute("aria-selected", "true"); // CEL-06b: no celular não há abas
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cAgora })).toHaveCount(1); // a lista segue embaixo
    const proxima = page.getByTestId("campo-card-proxima");
    await expect(proxima).toContainText(`Próxima parada: ${cGuardado}`);
    await expect(proxima).toHaveAttribute("href", /-12\.\d+/);
    expect(await orcamentos(cAgora)).toBe(1);
    if (toque) await verificaLayout(page, LAYOUT);
    await foto("13-enviou");

    // a cópia só abre no toque; quem manda é a pessoa
    const compartilhar = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await expect(compartilhar).toHaveCount(0);
    await page.getByTestId("campo-card-copia").click();
    await expect(compartilhar.getByRole("textbox", { name: "Texto para compartilhar" })).toHaveValue(/orçamento nº \d+: http/);
    await expect(compartilhar.getByRole("link", { name: "WhatsApp" })).toHaveAttribute("href", /wa\.me\/5575999990003\?/);
    await page.keyboard.press("Escape");
    if (await compartilhar.isVisible()) await compartilhar.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(compartilhar).toHaveCount(0);

    await page.getByTestId("campo-card-novo").click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
  });

  test("«Deixar guardado» e «Novo pedido» mantêm o pedido assinado na lista, sem enviar", async () => {
    await assinar(cGuardado);
    await deixarGuardado(page);
    await expect(cartaoRascunho(page, cGuardado).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    await expect(cartao()).toHaveCount(0);

    await assinar(cDepois);
    await page.getByTestId("campo-assinado-novo").click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    // o pedido novo começa sem cliente: no celular, na primeira etapa
    if (noCelular(page)) await expect(page.getByText("Etapa 1 de 2 · Cliente")).toBeVisible();
    else await expect(page.getByTestId("campo-cliente-card")).not.toContainText(cDepois);
    await page.goto("/campo/rascunhos");
    await expect(cartaoRascunho(page, cDepois).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    expect(await orcamentos(cGuardado)).toBe(0);
    expect(await orcamentos(cDepois)).toBe(0);
  });

  test("dois toques em «Enviar agora» criam um pedido só", async () => {
    await assinar(cToque);
    await page.getByTestId("campo-assinado-enviar").dblclick();
    await expect(cartao()).toHaveAttribute("data-estado", "enviado");
    expect(await orcamentos(cToque)).toBe(1);
  });

  test("recusado pelo sistema: sem cartão, o pedido abre com o que conferir", async () => {
    await assinar(cRecusa);
    await page.route("**/v1/orcamentos", (r) =>
      r.request().method() === "POST" ? r.fulfill(respostaProblema(422, "Unprocessable Entity", { detail: "Produto fora de linha." })) : r.continue(),
    );
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(cartaoRascunho(page, cRecusa)).toHaveAttribute("data-estado", "precisa_revisao");
    await expect(page.getByRole("dialog").filter({ hasText: "Produto fora de linha." })).toBeVisible();
    await expect(folha()).toHaveCount(0);
    await expect(cartao()).toHaveCount(0);
    expect(await orcamentos(cRecusa)).toBe(0);
    await page.unroute("**/v1/orcamentos");
  });

  test("fechou o app com a folha aberta: a faixa «assinado e ainda não enviado» continua valendo", async () => {
    await assinar(cFechou);
    await page.reload();
    await expect(page.getByTestId("campo-aviso-assinados")).toContainText("ainda não enviado");
    await expect(folha()).toHaveCount(0);
    await expect(cartaoRascunho(page, cFechou).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    expect(await orcamentos(cFechou)).toBe(0);
  });

  test("sem sinal: «Colocar na fila» e o cartão diz que aguarda; o sinal volta e ele passa a «Pedido enviado»", async () => {
    await assinar(cSinal);
    await ctx.setOffline(true);
    const enviar = page.getByTestId("campo-assinado-enviar");
    await expect(enviar).toHaveText("Colocar na fila");
    await expect(folha()).toContainText("Sem conexão");
    await enviar.click();
    await expect(cartao()).toHaveAttribute("data-estado", "na_fila");
    await expect(cartao().getByRole("heading")).toHaveText("Aguardando envio");
    await expect(cartao()).not.toContainText("Pedido enviado");
    await expect(page.getByTestId("campo-card-copia")).toHaveCount(0);
    await expect(cartaoRascunho(page, cSinal).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    if (toque) await verificaLayout(page, LAYOUT);
    await ctx.setOffline(false);
    await expect(cartao()).toHaveAttribute("data-estado", "enviado", { timeout: 30_000 });
    expect(await orcamentos(cSinal)).toBe(1);
    await page.getByTestId("campo-sincronia-fechar").click(); // o resumo da sincronia cobre a tela
    await expect(cartao().getByRole("heading")).toHaveText("Pedido enviado");
  });

  test("última parada e dia sem rota: o cartão diz que acabou, ou não fala de rota", async () => {
    await rotaDeHoje((p) => [{ ...p[0]!, cliente_id: ids[cUltima]! }]); // a rota só com o cliente atual
    await assinar(cUltima);
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(page.getByTestId("campo-card-fim-rota")).toHaveText("Não há mais paradas na rota de hoje.");
    await expect(page.getByTestId("campo-card-proxima")).toHaveCount(0);
    await page.unrouteAll({ behavior: "wait" });

    await rotaDeHoje(() => []);
    await assinar(cSemRota);
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(cartao()).toHaveAttribute("data-estado", "enviado");
    await expect(page.getByTestId("campo-card-proxima")).toHaveCount(0);
    await expect(page.getByTestId("campo-card-fim-rota")).toHaveCount(0);
    await expect(page.getByTestId("campo-card-novo")).toBeVisible();
    await page.unrouteAll({ behavior: "wait" });
  });

  test("cliente sem telefone: o compartilhar abre o WhatsApp sem número", async () => {
    await assinar(cSemFone);
    await page.getByTestId("campo-assinado-enviar").click();
    await page.getByTestId("campo-card-copia").click();
    const compartilhar = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await expect(compartilhar.getByRole("link", { name: "WhatsApp" })).toHaveAttribute("href", /wa\.me\/\?text=/);
    await page.keyboard.press("Escape");
  });

  test("enviar pela revisão também mostra o cartão; sem permissão de ver orçamentos não há «Mandar cópia»", async () => {
    await montarPedido(page, cDireto, cafe);
    await enviarDaRevisao(page);
    await expect(cartao()).toHaveAttribute("data-estado", "enviado");
    await expect(page.getByTestId("campo-card-copia")).toBeVisible();

    await page.route("**/v1/auth/me", async (r) => {
      const resposta = await r.fetch();
      const eu = (await resposta.json()) as { permissoes: string[] };
      await r.fulfill({ response: resposta, json: { ...eu, permissoes: eu.permissoes.filter((p) => p !== "vendas.orcamentos.ver") } });
    });
    await assinar(cSemCopia);
    await page.getByTestId("campo-assinado-enviar").click();
    await expect(cartao()).toHaveAttribute("data-estado", "enviado");
    await expect(page.getByTestId("campo-card-novo")).toBeVisible();
    await expect(page.getByTestId("campo-card-copia")).toHaveCount(0);
    await page.unrouteAll({ behavior: "wait" });
  });

  test("a quantidade se digita: vírgula, vazio e zero, Enter e saída do campo, com barra e total refeitos", async () => {
    await adicionarAoPedido(page, cafe);
    await expect(page.getByTestId("campo-resumo")).toBeVisible(); // a busca já trocou os grupos pelo resultado (senão a linha é refeita no meio)
    const grupo = linhaCat(page, cafe).getByRole("group", { name: `Quantidade de ${cafe}` }); // a linha do catálogo, não a do painel (tablet largo)
    const numero = grupo.getByTestId("campo-qtd");
    const campo = grupo.getByTestId("campo-qtd-campo");
    await numero.click();
    await expect(campo).toBeFocused();
    await expect(campo).toHaveAttribute("inputmode", /numeric|decimal/);
    await expect(campo).toHaveValue("1"); // o número vem selecionado: digitar substitui
    await page.keyboard.type("20");
    await page.keyboard.press("Enter");
    await expect(numero).toBeFocused();
    await expect(numero).toHaveText("20");
    // o rodapé do celular conta os itens (linhas); a quantidade fica na linha do produto
    if (noCelular(page)) await expect(rodapeDoPedido(page)).toContainText("1 item");
    else await expect(page.getByTestId("campo-barra-itens")).toContainText("20 un");
    await expect(totalDoPedido(page)).toHaveText(/R\$\s*200,00/);

    for (const vazio of ["", "0"]) {
      await numero.click();
      await campo.fill("");
      if (vazio) await campo.fill(vazio);
      await campo.blur();
      await expect(numero).toHaveText("20"); // não vira zero nem some do pedido
    }
    await grupo.getByRole("button", { name: `Mais ${cafe}` }).click();
    await expect(numero).toHaveText("21");

    await numero.click();
    await campo.fill("2.5"); // o ponto vale como vírgula
    await campo.blur();
    await expect(numero).toHaveText("2,5");
    if (!noCelular(page)) await expect(page.getByTestId("campo-barra-itens")).toContainText("2,5 un");
    await expect(totalDoPedido(page)).toHaveText(/R\$\s*25,00/);
    if (toque) await verificaLayout(page, LAYOUT);

    // no pedido é o mesmo campo, e a regra por quantidade («leve 3, pague 2») vale igual ao «+»
    await adicionarAoPedido(page, suco);
    await abrirItensDoPedido(page);
    const linha = page.getByTestId("campo-linha").filter({ hasText: suco });
    await linha.getByTestId("campo-qtd").click();
    await linha.getByTestId("campo-qtd-campo").fill("6");
    await linha.getByTestId("campo-qtd-campo").press("Enter");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*113,00/); // 2,5 × 10 + 4 × 22
  });

  test("«Deixar 8»: o aviso de estoque acerta a quantidade no pedido e na ficha do produto", async () => {
    await adicionarAoPedido(page, arroz);
    await abrirItensDoPedido(page);
    const linha = page.getByTestId("campo-linha").filter({ hasText: arroz });
    await linha.getByTestId("campo-qtd").click();
    await linha.getByTestId("campo-qtd-campo").fill("20");
    await linha.getByTestId("campo-qtd-campo").press("Enter");
    await expect(linha.getByTestId("campo-linha-estoque")).toContainText("Quantidade solicitada: 20; em estoque: 8");
    if (toque) await verificaLayout(page, LAYOUT);
    await foto("14-quantidade");
    await linha.getByRole("button", { name: `Manter 8 de ${arroz}` }).click();
    await expect(linha.getByTestId("campo-qtd")).toHaveText("8");
    await expect(linha.getByTestId("campo-linha-estoque")).toHaveCount(0);
    await expect(linha.getByTestId("campo-deixar")).toHaveCount(0);

    // na ficha, o que o pedido já tem ocupa o saldo: com 5 no pedido sobram 3
    await linha.getByTestId("campo-qtd").click();
    await linha.getByTestId("campo-qtd-campo").fill("5");
    await linha.getByTestId("campo-qtd-campo").press("Enter");
    await expect(linha.getByTestId("campo-qtd")).toHaveText("5");
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(arroz);
    await linhaCat(page, arroz).getByRole("button", { name: `Abrir ${arroz}` }).click();
    const ficha = page.getByRole("dialog", { name: arroz }); // o contador fica no rodapé da folha
    await ficha.getByTestId("campo-qtd").click();
    await ficha.getByTestId("campo-qtd-campo").fill("30");
    await ficha.getByTestId("campo-qtd-campo").press("Enter");
    await expect(ficha.getByTestId("campo-folha-sem-estoque")).toContainText("quantidade solicitada: 30");
    if (toque) await verificaLayout(page, LAYOUT);
    await ficha.getByTestId("campo-deixar").click();
    await expect(ficha.getByTestId("campo-qtd")).toHaveText("3");
    await expect(ficha.getByTestId("campo-folha-sem-estoque")).toHaveCount(0);
  });
});
