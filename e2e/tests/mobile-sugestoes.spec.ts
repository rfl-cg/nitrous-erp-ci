import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { planoDeContas } from "./helpers/financeiro-api";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { aVista, escolherDaLista, expectEscolhida, expectValor, opcoesAVista, valorDe } from "./helpers/listas";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { pedirNoTopo } from "./helpers/troca-loja";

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
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "sug.lista");
  await page.goto("/cadastros/clientes");
  const busca = page.getByTestId("busca-lista");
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
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "sug.global");
  await page.goto("/");
  const abrir = page.getByTestId("busca-global");
  await abrir.click();
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  const campo = paleta.getByLabel("Busca global");
  await expect(campo).toHaveAttribute("placeholder", "Buscar cliente, produto ou ação");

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

  await page.route("**/v1/busca-global*", (rota) => rota.fulfill({ json: { q: "zzz", grupos: [], incompletos: ["produtos", "vendas"] } }));
  await abrir.click();
  await campo.fill("zzz");
  await expect(paleta.getByRole("status").filter({ hasText: "Consulta incompleta, sem resposta de: Produtos, Vendas. Repita a busca." })).toBeVisible();
  await expect(paleta.getByText(/Nada encontrado/)).toHaveCount(0);
});

test("o campo de cliente lembra os escolhidos e o de produto aceita a voz", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await falsaVoz(page);
  const e = await preparar(page, request, info, "sug.campos");

  await page.goto(`/itens/produtos/${e.produto.id}`);
  await page.getByTestId("ficha-espera").click();
  const janela = page.getByRole("dialog", { name: "Avisar quando chegar" });
  await campoBusca(page, toque, "Cliente", janela).click();
  await caixaBusca(page, toque, "Cliente", janela).fill("Aurora");
  await page.getByRole("option", { name: /Mercado Aurora/ }).click();
  await expect(janela.getByTestId("espera-cliente")).toHaveValue("Mercado Aurora");

  await page.reload();
  await page.getByTestId("ficha-espera").click();
  await campoBusca(page, toque, "Cliente", janela).click();
  if (toque) await expect(page.getByRole("dialog", { name: "Cliente", exact: true }).getByText("Clientes escolhidos recentemente")).toBeVisible();
  const recente = toque
    ? page.getByRole("dialog", { name: "Cliente", exact: true }).getByRole("option", { name: "Mercado Aurora" })
    : page.getByRole("listbox", { name: "Clientes escolhidos recentemente" }).getByRole("option", { name: "Mercado Aurora" });
  await expect(recente).toBeVisible();
  await recente.click();
  await expect(janela.getByTestId("espera-cliente")).toHaveValue("Mercado Aurora");

  const rotulo = "Buscar produto por nome, código ou leitor";
  await page.goto("/estoque/ajustes/novo");
  await campoBusca(page, toque, rotulo).click();
  await falar(page, "furadeira");
  // o microfone da folha (toque) ou do próprio campo (computador)
  const onde = toque ? page.getByRole("dialog", { name: rotulo, exact: true }) : page.locator(".sel-busca").filter({ has: page.getByRole("textbox", { name: rotulo }) });
  const microfone = onde.getByRole("button", { name: "Falar a busca" });
  if (toque) conferirAlturaDeToque((await microfone.boundingBox())!.height, "microfone");
  await microfone.click();
  await expect(onde.locator(".mic-aviso").filter({ hasText: "Ouvindo…" })).toBeVisible();
  await expect(caixaBusca(page, toque, rotulo)).toHaveValue("furadeira");
  const opcao = page.getByRole("option", { name: /Furadeira de Bancada/ });
  await expect(opcao.locator(".lp-cel, .cp-foto").first(), "produto sempre com foto").toBeVisible();
  await opcao.click();
  await expect(page.locator(".itab").getByText("Furadeira de Bancada").first()).toBeVisible();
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
  const busca = page.getByTestId("busca-lista");
  const caixa = page.locator(".filter-input.com-mic");
  const microfone = caixa.getByRole("button", { name: "Falar a busca" });
  const aviso = caixa.locator(".mic-aviso");

  await falar(page, "Boreal.");
  await microfone.click();
  await expect(aviso).toHaveText("Ouvindo…");
  await expect(busca).toHaveValue("Boreal");
  await expect(page.getByRole("listbox", { name: "Sugestões: Buscar" }).getByRole("option")).toHaveCount(1);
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
  await expect(semVoz.getByTestId("busca-lista")).toBeVisible();
  await expect(semVoz.getByRole("button", { name: "Falar a busca" })).toHaveCount(0);
  await semVoz.close();
});
