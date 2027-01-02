import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { caixaBusca, campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { definirQtdEstoque, escolherDestinoTransferencia, salvarAjuste, salvarTransferencia } from "./helpers/estoque-celular";
import { entrar } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { aVista, escolherDaLista, expectEscolhida, expectValor, opcoesAVista, valorDe } from "./helpers/listas";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { pedirNoTopo } from "./helpers/troca-loja";
import { buscaDaLista } from "./helpers/cadastro";

// SUGESTOES-63 · sugestões nas listas, na busca global (Ctrl K) e nos campos de cliente e produto, escolhidos recentemente,
// lista longa com busca e microfone. Roda no computador e nos cinco perfis de toque.

/** Empresa com três clientes e um produto, já logada na tela. */
async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const c = await empresaPorApi(request, { prefixo, empresa: "Loja das Sugestões", nome: "Dona das Sugestões" }, info);
  const [loja] = await c.get("/lojas");
  const [unidade] = await c.get("/unidades");
  const produto = await c.post("/produtos", { nome: "Furadeira de Bancada", unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, minimo: "0", maximo: "100", atual: "5" }] });
  const clientes: { id: string; nome: string }[] = [];
  for (const nome of ["Mercado Aurora", "Mercado Boreal", "Padaria Central"]) clientes.push(await c.post("/clientes", { tipo_pessoa: "PF", nome }));
  await entrar(page, c.email, { aguardarSaida: true });
  return { ...c, produto, clientes };
}

/**
 * Reconhecimento de fala de mentira: entrega `window.__fala` ou falha com `window.__falaErro`. Com `existe` falso, o navegador
 * fica sem reconhecimento e sem gravação (a pilha da CI tem a transcrição do servidor ligada).
 */
async function falsaVoz(page: Page, existe = true) {
  await page.addInitScript((tem) => {
    const w = window as unknown as Record<string, unknown>;
    class Falso {
      onresult: ((e: unknown) => void) | null = null;
      onerror: ((e: unknown) => void) | null = null;
      onend: (() => void) | null = null;
      start() {
        setTimeout(() => {
          if (w.__falaErro) this.onerror?.({ error: w.__falaErro });
          else this.onresult?.({ resultIndex: 0, results: [Object.assign([{ transcript: String(w.__fala ?? "") }], { isFinal: true })] });
          this.onend?.();
        }, 400);
      }
      stop() { this.onend?.(); }
      abort() {}
    }
    Object.defineProperty(window, "SpeechRecognition", { value: tem ? Falso : undefined, configurable: true });
    Object.defineProperty(window, "webkitSpeechRecognition", { value: tem ? Falso : undefined, configurable: true });
    if (!tem) {
      delete w.SpeechRecognition;
      delete w.webkitSpeechRecognition;
      delete (Window.prototype as unknown as Record<string, unknown>).webkitSpeechRecognition;
      Object.defineProperty(window, "MediaRecorder", { value: undefined, configurable: true });
    }
  }, existe);
}

const falar = (page: Page, texto: string, erro = "") => page.evaluate(([t, e]) => Object.assign(window, { __fala: t, __falaErro: e }), [texto, erro]);

test("na lista, as sugestões destacam o digitado, o Enter sem escolher só filtra, o Tab não aceita e o clique abre", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "sug.lista");
  await page.goto("/cadastros/clientes");
  const busca = buscaDaLista(page);
  if (celular) {
    // CEL-04: no celular a busca filtra a própria lista de agenda, sem caixa de sugestões
    const linhas = page.getByTestId("lista-celular").getByRole("link", { name: /Mercado|Padaria/ });
    await busca.fill("Mercado");
    await expect(linhas).toHaveCount(2);
    await expect(page.getByText("Padaria Central")).toHaveCount(0);
    await busca.press("Enter");
    await expect(busca).toHaveValue("Mercado");
    await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    await busca.fill("Mercadu Aurora");
    await expect(page.getByRole("status").filter({ hasText: "Resultados semelhantes a “Mercadu Aurora”" })).toBeVisible();
    await expect(linhas.first()).toContainText("Mercado Aurora");
    await busca.fill("Boreal");
    // pelo texto, e não pela quantidade: a busca anterior também deixava uma linha só
    await expect(linhas).toHaveText([/Mercado Boreal/]);
    await semRolagemLateral(page, { repetir: true });
    await linhas.tap();
    await expect(page.getByRole("heading", { name: "Mercado Boreal", level: 1 })).toBeVisible();
    return;
  }
  const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
  // o resumo do cliente: gaveta lateral no computador, folha no toque
  const resumo = page.getByLabel("Resumo do cliente");
  const fichaAberta = resumo.getByRole("heading", { name: /Mercado/ });

  await busca.fill("Mercado");
  await expect(lista.getByRole("option")).toHaveCount(2);
  await expect(lista.getByRole("option").first().locator("mark")).toHaveText("Mercado");
  await expect(lista.locator('[aria-selected="true"]'), "nada vem destacado").toHaveCount(0);
  await opcoesAVista(lista, "lista de clientes");
  if (toque) conferirAlturaDeToque((await lista.getByRole("option").first().boundingBox())!.height, "opção da busca");
  await semRolagemLateral(page, { repetir: true });

  await busca.press("Enter");
  await expect(lista).toBeHidden();
  await expect(busca).toHaveValue("Mercado");
  await expect(page.getByText("Padaria Central")).toHaveCount(0);
  await expect(fichaAberta).toHaveCount(0);

  await busca.fill("Mercado B");
  await expect(lista.getByRole("option")).toHaveCount(1);
  await busca.press("ArrowDown");
  await busca.press("Tab");
  await expect(busca).toHaveValue("Mercado B");
  await expect(lista).toBeHidden();
  await expect(fichaAberta).toHaveCount(0);

  // erro de digitação: o título avisa que são semelhantes
  await busca.fill("Mercadu Aurora");
  await expect(page.getByRole("listbox", { name: "Resultados semelhantes a “Mercadu Aurora”" }).getByRole("option").first()).toContainText("Mercado Aurora");

  await busca.fill("Boreal");
  const opcao = lista.getByRole("option", { name: /Mercado Boreal/ });
  if (toque) await opcao.tap(); else await opcao.click();
  await expect(resumo.getByRole("heading", { name: "Mercado Boreal" })).toBeVisible();
});

test("a busca global traz cadastros e produtos num só lugar e avisa o grupo que não respondeu", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.global");
  await page.goto("/");
  const abrir = page.getByTestId("busca-global");
  await abrir.click();
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  const campo = paleta.getByLabel("Busca global");
  // no celular a busca é a tela inteira do desenho do CEL-01, com o texto dele
  await expect(campo).toHaveAttribute("placeholder", celular ? "Tela, cliente, produto ou nota" : "Buscar cliente, produto ou ação");

  await campo.fill("furadeira");
  const produto = paleta.locator(".cmdk-list .it").filter({ hasText: "Furadeira de Bancada" }).first();
  await expect(produto).toBeVisible();
  await expect(paleta.locator(".cmdk-list .g").filter({ hasText: /^Produtos$/ })).toBeVisible();
  await expect(produto.locator(".cp-foto"), "produto sempre com foto").toBeVisible();
  await expect(produto.locator("dt")).toHaveText("Preço");
  expect(await aVista(produto), "resultado à vista").toBe(true);
  await semRolagemLateral(page, { repetir: true });

  await campo.fill("Boreal");
  const cliente = paleta.locator(".cmdk-list .it").filter({ hasText: "Mercado Boreal", hasNotText: "Pedir ao Assistente" }).first();
  await expect(cliente.locator("mark")).toHaveText("Boreal");
  if (toque) await cliente.tap(); else await cliente.click();
  await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${e.clientes[1].id}`));
  // CEL-04: a ficha do celular é uma tarefa, sem o cabeçalho com a busca global; ela está no Início
  if (celular) await page.goto("/");

  await page.route("**/v1/busca-global*", (rota) => rota.fulfill({ json: { q: "zzz", grupos: [], incompletos: ["produtos", "vendas"] } }));
  await abrir.click();
  await campo.fill("zzz");
  await expect(paleta.getByRole("status").filter({ hasText: "Consulta incompleta, sem resposta de: Produtos, Vendas. Repita a busca." })).toBeVisible();
  await expect(paleta.getByText(/Nada encontrado/)).toHaveCount(0);
});

test("o campo de cliente lembra os escolhidos e o de produto aceita a voz", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await falsaVoz(page);
  const e = await preparar(page, request, info, "sug.campos");
  const abrirEspera = async () => {
    if (celular) {
      await page.getByRole("button", { name: "Mais ações", exact: true }).click();
      await page.getByRole("button", { name: "Avisar na chegada do produto", exact: true }).click();
    } else {
      await page.getByTestId("ficha-espera").click();
    }
  };

  await page.goto(`/itens/produtos/${e.produto.id}`);
  await abrirEspera();
  const janela = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  await campoBusca(page, toque, "Cliente", janela).click();
  await caixaBusca(page, toque, "Cliente", janela).fill("Aurora");
  await page.getByRole("option", { name: /Mercado Aurora/ }).click();
  await expect(janela.getByTestId("espera-cliente")).toHaveValue("Mercado Aurora");

  await page.reload();
  await abrirEspera();
  await campoBusca(page, toque, "Cliente", janela).click();
  if (toque) await expect(page.getByRole("dialog", { name: "Cliente", exact: true }).getByText("Clientes selecionados recentemente")).toBeVisible();
  const recente = toque
    ? page.getByRole("dialog", { name: "Cliente", exact: true }).getByRole("option", { name: "Mercado Aurora" })
    : page.getByRole("listbox", { name: "Clientes selecionados recentemente" }).getByRole("option", { name: "Mercado Aurora" });
  await expect(recente).toBeVisible();
  await recente.click();
  await expect(janela.getByTestId("espera-cliente")).toHaveValue("Mercado Aurora");

  const rotulo = "Buscar produto por nome, código ou leitor";
  await page.goto("/estoque/ajustes/novo");
  await campoBusca(page, toque, rotulo).click();
  await falar(page, "furadeira");
  // o microfone da folha (toque) ou do próprio campo (computador)
  const onde = toque ? page.getByRole("dialog", { name: rotulo, exact: true }) : page.locator(".sel-busca").filter({ has: page.getByRole("textbox", { name: rotulo }) });
  const microfone = onde.getByRole("button", { name: "Buscar por voz" });
  if (toque) conferirAlturaDeToque((await microfone.boundingBox())!.height, "microfone");
  await microfone.click();
  await expect(onde.locator(".mic-aviso").filter({ hasText: "Ouvindo…" })).toBeVisible();
  await expect(caixaBusca(page, toque, rotulo)).toHaveValue("furadeira");
  const opcao = page.getByRole("option", { name: /Furadeira de Bancada/ });
  await expect(opcao.locator(".lp-cel, .cp-foto").first(), "produto sempre com foto").toBeVisible();
  await opcao.click();
  const itensAjuste = celular ? page.getByRole("list", { name: "Itens do ajuste" }) : page.locator(".itab");
  await expect(itensAjuste.getByText("Furadeira de Bancada").first()).toBeVisible();
});

test("o plano de contas, com mais de dez opções, é um campo de busca que envia o mesmo valor", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  const e = await preparar(page, request, info, "sug.plano");
  const aluguel = await planoDeContas(e, "despesa");
  await e.post("/lojas", { nome: "Filial das Sugestões" });
  await page.goto("/financeiro/contas-a-pagar/novo");
  const plano = page.getByTestId("lanc-plano");
  await expect(plano).toHaveAttribute("role", "combobox");

  await plano.click();
  const onde = toque ? page.getByRole("dialog").filter({ has: page.getByPlaceholder("Buscar opção") }) : page;
  const digitar = toque ? onde.getByPlaceholder("Buscar opção") : plano;
  if (toque) await expect(digitar, "o teclado não abre sozinho").not.toBeFocused();
  await digitar.fill("alug");
  const opcao = onde.getByRole("option", { name: "1.1.1 - Aluguel", exact: true });
  await expect(opcao).toBeVisible();
  expect(await aVista(opcao), "opção à vista").toBe(true);
  if (toque) await opcao.tap(); else await digitar.press("Enter");
  await expectValor(plano, aluguel);
  await expectEscolhida(plano, "Aluguel");

  // só a escolha na lista já é formulário preenchido: trocar de loja pergunta antes, como no `<select>`
  await pedirNoTopo(page, "Filial das Sugestões");
  const pergunta = page.getByTestId("escolha-loja");
  await pergunta.getByRole("button", { name: /^Continuar na / }).click();
  await expect(pergunta).toHaveCount(0);
  await expectValor(plano, aluguel);

  if (!toque) {
    // o Tab não troca o que está escolhido
    await plano.fill("intern");
    await plano.press("Tab");
    await expect(plano).toHaveValue("1.1.1 - Aluguel");
  }
  await escolherDaLista(plano, { label: "1.1.2 - Assessorias e associações" });
  expect(await valorDe(plano)).not.toBe(aluguel);
  await semRolagemLateral(page, { repetir: true });
});

test("o microfone preenche a busca, explica cada falha e não aparece sem reconhecimento de fala", async ({ page, request, context }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await falsaVoz(page);
  await preparar(page, request, info, "sug.voz");
  await page.goto("/cadastros/clientes");
  const { celular } = perfil(info);
  const busca = buscaDaLista(page);
  const caixa = page.locator(".filter-input.com-mic, .cel-busca");
  const microfone = caixa.getByRole("button", { name: "Buscar por voz" });
  const aviso = caixa.locator(".mic-aviso");

  await falar(page, "Boreal.");
  await microfone.click();
  await expect(aviso).toHaveText("Ouvindo…");
  await expect(busca).toHaveValue("Boreal");
  // no celular a busca filtra a própria lista
  const achados = celular ? page.getByTestId("lista-celular").getByRole("link", { name: /Mercado|Padaria/ }) : page.getByRole("listbox", { name: "Sugestões: Buscar" }).getByRole("option");
  await expect(achados).toHaveCount(1);
  await busca.fill("");

  await falar(page, "", "not-allowed");
  await microfone.click();
  await expect(aviso).toHaveText("Microfone sem permissão. Libere o acesso nas configurações do navegador.");
  await falar(page, "", "no-speech");
  await microfone.click();
  await expect(aviso).toHaveText("Nenhuma fala reconhecida. Toque no microfone e tente novamente.");

  await context.setOffline(true);
  await microfone.click();
  await expect(aviso).toHaveText("Sem conexão. A busca por voz volta após a reconexão.");
  await context.setOffline(false);

  const semVoz = await context.newPage();
  await falsaVoz(semVoz, false);
  await semVoz.goto("/cadastros/clientes");
  await expect(buscaDaLista(semVoz)).toBeVisible();
  await expect(semVoz.getByRole("button", { name: "Buscar por voz" })).toHaveCount(0);
  await semVoz.close();
});

// Correções da revisão: cada teste abaixo falha sem a correção que cobre.

const ROTULO_PRODUTO = "Buscar produto por nome, código ou leitor";

/** Os nomes guardados no aparelho nas listas de escolhidos cujo tipo começa por `tipo`. */
const guardados = (page: Page, tipo: string) =>
  page.evaluate((t) => Object.entries(localStorage).filter(([k]) => k.startsWith(`nitrous:recentes:${t}`)).flatMap(([, v]) => (JSON.parse(v as string) as { nome: string }[]).map((r) => r.nome)), tipo);

test("a caixa lida pelo leitor não é lembrada, a variação escolhida volta e o produto excluído ou inativo some", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.recentes.item");
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  const base = { unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0" };
  const estoque = [{ loja_id: loja.id, atual: "0" }];
  const EAN = "7891000100103";
  await e.post(`/produtos/${e.produto.id}/embalagens`, { nome: "Caixa com 12", sigla: "CX12", fator: "12", codigo_barras: EAN, uso: "ambos" });
  await e.post("/produtos", { ...base, nome: "Amaciante Lume", possui_variacoes: true, variacoes: [{ variacao: "Lavanda", estoque }], lojas: estoque });
  const serra = await e.post("/produtos", { ...base, nome: "Serra Circular", lojas: estoque });
  const lixadeira = await e.post("/produtos", { ...base, nome: "Lixadeira Orbital", lojas: estoque });

  const abrirCampo = async () => {
    await page.goto("/estoque/ajustes/novo");
    await campoBusca(page, toque, ROTULO_PRODUTO).click();
  };
  const escolher = async (texto: string, nome: RegExp) => {
    await abrirCampo();
    await caixaBusca(page, toque, ROTULO_PRODUTO).fill(texto);
    await page.getByRole("option", { name: nome }).click();
    await expect.poll(() => guardados(page, "item-")).toContainEqual(expect.stringMatching(nome));
  };

  await abrirCampo();
  await caixaBusca(page, toque, ROTULO_PRODUTO).fill(EAN);
  await caixaBusca(page, toque, ROTULO_PRODUTO).press("Enter");
  const itensAjuste = celular ? page.getByRole("list", { name: "Itens do ajuste" }) : page.locator(".itab");
  await expect(itensAjuste.getByText("Furadeira de Bancada").first()).toBeVisible();
  expect(await guardados(page, "item-"), "a caixa não vira escolhido").toEqual([]);

  await escolher("Lavanda", /Lavanda/);
  await escolher("Serra", /Serra Circular/);
  await escolher("Lixadeira", /Lixadeira Orbital/);
  await e.chamar("DELETE", `/produtos/${serra.id}`);
  await e.post("/produtos/acoes-em-massa", { acao: "inativar", ids: [lixadeira.id] });
  // a confirmação é uma consulta só, pela busca do próprio campo: abrir o campo não abre a ficha de nenhum produto
  const confirmacoes: string[] = [];
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (u.searchParams.has("ids")) confirmacoes.push(u.pathname);
  });
  const fichas: string[] = [];
  page.on("request", (r) => {
    const { pathname } = new URL(r.url());
    if (/^\/v1\/produtos\/[0-9a-f-]{36}$/.test(pathname)) fichas.push(pathname);
  });
  await abrirCampo();
  // a variação não vem na lista de produtos: a busca do campo a confirma pelo id
  await expect(page.getByRole("option", { name: /Lavanda/ })).toBeVisible();
  await expect(page.getByRole("option", { name: /Serra Circular|Lixadeira/ })).toHaveCount(0);
  await expect.poll(() => guardados(page, "item-")).toEqual([expect.stringContaining("Lavanda")]);
  expect(fichas).toEqual([]);
  expect(confirmacoes).toEqual(["/v1/itens/sugestoes"]);
});

test("escolhidos de cliente: o nome antigo nunca aparece, e sem o servidor nada aparece nem se apaga", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.recentes.cliente");
  const [aurora, boreal, padaria] = e.clientes as { id: string; nome: string; codigo: number }[];
  const janela = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  const abrirCampo = async () => {
    await page.goto(`/itens/produtos/${e.produto.id}`);
    if (celular) {
      await page.getByRole("button", { name: "Mais ações", exact: true }).click();
      await page.getByRole("button", { name: "Avisar na chegada do produto", exact: true }).click();
    } else {
      await page.getByTestId("ficha-espera").click();
    }
    await campoBusca(page, toque, "Cliente", janela).click();
  };
  await abrirCampo();
  await caixaBusca(page, toque, "Cliente", janela).fill("Aurora");
  await page.getByRole("option", { name: /Mercado Aurora/ }).click();
  // os três ficam guardados com o nome de quando foram escolhidos
  await page.evaluate((lista) => {
    const chave = Object.keys(localStorage).find((k) => k.startsWith("nitrous:recentes:cliente:"))!;
    localStorage.setItem(chave, JSON.stringify(lista));
  }, [aurora, boreal, padaria].map(({ id, nome }) => ({ id, nome })));
  await e.chamar("DELETE", `/clientes/${aurora.id}`);
  await e.post(`/clientes/${boreal.id}/privacidade/anonimizar`, { confirmacao: `ANONIMIZAR ${boreal.codigo}` });
  await e.put(`/clientes/${padaria.id}`, { tipo_pessoa: "PF", nome: "Padaria Nova Central" });

  // servidor fora: enquanto confirma e depois de falhar, nenhum nome aparece e nada sai do aparelho
  const confirmacao = (u: URL) => u.pathname === "/v1/clientes" && u.searchParams.has("ids");
  let pedidos = 0;
  let soltar!: () => void;
  const segurando = new Promise<void>((r) => (soltar = r));
  await page.route(confirmacao, async (rota) => {
    pedidos++;
    await segurando;
    await rota.abort();
  });
  await abrirCampo();
  await expect.poll(() => pedidos).toBe(1); // uma consulta só para os três
  await expect(page.getByRole("option", { name: /Mercado|Padaria/ })).toHaveCount(0);
  soltar();
  await expect(page.getByRole("option", { name: /Mercado|Padaria/ })).toHaveCount(0);
  expect(await guardados(page, "cliente:")).toHaveLength(3);

  await page.unroute(confirmacao);
  // abrir o campo não abre o cadastro de ninguém: a leitura por id é a que entra no registro de acesso (LGPD)
  const fichas: string[] = [];
  page.on("request", (r) => {
    const { pathname } = new URL(r.url());
    if (/^\/v1\/clientes\/[0-9a-f-]{36}$/.test(pathname)) fichas.push(pathname);
  });
  await abrirCampo();
  await expect(page.getByRole("option", { name: "Padaria Nova Central" })).toBeVisible();
  await expect(page.getByRole("option")).toHaveCount(1);
  await expect.poll(() => guardados(page, "cliente:")).toHaveLength(1);
  expect(fichas).toEqual([]);
});

test("a variação entra no ajuste, na transferência e na compra, e o estoque movimenta nela", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.variacao");
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  const anexa = await e.post("/lojas", { nome: "Loja Anexa" });
  await e.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Lume" });
  const estoque = [{ loja_id: loja.id, atual: "8" }];
  const pai = await e.post("/produtos", { nome: "Amaciante Lume", unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", possui_variacoes: true, variacoes: [{ variacao: "Lavanda", estoque }], lojas: estoque });
  const nome = "Amaciante Lume - Lavanda";
  const saldo = async (deLoja: string) => {
    const linha = await e.get(`/produtos/${pai.variacoes[0].id}/para-operacao-estoque?operacao=ajuste`);
    return Number(linha.lojas.find((l: { loja_id: string }) => l.loja_id === deLoja)?.atual);
  };
  const cel = perfil(info).celular;
  const incluir = async (quantidade: string, usarStepper = false) => {
    await campoBusca(page, toque, ROTULO_PRODUTO).click();
    await caixaBusca(page, toque, ROTULO_PRODUTO).fill("Lavanda");
    await page.getByRole("option", { name: /Lavanda/ }).first().click();
    await definirQtdEstoque(page, usarStepper, nome, quantidade);
  };

  await page.goto("/estoque/ajustes/novo?tipo=entrada");
  await incluir("5", cel);
  await salvarAjuste(page, cel);
  await expect(page.getByText(/Ajuste.*salvo/)).toBeVisible();
  await expect.poll(() => saldo(loja.id)).toBe(13);

  await page.goto("/estoque/transferencias/nova");
  await escolherDestinoTransferencia(page, cel, "Loja Anexa");
  await incluir("3", cel);
  await salvarTransferencia(page, cel);
  await expect(page.getByText(/Transferência nº \d+ salva/)).toBeVisible();
  await expect.poll(() => saldo(anexa.id)).toBe(3);
  await expect.poll(() => saldo(loja.id)).toBe(10);

  await page.goto("/estoque/compras-produtos/nova");
  await escolherOpcaoToque(page, toque, "Fornecedor", "Fornecedor Lume");
  // CEL-10: no celular a nova compra é em etapas (Dados, Itens, Pagamento, Revisão)
  const continuar = page.getByRole("button", { name: "Continuar", exact: true });
  if (celular) await continuar.click();
  await incluir("2");
  if (celular) {
    await continuar.click();
    await continuar.click();
  }
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();
  await expect.poll(() => saldo(loja.id)).toBe(12);
});

test("na busca global os cadastros vêm no topo, e «vendas» + Enter abre a tela mesmo com um título «Venda nº 1»", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.ordem");
  // a descrição é a que o sistema gera ao faturar uma venda
  await e.post("/financeiro/contas-a-receber", {
    descricao: "Venda nº 1", competencia: "2026-01-10", vencimento: "2026-01-10", valor: "300,00",
    plano_conta_id: await planoDeContas(e, "receita"), forma_pagamento_id: await formaDePagamento(e, "boleto"), conta_bancaria_id: await contaBancaria(e),
  });
  await page.goto("/");
  await page.getByTestId("busca-global").click();
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  const campo = paleta.getByLabel("Busca global");
  const linhas = paleta.locator(".cmdk-list .it");

  await campo.fill("Boreal");
  await expect(linhas.first()).toContainText("Mercado Boreal");
  await campo.fill("vendas");
  await expect(linhas.filter({ hasText: "Venda nº 1" })).toBeVisible();
  await expect(linhas.first()).not.toContainText("Venda nº 1");
  await campo.press("Enter");
  await expect(page).toHaveURL(/\/vendas(\?|$)/);
});

test("lista longa: no computador o Esc sem resultado fecha só a lista; no toque a folha tem microfone", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await falsaVoz(page);
  await preparar(page, request, info, "sug.lista.longa");
  await page.goto("/financeiro/contas-a-pagar/novo");
  if (toque) {
    await page.getByTestId("lanc-plano").click();
    const folha = page.getByRole("dialog").filter({ has: page.getByPlaceholder("Buscar opção") });
    const microfone = folha.getByRole("button", { name: "Buscar por voz" });
    conferirAlturaDeToque((await microfone.boundingBox())!.height, "microfone da lista longa");
    await falar(page, "alug");
    await microfone.click();
    await expect(folha.getByPlaceholder("Buscar opção")).toHaveValue("alug");
    await expect(folha.getByRole("option", { name: "1.1.1 - Aluguel", exact: true })).toBeVisible();
    return;
  }
  await page.getByTestId("lanc-valor").fill("150,00");
  await page.getByTestId("ratear").click();
  const janela = page.getByRole("dialog", { name: "Ratear o lançamento" });
  const linha = janela.getByRole("combobox", { name: "Plano de contas da linha 1" });
  await linha.click();
  await linha.pressSequentially("zzzz");
  const nenhuma = janela.getByText("Nenhuma opção com esse texto.");
  await expect(nenhuma).toBeVisible();
  await linha.press("Escape");
  await expect(nenhuma).toBeHidden();
  await expect(janela).toBeVisible();
});

test("no toque a lista não cobre os filtros nem «Visões»; continuar digitando desfaz o destaque das setas", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.skip(celular, "CEL-04: no celular a lista de clientes não tem caixa de sugestões nem barra de filtros");
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "sug.barra");
  await page.goto("/cadastros/clientes");
  const busca = page.getByTestId("busca-lista");
  const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
  await busca.fill("Mercado");
  await expect(lista.getByRole("option")).toHaveCount(2);
  if (toque) {
    const barra = (await page.locator(".toolbar").filter({ has: busca }).boundingBox())!;
    await expect.poll(async () => {
      const l = (await lista.boundingBox())!;
      return l.y >= barra.y + barra.height - 1 || l.y + l.height <= barra.y + 1;
    }, { message: "a lista fica fora da barra de filtros" }).toBe(true);
    await page.getByTestId("visoes-botao").click();
    await expect(page.getByTestId("visao-nome")).toBeVisible();
    return;
  }
  await busca.press("ArrowDown");
  await busca.press("End");
  await busca.pressSequentially("x");
  await busca.press("Enter");
  await expect(page.getByLabel("Resumo do cliente").getByRole("heading", { name: /Mercado/ })).toHaveCount(0);
});

test("no toque, sem página para rolar abaixo, a lista abre acima da barra de filtros inteira", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.skip(!toque, "no computador a lista se prende ao campo, não à barra");
  test.skip(celular, "CEL-04: no celular a lista de clientes não tem caixa de sugestões nem barra de filtros");
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "sug.acima");
  await page.goto("/cadastros/clientes");
  const busca = page.getByTestId("busca-lista");
  await expect(busca).toBeVisible();
  // a barra vira o último conteúdo de uma página longa: já rolada até o fim, não há o que rolar para a lista caber embaixo
  await page.addStyleTag({ content: ".toolbar { margin-top: 100vh !important; } .toolbar ~ * { display: none !important; }" });
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await busca.fill("Mercado");
  const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
  await expect(lista.getByRole("option")).toHaveCount(2);
  await expect(lista).toHaveAttribute("data-lado", "acima");
  const barra = page.locator(".toolbar").filter({ has: busca });
  await expect.poll(async () => {
    const [l, b] = [(await lista.boundingBox())!, (await barra.boundingBox())!];
    const folga = b.y - (l.y + l.height);
    return folga >= 0 && folga < 10;
  }, { message: "a lista encosta no topo da barra, sem cobri-la" }).toBe(true);
  await opcoesAVista(lista, "lista acima da barra");
});

test("no toque, a barra que cresce depois de a lista abrir não empurra a lista para fora da tela", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.skip(!toque, "só o teclado de toque encurta a área visível");
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.barra.cresce");
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  if (celular) {
    // no celular, Produtos usa busca ao vivo sem lista suspensa (CEL-09A); Serviços mantém o CampoBusca com sugestões
    for (let i = 1; i <= 6; i++) await e.post("/servicos", { nome: `Furadeira Portátil ${i}`, valor_venda: "50", lojas: [{ loja_id: loja.id }] });
    await page.goto("/itens/servicos");
  } else {
    for (let i = 1; i <= 5; i++) await e.post("/produtos", { nome: `Furadeira Portátil ${i}`, unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, atual: "5" }] });
    await page.goto("/itens/produtos");
  }
  const busca = page.getByTestId("busca-lista");
  await busca.click();
  // a altura que sobra com o teclado aberto
  const tela = page.viewportSize()!;
  const altura = Math.round(tela.height * 0.55);
  await page.setViewportSize({ width: tela.width, height: altura });
  await busca.pressSequentially("Furadeira");
  const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
  await expect(lista.getByRole("option")).toHaveCount(6);
  // o que faz a barra crescer, já com a lista aberta
  await expect(page.getByRole("button", { name: "Limpar filtros" })).toBeVisible();
  await expect.poll(async () => {
    const l = (await lista.boundingBox())!;
    return Math.round(l.y + l.height - altura);
  }, { message: "px da lista abaixo da área visível" }).toBeLessThanOrEqual(0);
  await opcoesAVista(lista, "lista de produtos com o teclado aberto");
});

test("onde o resultado ao vivo tem ação na linha, não há sugestão suspensa: o digitado vem em destaque na própria linha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await falsaVoz(page);
  const c = await preparar(page, request, info, "sug.aovivo");
  for (const id_transacao of ["TXID-AURORA-1", "TXID-BOREAL-2"]) {
    await c.post("/fiscal/transacoes-pagamento", { id_transacao, meio: "17", cnpj_receb: "11222333000181", cnpj_base_psp: "00416968" });
  }
  await page.goto("/fiscal/auxiliares?aba=transacoes");
  const busca = page.getByRole("textbox", { name: "Buscar transação" });
  const linhas = page.getByTestId("linha-transacao");
  await expect(linhas).toHaveCount(2);
  await expect(linhas.locator("mark")).toHaveCount(0);
  await busca.fill("aurora");
  await expect(linhas).toHaveCount(1);
  await expect(linhas.locator("mark")).toHaveText("AURORA");
  await expect(linhas).toContainText("TXID-AURORA-1");
  await expect(page.getByRole("listbox", { name: "Sugestões: Buscar transação" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Buscar por voz" })).toBeVisible();
  await semRolagemLateral(page, { repetir: true });
});

for (const caminho of ["no reconhecimento do navegador", "na gravação para o servidor"] as const) {
  test(`fechar a busca global encerra o microfone ${caminho}`, async ({ page, request }, info) => {
    test.setTimeout(TEMPO.fluxoLongo);
    // nenhum dos dois termina sozinho: só quem manda parar solta o microfone
    await page.addInitScript((servidor) => {
      const w = window as unknown as Record<string, unknown>;
      const passos: string[] = [];
      w.__voz = passos;
      class Reconhecedor {
        start() { passos.push("ouvindo"); }
        stop() { passos.push("soltou"); }
        abort() { passos.push("soltou"); }
      }
      class Gravador {
        state = "inactive";
        mimeType = "audio/webm";
        onstop: (() => void) | null = null;
        start() { this.state = "recording"; passos.push("ouvindo"); }
        stop() { this.state = "inactive"; this.onstop?.(); }
      }
      Object.defineProperty(window, "SpeechRecognition", { value: servidor ? undefined : Reconhecedor, configurable: true });
      Object.defineProperty(window, "webkitSpeechRecognition", { value: servidor ? undefined : Reconhecedor, configurable: true });
      if (!servidor) return;
      delete w.SpeechRecognition;
      delete w.webkitSpeechRecognition;
      delete (Window.prototype as unknown as Record<string, unknown>).webkitSpeechRecognition;
      Object.defineProperty(window, "MediaRecorder", { value: Gravador, configurable: true });
      Object.defineProperty(navigator, "mediaDevices", { value: { getUserMedia: async () => ({ getTracks: () => [{ stop: () => passos.push("soltou") }] }) }, configurable: true });
    }, caminho === "na gravação para o servidor");
    await preparar(page, request, info, caminho === "na gravação para o servidor" ? "sug.mic.srv" : "sug.mic.nav");
    const passos = () => page.evaluate(() => (window as unknown as { __voz: string[] }).__voz);
    await page.goto("/");
    await page.getByTestId("busca-global").click();
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    await paleta.getByRole("button", { name: "Buscar por voz" }).click();
    await expect.poll(passos).toEqual(["ouvindo"]);
    await page.keyboard.press("Escape");
    await expect.poll(passos).toContain("soltou");
  });
}

// SUG-66

test("com mais de doze produtos do mesmo nome, o escolhido recentemente entra pelo próprio cadastro", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.homonimos");
  const [loja] = await e.get("/lojas");
  const [unidade] = await e.get("/unidades");
  const nome = "Parafuso Sextavado";
  const criados: { id: string; codigo: string }[] = [];
  for (let i = 0; i < 14; i++) criados.push(await e.post("/produtos", { nome, unidade_id: unidade.id, custo: "1,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, atual: "0" }] }));
  // um dos que a busca pelo nome não traz
  const naBusca: { id: string }[] = await e.get(`/itens/sugestoes?q=${encodeURIComponent(nome)}&limite=12`);
  expect(naBusca).toHaveLength(12);
  const fora = criados.find((p) => !naBusca.some((x) => x.id === p.id))!;

  const abrirCampo = async () => {
    await page.goto("/estoque/ajustes/novo");
    await campoBusca(page, toque, ROTULO_PRODUTO).click();
  };
  await abrirCampo();
  await caixaBusca(page, toque, ROTULO_PRODUTO).fill("Furadeira");
  await page.getByRole("option", { name: /Furadeira de Bancada/ }).click();
  await expect.poll(() => guardados(page, "item-")).toHaveLength(1);
  await page.evaluate((r) => {
    const chave = Object.keys(localStorage).find((k) => k.startsWith("nitrous:recentes:item-"))!;
    localStorage.setItem(chave, JSON.stringify([r]));
  }, { id: fora.id, nome });

  await abrirCampo();
  await page.getByRole("option", { name: new RegExp(nome) }).click();
  const itensAjuste = celular ? page.getByRole("list", { name: "Itens do ajuste" }) : page.locator(".itab");
  await expect(itensAjuste.getByText(nome).first()).toBeVisible();
});

test("depois de a pessoa rolar a página, o quadro da lista que muda de tamanho não devolve a rolagem", async ({ page, request }, info) => {
  const { celular } = perfil(info);
  test.skip(celular, "CEL-04: no celular a lista de clientes não tem caixa de sugestões");
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "sug.rolagem");
  await page.goto("/cadastros/clientes");
  const busca = page.getByTestId("busca-lista");
  await expect(busca).toBeVisible();
  await page.addStyleTag({ content: "body { padding-bottom: 300vh !important; }" });
  await busca.fill("Mercado");
  const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
  await expect(lista.getByRole("option")).toHaveCount(2);
  const quadros = () => page.evaluate(() => new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => ok())))));
  const tela = page.viewportSize()!;
  await page.mouse.move(tela.width - 10, tela.height / 2);
  await page.mouse.wheel(0, tela.height);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(tela.height / 2);
  await quadros();
  const rolado = await page.evaluate(() => window.scrollY);
  await lista.evaluate((l) => {
    const quadro = (l as HTMLElement).offsetParent as HTMLElement;
    quadro.style.minHeight = `${quadro.offsetHeight + 60}px`;
  });
  await quadros();
  expect(await page.evaluate(() => window.scrollY)).toBe(rolado);
  await expect(lista).toBeVisible();
});

// BUSCA-75B: só conta como «a pessoa rolou» o que de fato saiu do lugar depois de um gesto dela.
for (const gesto of ["um gesto que não rola nada", "as teclas de página"] as const) {
  test(`lista de sugestões aberta, depois de ${gesto}: o quadro muda de tamanho`, async ({ page, request }, info) => {
    const { celular } = perfil(info);
    test.skip(celular, "CEL-04: no celular a lista de clientes não tem caixa de sugestões");
    test.setTimeout(TEMPO.fluxoLongo);
    const rola = gesto === "as teclas de página";
    await preparar(page, request, info, rola ? "sug.paginas" : "sug.semrolar");
    await page.goto("/cadastros/clientes");
    const busca = page.getByTestId("busca-lista");
    await expect(busca).toBeVisible();
    await page.addStyleTag({ content: "body { padding-bottom: 300vh !important; }" });
    await busca.fill("Mercado");
    const lista = page.getByRole("listbox", { name: "Sugestões: Buscar" });
    await expect(lista.getByRole("option")).toHaveCount(2);
    const quadros = () => page.evaluate(() => new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => ok())))));
    const antes = await page.evaluate(() => window.scrollY);
    const tela = page.viewportSize()!;
    if (rola) {
      await busca.press("PageDown");
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(antes + 100);
    } else {
      // roda na horizontal: o gesto chega à página e nada sai do lugar (o dedo que treme faz o mesmo)
      await page.mouse.move(tela.width - 10, tela.height / 2);
      await page.mouse.wheel(tela.width, 0);
    }
    await quadros();
    const deixada = await page.evaluate(() => window.scrollY);
    // o quadro cresce e, quando nada foi rolado, também desce para fora da tela
    await lista.evaluate((l, empurrar) => {
      const quadro = (l as HTMLElement).offsetParent as HTMLElement;
      if (empurrar) {
        const vao = document.createElement("div");
        vao.style.height = `${window.innerHeight}px`;
        vao.style.flexShrink = "0";
        quadro.before(vao);
      }
      quadro.style.minHeight = `${quadro.offsetHeight + 60}px`;
    }, !rola);
    await quadros();
    if (rola) expect(await page.evaluate(() => window.scrollY)).toBe(deixada);
    else await expect(lista).toBeInViewport({ ratio: 0.9 });
  });
}
