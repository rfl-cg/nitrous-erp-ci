import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, pagarERevisar, clienteDoPedido, enviarDaRevisao, irDentroDoApp, noCelular } from "./helpers/pedido-passos";
import { hoje } from "./datas";

// VU-30 sem sinal (revisão do vendedor-dia-59, F1): check-in → «Fazer pedido» → montar e mandar o pedido sem sinal. A visita vira
// «Pedido» já com ele na fila, volta a «Em andamento» se o pedido sair da fila e é gravada como venda quando ele sobe. E o check-in
// que um sistema mais antigo não aceita (volta de versão) continua guardado no aparelho.

const PWA = process.env.E2E_PWA_URL;
const DIA = hoje(); // data-real: a rota é a do dia do servidor
const run = Date.now().toString(36);
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const BASE = { latitude: -12.9714, longitude: -38.5014, accuracy: 12 };
const cFica = `Mercado Fica ${run}`;
const cSai = `Mercado Sai ${run}`;
const cVolta = `Mercado Volta ${run}`;
const produto = `Feijão Sem Sinal ${run}`;

test.describe.serial("Modo vendedor › pedido sem sinal depois do check-in (VU-30)", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let hv: { Authorization: string };
  const ids: Record<string, string> = {};

  const noServidor = async (nome: string) => {
    const r = await (await pg.request.get("/v1/campo/rota", { headers: hv })).json();
    return (r.dias[0].paradas as { cliente_id: string; visita_id?: string; aguarda_pedido?: boolean; resultado?: string }[]).find((p) => p.cliente_id === ids[nome]);
  };
  const parada = (nome: string) => pv.getByTestId("hoje-parada").filter({ hasText: nome });
  const fazerPedido = async (nome: string) => {
    await pv.goto("/campo/hoje");
    await parada(nome).getByTestId("hoje-parada-abrir").click();
    await pv.getByTestId("campo-checkin-pedido").click();
    await expect(pv).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteDoPedido(pv)).toContainText(nome);
  };
  const mandarSemSinal = async (nome: string) => {
    await adicionarAoPedido(pv, produto);
    await pv.goto("/campo/pedido");
    await pagarERevisar(pv, nome);
    await enviarDaRevisao(pv);
    await expect(cartaoRascunho(pv, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
  };
  /** «Hoje» com a visita feita: recolhida, e dentro de «feitas». */
  const esperaFeita = async (nome: string, quantas: RegExp) => {
    await pv.goto("/campo/hoje");
    await expect(pv.getByTestId("hoje-feitas")).toContainText(quantas);
    await pv.getByTestId("hoje-feitas").click();
    await expect(parada(nome)).toHaveAttribute("data-feita", "1");
  };
  const esperaAberta = async (nome: string) => {
    await pv.goto("/campo/hoje");
    await expect(parada(nome)).toContainText("Em andamento");
    await expect(parada(nome)).toHaveAttribute("data-feita", "0");
  };

  test.beforeAll(async ({ browser }, info) => {
    const abrir = async (extra = {}) => {
      const ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, ...extra });
      await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
      return ctx;
    };
    ger = await abrir();
    pg = await ger.newPage();
    const emails = emailsUnicos("vispsem", info);
    await cadastrarEmpresa(pg, `Sinal ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Sinal" });
    const h = (await apiLogada(pg.request, emails("admin"))).cabecalho;
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const permissoes = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar"];
    const grupo = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor sem sinal", permissoes } })).json();
    const f = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Vendedora", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const vendedorId = (await f.json()).id as string;
    for (const nome of [cFica, cSai, cVolta]) {
      const c = await pg.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua do Sinal", numero: "1", bairro: "Centro", cidade: "Salvador", uf: "BA" }] } });
      expect(c.ok(), await c.text()).toBeTruthy();
      ids[nome] = (await c.json()).id as string;
      expect((await pg.request.put(`/v1/rotas-visita/ancoras/${ids[nome]}`, { headers: h, data: { lat: BASE.latitude, lng: BASE.longitude } })).ok()).toBeTruthy();
    }
    const rota = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: DIA, paradas: [cFica, cSai, cVolta].map((n) => ({ cliente_id: ids[n] })) } });
    expect(rota.ok(), await rota.text()).toBeTruthy();
    const tabelas = (await (await pg.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
    const prod = await pg.request.post("/v1/produtos", { headers: h, data: { nome: produto, custo: "4,00", precos: [{ tabela_id: tabelas.find((t) => t.padrao)!.id, valor: "8.00" }], lojas: [{ loja_id: loja, atual: "90" }] } });
    expect(prod.ok(), await prod.text()).toBeTruthy();

    vend = await abrir({ geolocation: BASE, permissions: ["geolocation"] });
    pv = await vend.newPage();
    await entrar(pv, emails("vend"));
    hv = (await apiLogada(pv.request, emails("vend"))).cabecalho;
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("o check-in que o sistema de uma versão anterior não aceita fica guardado e sobe depois", async () => {
    const recusar = "**/v1/campo/visitas";
    // o erro que a API anterior devolve para um campo que ela não conhece
    const desconhecido = respostaProblema(422, "Unprocessable Entity", { detail: "validation failed", errors: [{ message: "unexpected property", location: "body.aguarda_pedido" }] });
    await vend.route(recusar, (r) => (r.request().method() === "POST" ? r.fulfill(desconhecido) : r.fallback()));
    await fazerPedido(cVolta);
    // no celular as telas do pedido não têm o cabeçalho (CEL-05): «Atualizar» está nas demais
    if (noCelular(pv)) await irDentroDoApp(pv, "/campo/hoje");
    await pv.getByTestId("campo-atualizar").click();
    const item = pv.getByTestId("campo-sincronia-na-fila").filter({ hasText: cVolta });
    await expect(item).toContainText("versão diferente");
    expect((await noServidor(cVolta))?.visita_id).toBeFalsy();
    await vend.unroute(recusar);
    await item.getByRole("button", { name: "Tentar novamente" }).click();
    await expect.poll(async () => (await noServidor(cVolta))?.aguarda_pedido, { timeout: 30_000 }).toBe(true);
  });

  test("sem sinal: o pedido na fila já conta na visita, sai com o descarte e é gravado como venda quando sobe", async () => {
    test.skip(!PWA, "precisa do build de produção (E2E_PWA_URL)");
    // o aparelho aprende o catálogo e a rota
    await pv.goto("/campo");
    await pv.getByRole("searchbox", { name: "Buscar produto" }).fill(produto);
    await expect(pv.getByRole("button", { name: `Adicionar ${produto}` })).toBeVisible();
    await pv.goto("/campo/hoje");
    await expect(pv.getByTestId("hoje-parada").filter({ hasText: cFica })).toBeVisible();
    await vend.setOffline(true);
    await pv.reload();
    await expect(pv.getByTestId("hoje-offline")).toContainText("Sem conexão");

    await fazerPedido(cSai);
    await mandarSemSinal(cSai);
    await esperaFeita(cSai, /visitas? feitas?/);
    // o pedido sai da fila: a visita volta a esperar
    await pv.goto("/campo/rascunhos");
    await cartaoRascunho(pv, cSai).getByRole("button", { name: /Abrir rascunho/ }).click();
    await pv.getByTestId("campo-folha-descartar").click();
    await pv.getByRole("button", { name: "Descartar", exact: true }).last().click();
    await expect(cartaoRascunho(pv, cSai)).toHaveCount(0);
    await esperaAberta(cSai);

    await fazerPedido(cFica);
    await mandarSemSinal(cFica);
    await esperaFeita(cFica, /visitas? feitas?/);
    await expect(parada(cSai)).toHaveAttribute("data-feita", "0");

    await vend.setOffline(false);
    await expect.poll(async () => (await noServidor(cFica))?.resultado, { timeout: 60_000 }).toBe("pedido");
    expect((await noServidor(cSai))?.aguarda_pedido).toBe(true);
  });
});
