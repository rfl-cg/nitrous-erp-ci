import { TEMPO } from "./helpers/tempos";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMAS, aplicarTema, verificaLayout } from "./helpers/layout";
import { entrar, emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { hoje, somarDias } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { abrirMaisDoCampo, barraCelular, ehCelular } from "./helpers/navegacao";

// AG-11: «Hoje» do Modo vendedor (/campo/hoje). Uma tela com a rota do dia, os retornos (Agenda e oportunidades com a próxima ação vencida)
// e as tarefas, lendo só o que já existe. Concluir tarefa ou retorno vale com sinal e sem sinal (fila do campo). Quem não usa o CRM
// (sem «Fazer a própria rota de visitas» nem a Agenda) segue com o /campo de sempre, sem a entrada «Hoje».
// O «hoje» da rota é o do servidor (`/campo/rota` monta a semana a partir do dia dele) e não dá para mover o relógio dele: o spec parte do mesmo dia
// no preparo e na asserção. O relógio do navegador não é congelado de propósito: a fila do campo espera um tempo entre as tentativas (`proxima_em`),
// e com o tempo parado a conclusão feita sem sinal nunca tentaria de novo.

// data-real: a rota de hoje vem do servidor; o spec usa o mesmo dia no preparo e na asserção
const DIA = hoje();
const ATRASO = somarDias(DIA, -2);
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .hj-acts .btn, .hj-bt, .rt-atualizar" };
const diaTodo = (dia: string) => `${dia}T00:00:00-03:00`;

test.describe.serial("Modo vendedor › Hoje (AG-11)", () => {
  let vend: BrowserContext;
  let sem: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let ps: Page;
  let pg: Page;
  let h: { Authorization: string };
  let hv: { Authorization: string };
  let emails: ReturnType<typeof emailsUnicos>;
  const ids = { tarefaHoje: "", tarefaAtrasada: "", retorno: "", oport: "" };
  const nomes = [`Mercearia Aurora ${run}`, `Padaria Bom Dia ${run}`];

  const itemAgenda = async (id: string) => (await (await pg.request.get(`/v1/agenda/itens/${id}`, { headers: hv })).json()) as { concluido: boolean };

  test.beforeAll(async ({ browser }, info) => {
    ger = await contextoDoPerfil(browser, info);
    pg = await ger.newPage();
    emails = emailsUnicos("hoje", info);
    await cadastrarEmpresa(pg, `Hoje ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Hoje" });
    const login = await pg.request.post("/v1/auth/login", { data: { email: emails("admin"), senha: SENHA } });
    h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const base = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"];
    const grupo = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor Hoje", permissoes: [...base, "rotas.visitar", "agenda.ver", "agenda.editar"] } })).json();
    const grupoSem = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor sem CRM", permissoes: base } })).json();
    const f = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Hugo Vendedor", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const vendedorId = (await f.json()).id as string;
    const f2 = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Sara Sem CRM", email: emails("sem"), lojas: [loja], acesso: { permitir: true, grupo_id: grupoSem.id, senha: SENHA } } });
    expect(f2.ok(), await f2.text()).toBeTruthy();
    const clientes: string[] = [];
    for (const [i, nome] of nomes.entries()) {
      const c = await pg.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, celular: "(75) 99999-0002", enderecos: [{ principal: true, logradouro: `Rua Hoje ${i + 1}`, numero: String(10 * (i + 1)), bairro: "Centro", cidade: "Salvador", uf: "BA" }] } });
      expect(c.ok(), await c.text()).toBeTruthy();
      clientes.push((await c.json()).id as string);
    }
    const r = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: DIA, nome: "Centro", paradas: clientes.map((cliente_id) => ({ cliente_id })) } });
    expect(r.ok(), await r.text()).toBeTruthy();
    // o que o vendedor tem na agenda e no CRM (preparo pela API, com o token dele)
    const lv = await pg.request.post("/v1/auth/login", { data: { email: emails("vend"), senha: SENHA } });
    hv = { Authorization: `Bearer ${(await lv.json()).access_token}` };
    const novo = async (data: Record<string, unknown>) => {
      const x = await pg.request.post("/v1/agenda/itens", { headers: hv, data: { dia_todo: true, ...data } });
      expect(x.ok(), await x.text()).toBeTruthy();
      return (await x.json()).id as string;
    };
    ids.tarefaHoje = await novo({ tipo: "tarefa", titulo: `Conferir expositor ${run}`, inicio: diaTodo(DIA) });
    ids.tarefaAtrasada = await novo({ tipo: "tarefa", titulo: `Enviar tabela de preços ${run}`, inicio: diaTodo(ATRASO) });
    ids.retorno = await novo({ tipo: "retorno", titulo: `Ligar para o comprador ${run}`, inicio: diaTodo(DIA), pessoa_id: clientes[0] });
    const o = await pg.request.post("/v1/crm-campo/oportunidades", { headers: hv, data: { titulo: `Gôndola de café ${run}`, cliente_id: clientes[1], valor: "1200", proxima_acao: "Retornar com a proposta", proxima_acao_em: somarDias(DIA, -1) } });
    expect(o.ok(), await o.text()).toBeTruthy();
    ids.oport = (await o.json()).id as string;

    vend = await contextoDoPerfil(browser, info);
    pv = await vend.newPage();
    await entrar(pv, emails("vend"));
    await pv.waitForURL(/\/(campo)?$/);
    sem = await contextoDoPerfil(browser, info);
    ps = await sem.newPage();
    await entrar(ps, emails("sem"));
    await ps.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await sem?.close();
    await ger?.close();
  });

  test("o «Mais» leva ao Hoje, com a rota, os retornos e as tarefas do dia", async ({}, info) => {
    await pv.goto("/campo");
    await abrirMaisDoCampo(pv);
    await pv.getByTestId("campo-hoje-link").click();
    await expect(pv).toHaveURL(/\/campo\/hoje$/);
    await expect(pv.getByRole("heading", { level: 1 })).toHaveText("Hoje");
    // tela aberta pelo «Mais» acende o «Mais»; no celular o «Hoje» é um lugar da barra (CEL-01)
    if (await ehCelular(pv)) await expect(barraCelular(pv).getByRole("link", { name: "Hoje" })).toHaveAttribute("aria-current", "page");
    else await expect(pv.getByTestId("campo-mais")).toHaveClass(/(^| )on( |$)/);
    const tela = pv.getByTestId("campo-hoje");
    await expect(tela.getByTestId("hoje-tile-visitas")).toContainText("0/2");
    await expect(tela.getByTestId("hoje-tile-retornos")).toContainText("2");
    await expect(tela.getByTestId("hoje-tile-tarefas")).toContainText("2");
    await expect(tela.getByTestId("hoje-atrasados")).toContainText("2 itens atrasados");
    // rota: as duas paradas na ordem, a primeira é a atual
    const paradas = tela.getByTestId("hoje-parada");
    await expect(paradas).toHaveCount(2);
    await expect(paradas.nth(0)).toContainText(nomes[0]!);
    await expect(paradas.nth(0)).toHaveAttribute("data-atual", "1");
    await expect(tela.getByTestId("hoje-progresso")).toContainText("0 de 2 visitas");
    await expect(paradas.nth(0).getByRole("link", { name: /Ligar para/ })).toBeVisible();
    // retornos: o da Agenda e a oportunidade com a próxima ação vencida (a mais atrasada primeiro)
    const retornos = tela.getByTestId("hoje-retorno");
    await expect(retornos).toHaveCount(2);
    await expect(retornos.nth(0)).toContainText(`Gôndola de café ${run}`);
    await expect(retornos.nth(0)).toContainText("venceu ontem");
    await expect(retornos.nth(0)).toHaveAttribute("data-origem", "oportunidade");
    await expect(retornos.nth(1)).toContainText(`Ligar para o comprador ${run}`);
    await expect(retornos.nth(1)).toHaveAttribute("data-origem", "agenda");
    // tarefas: a atrasada primeiro
    const tarefas = tela.getByTestId("hoje-tarefa");
    await expect(tarefas).toHaveCount(2);
    await expect(tarefas.nth(0)).toContainText(`Enviar tabela de preços ${run}`);
    await expect(tarefas.nth(0)).toContainText("venceu há 2 dias");
    // VU-02: o toque abre o check-in aqui mesmo (antes levava à rota)
    await paradas.nth(0).getByTestId("hoje-parada-abrir").click();
    await expect(pv.getByTestId("campo-checkin")).toBeVisible();
    await expect(pv).toHaveURL(/\/campo\/hoje$/);
    await pv.keyboard.press("Escape");
    await expect(pv.getByTestId("campo-checkin")).toHaveCount(0);
    // tamanhos e temas: sem rolagem lateral, alvos de 44 px no toque
    if (info.project.use.hasTouch) {
      for (const tema of TEMAS) {
        await aplicarTema(pv, tema);
        await verificaLayout(pv, LAYOUT);
      }
      await aplicarTema(pv, "light");
    }
  });

  test("concluir a tarefa de hoje some da lista e conclui no sistema", async () => {
    await pv.goto("/campo/hoje");
    const tarefas = pv.getByTestId("hoje-tarefa");
    await expect(tarefas).toHaveCount(2);
    await tarefas.filter({ hasText: `Conferir expositor ${run}` }).getByTestId("hoje-concluir").click();
    await expect(tarefas).toHaveCount(1);
    await expect(pv.getByTestId("hoje-tile-tarefas")).toContainText("1");
    await expect.poll(async () => (await itemAgenda(ids.tarefaHoje)).concluido, { timeout: 30_000 }).toBe(true);
    await expect(tarefas).toHaveCount(1); // a releitura não a traz de volta
  });

  test("sem sinal: a tela abre com o que está guardado e concluir fica na fila até o sinal voltar", async () => {
    await pv.goto("/campo/hoje");
    await expect(pv.getByTestId("hoje-tarefa")).toHaveCount(1);
    await expect(pv.getByTestId("hoje-parada")).toHaveCount(2);
    await vend.setOffline(true);
    await expect(pv.getByTestId("hoje-offline")).toContainText("Sem conexão");
    await pv.getByTestId("hoje-tarefa").getByTestId("hoje-concluir").click();
    await expect(pv.getByTestId("hoje-tarefa")).toHaveCount(0);
    await expect(pv.getByTestId("hoje-tarefas-vazio")).toBeVisible();
    await expect(pv.getByTestId("hoje-parada")).toHaveCount(2); // a rota baixada continua na tela
    if (await ehCelular(pv)) {
      // o balanço do celular diz o alcance e o que ainda espera a conexão
      await expect(pv.getByRole("region", { name: "Fechamento do dia" })).toContainText("Neste aparelho");
      await expect(pv.getByTestId("hoje-agenda-na-fila")).toContainText("1");
    }
    expect((await itemAgenda(ids.tarefaAtrasada)).concluido).toBe(false); // ainda só no aparelho
    await vend.setOffline(false);
    await expect.poll(async () => (await itemAgenda(ids.tarefaAtrasada)).concluido, { timeout: 60_000 }).toBe(true);
    await expect(pv.getByTestId("hoje-tarefa")).toHaveCount(0);
  });

  // CAMPO-02: a conclusão que o sistema recusa fica na «Sincronização» com «Tentar de novo» e «Descartar»
  test("conclusão recusada: «Tentar de novo» reenvia e «Descartar» apaga do aparelho", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // duas tarefas, sem sinal, recusa e reenvio
    const nova = async (titulo: string) => {
      const x = await pg.request.post("/v1/agenda/itens", { headers: hv, data: { tipo: "tarefa", dia_todo: true, inicio: diaTodo(DIA), titulo } });
      expect(x.ok(), await x.text()).toBeTruthy();
      return (await x.json()).id as string;
    };
    const reenvia = await nova(`Recusada que volta ${run}`);
    const descarta = await nova(`Recusada descartada ${run}`);
    await pv.goto("/campo/hoje");
    const tarefa = (t: string) => pv.getByTestId("hoje-tarefa").filter({ hasText: t });
    await expect(tarefa("Recusada descartada")).toBeVisible();
    const rota = /\/v1\/agenda\/itens\/[^/]+\/concluir/;
    await vend.route(rota, (r) => r.fulfill(respostaProblema(422, "Recusado", { detail: "Conclusão recusada no teste" })));
    await vend.setOffline(true);
    await tarefa("Recusada que volta").getByTestId("hoje-concluir").click();
    await expect(tarefa("Recusada que volta")).toHaveCount(0);
    const folha = pv.getByTestId("campo-sincronia");
    const linhas = folha.getByTestId("campo-sincronia-na-fila");
    // a conclusão recusada não tem faixa: a fila abre pelo «Atualizar» do catálogo
    const abrir = async () => {
      await pv.goto("/campo");
      await pv.getByTestId("campo-atualizar").click();
      await expect(folha).toBeVisible();
    };
    const voltaOSinal = async () => {
      const recusa = pv.waitForResponse((r) => rota.test(r.url()) && r.status() === 422, { timeout: 60_000 });
      await vend.setOffline(false);
      await recusa;
      await abrir();
    };
    await voltaOSinal();
    await expect(linhas).toContainText("Conclusão recusada no teste");
    await vend.unroute(rota);
    await linhas.getByRole("button", { name: "Tentar novamente" }).click();
    await expect.poll(async () => (await itemAgenda(reenvia)).concluido, { timeout: 30_000 }).toBe(true);
    await expect(linhas).toHaveCount(0);
    await pv.getByTestId("campo-sincronia-fechar").click();
    await expect(pv.getByTestId("campo-sincronia")).toHaveCount(0);

    await pv.goto("/campo/hoje");
    await expect(tarefa("Recusada descartada")).toBeVisible();
    await vend.route(rota, (r) => r.fulfill(respostaProblema(422, "Recusado", { detail: "Conclusão recusada no teste" })));
    await vend.setOffline(true);
    await tarefa("Recusada descartada").getByTestId("hoje-concluir").click();
    await expect(tarefa("Recusada descartada")).toHaveCount(0);
    await voltaOSinal();
    await linhas.getByRole("button", { name: "Descartar" }).click();
    await pv.getByRole("dialog", { name: "Descartar o envio?" }).getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(linhas).toHaveCount(0);
    await vend.unroute(rota);
    expect((await itemAgenda(descarta)).concluido).toBe(false);
  });

  test("quem não usa o CRM fica com o /campo de sempre, sem a entrada «Hoje»", async () => {
    await ps.goto("/campo");
    await expect(ps.getByRole("heading", { level: 1 })).toHaveText("Catálogo");
    await expect(ps.getByTestId("campo-cartao-rota")).toHaveCount(0);
    await abrirMaisDoCampo(ps);
    await expect(ps.getByTestId("campo-hoje-link")).toHaveCount(0);
    await expect(ps.getByTestId("campo-minha-rota")).toHaveCount(0);
    await ps.keyboard.press("Escape");
    await ps.goto("/campo/hoje");
    await expect(ps.getByText("Sem acesso ao Hoje")).toBeVisible();
  });
});
