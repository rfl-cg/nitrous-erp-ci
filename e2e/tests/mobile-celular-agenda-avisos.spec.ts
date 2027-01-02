import { expect, test, type Page } from "@playwright/test";
import { acaoDaAgenda, novoNaAgenda } from "./helpers/agenda";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { abrirContaNoToque, barraCelular } from "./helpers/navegacao";
import { base, cruzaMinimo, empresa, esperaAvisos } from "./helpers/notificacoes";
import { TEMPO } from "./helpers/tempos";

// CEL-18: agenda, notificações, assistente e ajuda nas vistas do celular. Só roda abaixo de 768 px; o computador e o tablet seguem nos
// specs de cada módulo. Sem data de hoje: os itens da agenda têm dia fixo e a tela chega a ele pelo link do aviso (`?item=`).

const DIA = "2027-03-10"; // quarta-feira
const run = Date.now().toString(36);

// o «X» do detalhe: sem `exact`, o nome casa também com a alça «Arrastar para fechar», que ignora o clique do ponteiro
const fecharDetalhe = (page: Page) => page.getByTestId("agenda-detalhe").getByRole("button", { name: "Fechar", exact: true }).click();

test.beforeEach(({}, info) => {
  test.skip((info.project.use.viewport?.width ?? 1280) >= 768, "só as vistas do celular");
});

test("agenda no celular: dia, semana, faixa, mais ações, camadas e retornos", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("cel18.agenda", info);
  await cadastrarEmpresa(page, `Agenda Celular ${info.project.name} ${run}`, email, { nome: "Admin Agenda" });
  const { cabecalho: headers } = await apiLogada(page.request, email);
  const longo = `Conferir a entrega da Distribuidora Irmãos Albuquerque de Vasconcelos ${run}`;
  const criar = async (tipo: string, titulo: string, hora: string, dia = DIA) => {
    const r = await page.request.post("/v1/agenda/itens", { headers, data: { tipo, titulo, inicio: `${dia}T${hora}:00-03:00`, descricao: "", local: "", dia_todo: false, visibilidade: "equipe" } });
    expect(r.ok(), await r.text()).toBeTruthy();
    return (await r.json()).id as string;
  };
  const id = await criar("compromisso", longo, "10:00");
  await criar("tarefa", `Separar pedido ${run}`, "15:00");

  await page.goto(`/agenda?item=${id}`);
  await expect(page.getByTestId("agenda-detalhe")).toContainText(longo);
  await fecharDetalhe(page);
  await expect(page.getByTestId("agenda-detalhe")).toHaveCount(0);

  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await expect(page.getByTestId("agenda-item")).toHaveCount(2);
  await expect(page.getByTestId("agenda-anotar-texto")).toBeVisible();
  await expect(page.locator(".ag-strip button")).toHaveCount(7);
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: 44 });

  // a semana lista os dias com itens; tocar num dia da faixa abre o dia
  await page.getByTestId("agenda-visao-semana").click();
  await expect(page.getByTestId("agenda-lista").getByTestId("agenda-item")).toHaveCount(2);
  await page.locator(".ag-strip button").nth(4).click();
  await expect(page.getByTestId("agenda-visao-dia")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("agenda-item")).toHaveCount(0);
  await expect(page.getByTestId("agenda-vazio")).toBeVisible();
  await page.getByTestId("agenda-anterior").click();
  await expect(page.getByTestId("agenda-item")).toHaveCount(2);

  await page.getByTestId("agenda-mais").click();
  for (const t of ["agenda-assinar", "agenda-google-abrir", "agenda-outlook-abrir"]) await expect(page.getByTestId(t)).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByTestId("agenda-filtros").click();
  await expect(page.getByRole("dialog", { name: "Camadas e calendário" })).toBeVisible();
  await expect(page.getByTestId("agenda-lateral")).toBeVisible();
  await page.keyboard.press("Escape");

  // girar o aparelho (ou alargar a janela) troca a vista sem apagar o que foi digitado; «Novo item» é o botão do meio da barra
  const tela = page.viewportSize()!;
  const deitar = () => page.setViewportSize({ width: 844, height: 390 });
  const voltarEmPe = () => page.setViewportSize(tela);
  await page.getByTestId("agenda-anotar-texto").fill("reunião sexta 15h");
  await deitar();
  await expect(page.getByTestId("agenda-anotar-texto")).toHaveValue("reunião sexta 15h");
  await voltarEmPe();
  await expect(page.getByTestId("agenda-anotar-texto")).toHaveValue("reunião sexta 15h");

  await expect(page.getByTestId("agenda-fab")).toHaveCount(0);
  await novoNaAgenda(page);
  await expect(page).not.toHaveURL(/novo=1/);
  // o formulário abre no começo, com o título à vista
  await expect(page.getByTestId("agenda-titulo")).toBeFocused();
  await expect(page.getByTestId("agenda-titulo")).toBeInViewport();
  await page.getByTestId("agenda-titulo").fill(`Digitado antes de girar ${run}`);
  await deitar();
  await expect(page.getByTestId("agenda-titulo")).toHaveValue(`Digitado antes de girar ${run}`);
  await voltarEmPe();
  await expect(page.getByTestId("agenda-titulo")).toHaveValue(`Digitado antes de girar ${run}`);

  // «Novo item» na própria Agenda não deixa entrada repetida no histórico: um «voltar» sai da tela
  await page.goto("/");
  await page.goto("/agenda");
  await novoNaAgenda(page);
  await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(page.getByTestId("agenda-form")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => (history.state as { nitrousLayer?: string } | null)?.nitrousLayer ?? null)).toBeNull();
  await page.goBack();
  await expect.poll(() => new URL(page.url()).pathname).toBe("/");

  // o link do calendário aparece uma única vez: continua na tela depois de girar
  await page.goto("/agenda");
  await (await acaoDaAgenda(page, "agenda-assinar")).click();
  await page.getByTestId("agenda-ical-gerar").click();
  const link = await page.getByTestId("agenda-ical-url").inputValue();
  await deitar();
  await expect(page.getByTestId("agenda-ical-url")).toHaveValue(link);
  await voltarEmPe();
  await expect(page.getByTestId("agenda-ical-url")).toHaveValue(link);

  // o atraso é dito em texto, não só pela cor
  const atrasada = await criar("tarefa", `Tarefa vencida ${run}`, "09:00", "2020-03-11");
  await page.goto(`/agenda?item=${atrasada}`);
  await fecharDetalhe(page);
  await expect(page.getByTestId("agenda-item").filter({ hasText: `Tarefa vencida ${run}` })).toContainText("Atrasado");

  // sem conexão: avisa e oferece nova tentativa, sem mostrar o período ou a lista como vazios
  const semRede = page.locator(".cel-pag .cel-sem-conexao");
  await page.getByTestId("agenda-mais").click();
  await page.getByRole("button", { name: "Retornos em aberto" }).click(); // carrega a tela antes de cortar a rede
  await expect(page.getByRole("heading", { level: 1, name: "Retornos" })).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByTestId("agenda-anterior")).toBeVisible();
  await page.context().setOffline(true);
  await page.getByTestId("agenda-anterior").click();
  await expect(semRede).toBeVisible();
  await expect(semRede.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
  await expect(page.getByTestId("agenda-vazio")).toHaveCount(0);
  await page.getByTestId("agenda-mais").click();
  await page.getByRole("button", { name: "Tarefas em aberto" }).click();
  await expect(semRede).toBeVisible();
  await expect(page.getByText("Nenhuma tarefa em aberto")).toHaveCount(0);
  await page.context().setOffline(false);
  await expect(semRede).toHaveCount(0);

  await page.goto("/agenda/tarefas");
  await expect(page.getByRole("heading", { level: 1, name: "Tarefas" })).toBeVisible();
  await expect(page.locator(".top.cs-topo")).toBeHidden();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: 44 });

  await page.goto("/agenda/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações da agenda" })).toBeVisible();
  await expect(page.getByTestId("agenda-prefs-salvar")).toBeVisible();
  await semRolagemLateral(page);
});

test("notificações no celular: por dia, filtros em folha e um toque abre o registro; assistente e ajuda em tela cheia", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = `cel18.avisos.${run}.${info.project.name}@nitrous.test`;
  const c = await empresa(request, "Avisos Celular", email);
  const produto = await cruzaMinimo(c, "Detergente do Celular");
  await cruzaMinimo(c, "Sabão do Celular");
  await esperaAvisos(c, 2);
  await entrar(page, email, { exato: true, titulo: "Dona" });

  await page.goto("/notificacoes");
  await expect(page.getByRole("heading", { level: 1, name: "Notificações" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 2, name: "Hoje" })).toBeVisible();
  await expect(page.getByTestId("notif-aviso")).toHaveCount(2);
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: 44 });

  await page.getByRole("button", { name: "Filtros" }).click();
  const folha = page.getByRole("dialog", { name: "Filtrar avisos" });
  await folha.getByLabel("Categoria").selectOption("fiscal");
  await folha.getByRole("button", { name: /^Exibir|^Aplicar/ }).click();
  await expect(page.getByText("Nenhum aviso com esses filtros")).toBeVisible();
  await page.getByRole("button", { name: "Filtros (1)" }).click();
  await folha.getByRole("button", { name: "Limpar" }).click();
  await folha.getByRole("button", { name: /^Exibir|^Aplicar/ }).click();
  await expect(page.getByTestId("notif-aviso")).toHaveCount(2);

  // sem conexão o filtro novo não mostra a lista antiga nem o vazio
  await page.context().setOffline(true);
  await page.getByTestId("notif-nao-lidas").click();
  await expect(page.locator(".cel-pag .cel-sem-conexao")).toBeVisible();
  await expect(page.getByTestId("notif-aviso")).toHaveCount(0);
  await page.context().setOffline(false);
  await expect(page.getByTestId("notif-aviso")).toHaveCount(2);
  await page.getByTestId("notif-nao-lidas").click();

  await page.getByTestId("notif-mais").click();
  await expect(page.getByTestId("notif-marcar-todas")).toBeEnabled();
  await expect(page.getByTestId("notif-comunicados")).toBeVisible();
  await page.keyboard.press("Escape");

  await page.getByTestId("notif-aviso").filter({ hasText: "Detergente do Celular" }).click();
  await expect(page).toHaveURL(new RegExp(`/itens/produtos/${produto}`));
  await expect.poll(async () => (await (await request.get(base + "/v1/notificacoes/nao-lidas", { headers: c.h })).json()).nao_lidas).toBe(1);

  // o Assistente abre em tela cheia, com «voltar»; nada é enviado à IA
  await page.goto("/");
  await page.getByTestId("assistente-ia").click();
  const assistente = page.getByTestId("assistente-cheia");
  await expect(assistente).toBeVisible();
  await expect(assistente.getByLabel("Mensagem para o Assistente")).toBeVisible();
  const voltar = assistente.getByRole("button", { name: "Fechar o Assistente" });
  expect((await voltar.boundingBox())!.x).toBeLessThan(60);
  await semRolagemLateral(page);
  await voltar.click();
  await expect(assistente).toHaveCount(0);

  await abrirContaNoToque(page);
  await page.getByTestId("gaveta-ajuda").click();
  const fecharAjuda = page.getByRole("button", { name: "Fechar ajuda" });
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
  expect((await fecharAjuda.boundingBox())!.x).toBeLessThan(60);
  await semRolagemLateral(page);
  await fecharAjuda.click();
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toHaveCount(0);
});

test("agenda no celular do vendedor: só o botão flutuante cria o item e abre o formulário", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const admin = emailUnico("cel18.vende.admin", info);
  const vendedor = emailUnico("cel18.vende", info);
  await cadastrarEmpresa(page, `Agenda do Vendedor ${info.project.name} ${run}`, admin, { nome: "Admin Vendedor" });
  const { cabecalho: headers } = await apiLogada(page.request, admin);
  const loja = (await (await page.request.get("/v1/lojas", { headers })).json())[0].id;
  const grupo = await (await page.request.post("/v1/grupos-acesso", { headers, data: { nome: "Vendedor com agenda", permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "agenda.ver", "agenda.editar"] } })).json();
  const f = await page.request.post("/v1/funcionarios", { headers, data: { nome: "Pessoa Vendedora", email: vendedor, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
  expect(f.ok(), await f.text()).toBeTruthy();
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, vendedor, { aguardarSaida: true });

  // um item no dia fixo, para o estado vazio (que tem o próprio «Novo item») não aparecer
  const minha = await apiLogada(page.request, vendedor);
  const r = await page.request.post("/v1/agenda/itens", { headers: minha.cabecalho, data: { tipo: "compromisso", titulo: `Visita ${run}`, inicio: `${DIA}T10:00:00-03:00`, descricao: "", local: "", dia_todo: false, visibilidade: "equipe" } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto(`/agenda?item=${(await r.json()).id}`);
  await fecharDetalhe(page);
  await expect(page.getByTestId("agenda-item")).toHaveCount(1);

  await expect(barraCelular(page).locator(".cel-lugar-nome").filter({ hasText: "Vender" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Novo item" }).or(page.getByRole("link", { name: "Novo item" })).filter({ visible: true })).toHaveCount(1);
  await page.getByTestId("agenda-fab").click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
});
