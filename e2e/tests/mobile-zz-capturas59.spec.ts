// TEMPORÁRIO (não entra no repositório): captura todas as telas do Modo vendedor por endereço direto, anota o que a guarda de
// layout acha e reprova de propósito no fim, para o espelho publicar o relatório com as imagens.
import { expect, request as playwrightRequest, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailsUnicos, SENHA, entrar } from "./helpers/empresa";
import { aplicarTema, medirLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { hoje } from "./datas";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";
// data-real-arquivo: preparo de dados do dia do servidor, só para capturas

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

test("capturas do Modo vendedor", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(600_000));
  const emails = emailsUnicos("cap59", info);
  const ctx = await contextoDoPerfil(browser, info, { permissions: ["geolocation"], geolocation: { latitude: -12.97, longitude: -38.5, accuracy: 10 } });
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  const page: Page = await ctx.newPage();
  const req = await playwrightRequest.newContext({ baseURL: info.project.use.baseURL });
  await cadastrarEmpresa(page, `Capturas ${Date.now().toString(36)} ${info.project.name}`, emails("admin"), { nome: "Admin Capturas" });
  const a = await apiLogada(req, emails("admin"), { senha: SENHA, verificarGet: true });
  const cru = a.post;
  a.post = async (p: string, d?: unknown) => cru(p, d).catch((e: Error) => { throw new Error(`POST ${p}: ${e.message}`); });
  const loja = (await a.get("/lojas"))[0].id as string;
  const tabela = ((await a.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await a.post("/produtos", { nome: "Água Mineral Fonte Clara 500 ml (12 un)", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "500" }] })).id as string;
  for (const nome of ["Amaciante Concentrado Brisa Suave 2 L", "Sabão em Pó Lume Multiação 800 g", "Detergente Neutro Cristal 500 ml"]) await a.post("/produtos", { nome, custo: "3,00", precos: [{ tabela_id: tabela, valor: "15.60" }], lojas: [{ loja_id: loja, atual: "1250" }] });
  const formas = (await a.get("/formas-pagamento")) as { id: string }[];
  const grupo = (await a.post("/grupos-acesso", { nome: "Vendedores Capturas", permissoes: ["rotas.visitar", "agenda.ver", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "vendas.entregas.ver", "vendas.entregas.criar", "vendas.entregas.editar", "precos.concorrentes.ver", "precos.concorrentes.criar", "estoque.contagens.contar", "prospeccao.ver", "prospeccao.editar", "relatorios.custos.ver"] })).id as string;
  const vend = (await a.post("/funcionarios", { nome: "Joana Vendedora", email: emails("joana"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
  const cli = (await a.post("/clientes", { tipo_pessoa: "PF", nome: "Conveniência Posto Norte Ltda", documento: "86288366757", vendedor_id: vend, enderecos: [{ principal: true, logradouro: "Avenida Norte", numero: "900", bairro: "Brotas", cidade: "Salvador", uf: "BA" }] })).id as string;
  const venda = async () => (await a.post("/vendas", { cliente_id: cli, vendedor_id: vend, data: hoje(), itens: [{ item_id: item, quantidade: "24" }], parcelas: [{ vencimento: hoje(), valor: "240,00", forma_id: formas[0]!.id }] })).id as string;
  await venda();
  const v2 = await venda();
  const conta = (await a.post("/financeiro/contas-bancarias", { nome: "Caixa Joana", saldo_inicial: "0" })).id as string;
  const sit = (await a.post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
  await a.put("/entregas/config", { situacao_entregue_id: sit, entregadores: [{ funcionario_id: vend, conta_id: conta }] });
  const carga = (await a.post("/entregas", { entregador_id: vend, paradas: [{ pedido_id: v2, receber: true }] })).id as string;
  await a.post("/crm-campo/execucao/campanhas", { nome: "Café", itens: [{ tipo: "presenca", texto: "Café Alvorada na gôndola" }, { tipo: "preco", texto: "Preço do café concorrente" }, { tipo: "sim_nao", texto: "Concorrente em promoção?", obrigatorio: true }] });
  await a.post("/rotas-visita", { vendedor_id: vend, data: hoje(), nome: "Brotas", paradas: [{ cliente_id: cli }] });
  await a.post("/crm-campo/oportunidades", { titulo: "Contrato quinzenal", vendedor_id: vend, cliente_id: cli, valor: "4150" });

  await ctx.clearCookies();
  await entrar(page, emails("joana"), { aguardarSaida: true });

  const achados: string[] = [];
  const foto = async (nome: string) => {
    await expect(page.locator(".spinner")).toHaveCount(0, { timeout: 6000 }).catch(() => undefined);
    await assentar(page);
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await info.attach(`${info.project.name}__${nome}__${tema}`, { body: await page.screenshot({ fullPage: false }), contentType: "image/png" });
    }
    await aplicarTema(page, "light");
    for (const p of await medirLayout(page, { navegacao: ".nada", minimo: 0 })) achados.push(`${nome}: ${p}`);
  };
  const passo = async (nome: string, fn: () => Promise<void>) => {
    try {
      await fn();
      await foto(nome);
    } catch (e) {
      achados.push(`${nome}: NÃO CAPTURADA ${(e as Error).message.split("\n")[0]}`);
    }
  };
  const clicar = (id: string) => page.getByTestId(id).first().click({ timeout: 8000 });
  const ir = async (url: string) => {
    await page.goto(url);
    await page.locator(".campo main").first().waitFor({ timeout: 8000 });
  };
  const rolarFim = () => page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));

  await passo("01-entregas", () => ir("/campo/entregas"));
  await passo("02-carga-separar", () => ir(`/campo/entregas/${carga}`));
  await passo("03-carga-rota", async () => { await clicar("separar-papel"); await page.getByRole("button", { name: "Marcar tudo e ir para a rota" }).click(); await clicar("rota-sair"); });
  await passo("04-parada", () => clicar("parada-cheguei"));
  await passo("05-parada-falhou", () => clicar("parada-falhou"));
  await passo("06-execucao", async () => { await ir("/campo/rota"); await ir(`/campo/execucao/${cli}`); await page.getByTestId("ex-checklist").waitFor({ timeout: 8000 }); await page.getByTestId("ex-foto-input").setInputFiles({ name: "g.png", mimeType: "image/png", buffer: PNG }); });
  await passo("07-execucao-fim", rolarFim);
  await passo("08-rota", () => ir("/campo/rota"));
  await passo("09-checkin", () => clicar("campo-parada-checkin"));
  await passo("10-cliente-360", async () => { await ir("/campo/rota"); await clicar("campo-parada-360"); });
  await passo("11-oportunidade-nova", () => clicar("crm-360-oportunidade"));
  await passo("12-hoje", () => ir("/campo/hoje"));
  await passo("13-metas", () => ir("/campo/metas"));
  await passo("14-oportunidades", () => ir("/campo/oportunidades"));
  await passo("15-op-nova", () => clicar("op-nova"));
  await passo("16-precos", () => ir("/campo/precos"));
  await passo("17-preco-item", () => ir(`/campo/precos/${item}`));
  await passo("18-catalogo", () => ir("/campo"));
  await passo("19-mais", () => clicar("campo-mais"));
  await passo("20-pedido", () => ir("/campo/pedido"));
  await passo("21-revisar", () => ir("/campo/revisar"));
  await passo("22-pedidos", () => ir("/campo/rascunhos"));
  await passo("23-sugestao", () => ir("/campo/sugestao"));
  await passo("24-contagem", () => ir("/campo/contagem"));
  await passo("25-prospeccao", () => ir("/campo/prospeccao"));
  await passo("26-prospeccao-nova", () => page.getByRole("button", { name: "Nova prospecção" }).click({ timeout: 8000 }));
  await passo("27-checkout", async () => { await ir("/campo/rota"); await clicar("campo-parada-checkin"); await clicar("campo-checkin-sem-pedido"); await clicar("campo-checkin-registrar"); });

  await info.attach(`${info.project.name}__achados`, { body: achados.join("\n"), contentType: "text/plain" });
  console.log(`ACHADOS ${info.project.name}\n${achados.join("\n")}\nFIM ACHADOS`);
  await ctx.close();
  expect(true, "reprova de propósito para publicar o relatório").toBe(false);
});
