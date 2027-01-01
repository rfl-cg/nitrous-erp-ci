import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { emailsPara, mensagemDoEmail } from "./helpers/mailpit";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { empresaPorApi } from "./helpers/api-empresa";
import { noCelular } from "./helpers/relatorios";

// REL-01: relatórios agendados por e-mail, no computador e em todos os perfis de toque (a regra é a janela e o toque, não o nome do perfil).
// O e-mail vai para o Mailpit (@nitrous.test): nada sai para fora.

const run = Date.now().toString(36);
const NAV = ".top, .gv, .toolbar, .page-head";

test.describe.serial("Relatórios agendados", () => {
  let ctx: BrowserContext;
  let page: Page;
  let info: TestInfo;
  let colega = "";
  let sufixo = "";
  const nome = () => `Clientes da semana ${sufixo}`;

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    sufixo = `${testInfo.project.name}.${run}`;
    const admin = `relag.${sufixo}@nitrous.test`;
    colega = `relag.colega.${sufixo}@nitrous.test`;
    await cadastrarEmpresa(page, `Relatorios Agendados ${sufixo}`, admin, { nome: "Admin Agenda" });
    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const c = await page.request.post("/v1/clientes", {
      headers: h,
      data: { tipo_pessoa: "PF", nome: "Cliente Agendado", documento: "52998224725", email: `cli.${sufixo}@nitrous.test`, enderecos: [{ cep: "44001000", logradouro: "Rua A", numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }] },
    });
    expect(c.ok(), await c.text()).toBeTruthy();
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Colegas", permissoes: ["relatorios.cadastros.ver", "cadastros.clientes.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Carla Colega", email: colega, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx?.close();
  });

  test("agenda o envio do relatório de Clientes, em PDF, toda segunda às 08:00", async () => {
    await page.goto("/relatorios/cadastros/clientes");
    await expect(page.getByTestId("rel-total")).toContainText("1 resultado");
    await page.getByTestId("rel-agendar").click();
    const form = page.getByTestId("agendar-envio");
    await expect(form).toBeVisible();
    await expect(page.getByTestId("agendar-salvar")).toBeDisabled(); // sem destinatário não agenda
    await page.getByTestId("agendar-nome").fill(nome());
    await page.getByTestId("agendar-formato").selectOption("pdf");
    await page.getByTestId("agendar-frequencia").selectOption("semanal");
    await page.getByTestId("agendar-dia-semana").selectOption("1");
    await page.getByTestId("agendar-hora").fill("08:00");
    await page.getByTestId(`agendar-dest-${colega}`).check();
    await expect(page.getByTestId("agendar-contador")).toBeDisabled(); // sem e-mail do contador cadastrado
    await verificaLayout(page, { navegacao: NAV, minimo: perfil(info).toque ? 44 : 0 }); // 44 px só no toque
    await page.getByTestId("agendar-salvar").click();
    await expect(page.getByText("Envio agendado")).toBeVisible();
    await expect(form).toBeHidden();
  });

  test("a lista mostra o envio; «Enviar agora» manda o e-mail com o PDF em anexo e o histórico registra", async () => {
    await page.goto("/relatorios");
    await page.getByTestId("hub-agendados").click();
    await expect(page).toHaveURL(/\/relatorios\/agendados$/);
    const cartao = page.getByTestId("agendado").filter({ hasText: nome() });
    await expect(cartao).toContainText("PDF");
    await expect(cartao).toContainText("Segunda-feira às 08:00");
    await expect(cartao).toContainText("Carla Colega");
    await expect(cartao).toContainText("Próximo envio");
    await verificaLayout(page, { navegacao: NAV, minimo: perfil(info).toque ? 44 : 0 }); // 44 px só no toque
    await cartao.getByTestId("agendado-enviar-agora").click();
    // no celular o envio imediato pergunta antes
    if (noCelular(page)) await page.getByRole("button", { name: "Enviar", exact: true }).click();
    await expect(cartao).toContainText(/Enviado/);
    if (/em parte/.test(await cartao.innerText())) { // diagnóstico: mostra o aviso do histórico em vez de só «não achou Enviado»
      await cartao.getByTestId("agendado-historico-abrir").click();
      throw new Error("envio parcial: " + (await page.getByTestId("agendado-historico").innerText()));
    }
    await expect(page.getByText("Enviado", { exact: true }).first()).toBeVisible();
    await expect.poll(async () => (await emailsPara(page.request, colega)).filter((m) => m.Subject.includes(nome())).length, { timeout: 15_000 }).toBe(1);
    const msg = (await emailsPara(page.request, colega)).find((m) => m.Subject.includes(nome()))!;
    const detalhe = await mensagemDoEmail(page.request, msg.ID);
    expect(detalhe.Attachments.map((a) => a.FileName).join()).toMatch(/relatorio-clientes-.*\.pdf/);
    await cartao.getByTestId("agendado-historico-abrir").click();
    const hist = page.getByTestId("agendado-historico");
    await expect(hist.getByTestId("agendado-execucao")).toHaveCount(1);
    await expect(hist.getByTestId("agendado-execucao").first()).toHaveAttribute("data-status", "ok");
    await expect(hist).toContainText("enviado agora");
    await verificaLayout(page, { navegacao: NAV, minimo: perfil(info).toque ? 44 : 0 }); // 44 px só no toque
    await page.keyboard.press("Escape");
    await expect(hist).toBeHidden();
  });

  test("pausa, retoma, edita e apaga", async () => {
    await page.goto("/relatorios/agendados");
    const cartao = page.getByTestId("agendado").filter({ hasText: nome() });
    await cartao.getByTestId("agendado-pausar").click();
    await expect(cartao).toContainText("Pausado");
    await expect(cartao).not.toContainText("Próximo envio");
    await cartao.getByTestId("agendado-pausar").click();
    await expect(cartao).toContainText("Próximo envio");
    await cartao.getByTestId("agendado-editar").click();
    await expect(page.getByTestId("agendar-nome")).toHaveValue(nome());
    await page.getByTestId("agendar-frequencia").selectOption("mensal");
    await page.getByTestId("agendar-dia-mes").fill("15");
    await page.getByTestId("agendar-salvar").click();
    await expect(page.getByTestId("agendado").filter({ hasText: nome() })).toContainText("Todo dia 15 às 08:00");
    await page.getByTestId("agendado").filter({ hasText: nome() }).getByTestId("agendado-apagar").click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByTestId("agendado").filter({ hasText: nome() })).toHaveCount(0);
    await expect(page.getByText("Nenhum envio agendado")).toBeVisible();
  });

  test("o Painel também agenda, pelo layout salvo em «Meus layouts»", async () => {
    await page.goto("/painel"); // no celular o painel completo (CEL-03); nos demais, é o mesmo Painel do Início
    const botao = page.getByTestId("painel-agendar");
    await expect(botao).toBeVisible();
    // o layout de entrada é um modelo: precisa estar salvo em «Meus layouts» para agendar
    await expect(botao).toBeDisabled();
    const r = await page.request.post("/v1/auth/login", { data: { email: `relag.${sufixo}@nitrous.test`, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const l = await page.request.post("/v1/painel/layouts", { headers: h, data: { nome: "Meu painel", padrao: true, itens: [{ uid: "a1", tipo: "kpi_faturamento", tamanho: "S", opcoes: {} }] } });
    expect(l.ok(), await l.text()).toBeTruthy();
    await page.reload();
    await expect(botao).toBeEnabled();
    await botao.click();
    await expect(page.getByTestId("agendar-envio")).toBeVisible();
    await page.getByTestId("agendar-nome").fill(`Painel ${sufixo}`);
    await page.getByTestId("agendar-formato").selectOption("csv");
    await page.getByTestId("agendar-frequencia").selectOption("diario");
    await page.getByTestId(`agendar-dest-${colega}`).check();
    await page.getByTestId("agendar-salvar").click();
    await expect(page.getByText("Envio agendado")).toBeVisible();
    await page.goto("/relatorios/agendados");
    await expect(page.getByTestId("agendado").filter({ hasText: `Painel ${sufixo}` })).toContainText("Todo dia às 08:00");
    // limpa para não deixar envio diário real para trás
    await page.getByTestId("agendado").filter({ hasText: `Painel ${sufixo}` }).getByTestId("agendado-apagar").click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByTestId("agendado")).toHaveCount(0);
  });

  test("editar um envio cuja loja foi inativada deixa escolher outra ali mesmo", async () => {
    const admin = `relag.${sufixo}@nitrous.test`;
    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const filial = await page.request.post("/v1/lojas", { headers: h, data: { nome: "Filial do envio" } });
    expect(filial.ok(), await filial.text()).toBeTruthy();
    const filialId = (await filial.json()).id as string;
    const eu = (await (await page.request.get("/v1/relatorios-agendados/opcoes", { headers: h })).json()).usuarios.find((u: { email: string }) => u.email === admin).id as string;
    const envio = `Vendas da filial ${sufixo}`;
    const criado = await page.request.post("/v1/relatorios-agendados", {
      headers: h,
      data: { nome: envio, origem: "relatorio", relatorio_id: "vendas", formato: "csv", frequencia: "diario", hora: "08:00", destinatarios: [eu], enviar_contador: false, filtros: { loja_id: filialId } },
    });
    expect(criado.ok(), await criado.text()).toBeTruthy();
    const fechada = await page.request.put(`/v1/lojas/${filialId}`, { headers: h, data: { nome: "Filial do envio", ativo: false } });
    expect(fechada.ok(), await fechada.text()).toBeTruthy();

    await page.goto("/relatorios/agendados");
    const cartao = page.getByTestId("agendado").filter({ hasText: envio });
    await cartao.getByTestId("agendado-editar").click();
    await expect(page.getByTestId("agendar-loja")).toHaveCount(0); // só aparece quando a loja guardada é recusada
    await page.getByTestId("agendar-salvar").click();
    const loja = page.getByTestId("agendar-loja");
    await expect(loja).toBeVisible();
    await expect(page.getByTestId("agendar-envio")).toContainText("Esta loja não está disponível");
    await verificaLayout(page, { navegacao: NAV, minimo: perfil(info).toque ? 44 : 0 }); // 44 px só no toque
    await loja.selectOption("todas");
    await page.getByTestId("agendar-salvar").click();
    await expect(page.getByText("Agendamento atualizado")).toBeVisible();
    await expect(page.getByTestId("agendar-envio")).toBeHidden();
    // limpa para não deixar envio diário real para trás
    await cartao.getByTestId("agendado-apagar").click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByTestId("agendado")).toHaveCount(0);
  });
});

test("editar um envio ordenado por uma coluna que o perfil deixou de mostrar tira a ordenação e avisa", async ({ page, request }, info) => {
  const { cabecalho, get, post } = await empresaPorApi(request, { prefixo: "relag.ord", empresa: "Ordem Oculta E2E", nome: "Admin Ordem" }, info);
  const comCusto = ["relatorios.vendas.ver", "relatorios.custos.ver", "vendas.vendas.ver", "cadastros.clientes.ver"];
  const grupo = await post("/grupos-acesso", { nome: "Ordem oculta", permissoes: comCusto });
  const lojas = await get("/lojas");
  const email = emailUnico("relag.ord.dono", info);
  await post("/funcionarios", { nome: "Dora Ordem", email, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const dona = await apiLogada(request, email);
  const eu = (await dona.get("/relatorios-agendados/opcoes")).usuarios.find((u: { email: string }) => u.email === email).id;
  await dona.post("/relatorios-agendados", { nome: "Vendas por custo", origem: "relatorio", relatorio_id: "vendas", formato: "csv", frequencia: "diario", hora: "08:00", destinatarios: [eu], enviar_contador: false, filtros: {}, colunas: ["cliente", "valor"], sort: "custo" });
  const tirou = await request.put(`/v1/grupos-acesso/${grupo.id}`, { headers: cabecalho, data: { nome: "Ordem oculta", permissoes: comCusto.filter((x) => x !== "relatorios.custos.ver") } });
  expect(tirou.ok(), await tirou.text()).toBeTruthy();

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/relatorios/agendados");
  await page.getByTestId("agendado").getByTestId("agendado-editar").click();
  await page.getByTestId("agendar-salvar").click();
  await expect(page.getByText("A ordenação por uma coluna que o seu perfil não exibe foi removida.")).toBeVisible();
  await expect(page.getByTestId("agendar-envio")).toBeHidden();
  // limpa para não deixar envio diário real para trás
  await page.getByTestId("agendado").getByTestId("agendado-apagar").click();
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(page.getByTestId("agendado")).toHaveCount(0);
});
