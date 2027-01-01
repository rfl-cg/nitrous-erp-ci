import { confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { sqlNoBanco } from "./helpers/banco";
import { conferirAlturaDeToque, semRolagemLateral, verificarTelaResponsiva } from "./helpers/layout";

// PERM-06: a coluna «Alcance» (escopo de registro) do editor de grupos. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga
// todos): em qualquer aparelho o alcance se escolhe tocando num botão, sem passar o mouse, e o botão tem 44 px quando o aparelho é de toque.

type RegraApi = { dominio: string; operacao: string; nivel: string };
type DominioApi = { dominio: string; niveis: string[]; operacoes: { operacao: string; padrao: string }[] };

const DOMINIOS = ["clientes", "orcamentos", "vendas", "devolucoes", "receber", "comissoes", "metas", "agenda", "entregas", "visitas", "prospeccao", "carteira_crm", "compras", "cotacoes"];

test("grupos: alcance dos registros pela tela e pela API", async ({ page, request }, info) => {
  const { email, get, post, resposta } = await empresaPorApi(request, { prefixo: "alcance", empresa: "Alcance E2E", nome: "Operador Alcance", base }, info);

  // o catálogo traz os 14 domínios do §9.1, com os níveis e o padrão de hoje; comissões, metas, agenda, entregas, visitas e CRM vão até «loja»
  const catalogo = (await get("/acesso/escopos")) as DominioApi[];
  expect(catalogo.map((d) => d.dominio)).toEqual(DOMINIOS);
  const por = (d: string) => catalogo.find((x) => x.dominio === d)!;
  expect(por("clientes").niveis).toEqual(["proprio", "equipe", "loja", "empresa"]);
  for (const d of ["comissoes", "metas", "agenda", "entregas", "visitas", "carteira_crm"]) expect(por(d).niveis, d).toEqual(["proprio", "equipe", "loja"]);
  expect(por("comissoes").operacoes[0].padrao).toBe("proprio"); // sem vendas.comissoes.todos, só a própria comissão (regra de hoje)
  expect(por("entregas").operacoes.map((o) => o.operacao)).toEqual(["ver", "editar"]);

  const grupo = (await post("/grupos-acesso", { nome: "Vendedor alcance", permissoes: ["cadastros.clientes.ver"] })) as { id: string };
  const regras = async () => ((await get(`/grupos-acesso/${grupo.id}/escopos`)) as { regras: RegraApi[] }).regras;
  expect(await regras()).toEqual([]);

  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("row").filter({ hasText: "Vendedor alcance" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Vendedor alcance" })).getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  const alcance = modal.getByTestId("grupo-alcance");
  await alcance.scrollIntoViewIfNeeded();
  await expect(alcance.getByRole("heading", { name: "Alcance dos registros" })).toBeVisible();
  for (const d of DOMINIOS) await expect(alcance.getByTestId(`alcance-linha-${d}`)).toBeVisible();
  // tudo começa no padrão
  await expect(alcance.getByTestId("alcance-clientes-ver-padrao")).toHaveAttribute("aria-pressed", "true");
  // domínios que só vão até «loja» não oferecem «Todos»
  await expect(alcance.getByTestId("alcance-comissoes-ver-empresa")).toHaveCount(0);
  await expect(alcance.getByTestId("alcance-clientes-ver-empresa")).toHaveCount(1);

  // em aparelho de toque o botão tem 44 px (regra 12)
  const toque = await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches);
  const caixa = await alcance.getByTestId("alcance-clientes-ver-proprio").boundingBox();
  if (toque) conferirAlturaDeToque(caixa!.height);

  // escolher: clientes «Meus» para ver e «Loja» para editar, comissões «Equipe», entregas operar «Loja»
  await alcance.getByTestId("alcance-clientes-ver-proprio").click();
  await alcance.getByTestId("alcance-clientes-editar-loja").click();
  await alcance.getByTestId("alcance-comissoes-ver-equipe").click();
  await alcance.getByTestId("alcance-entregas-editar-loja").click();
  await expect(alcance.getByTestId("alcance-clientes-ver-proprio")).toHaveAttribute("aria-pressed", "true");
  await expect(alcance.getByTestId("alcance-clientes-ver-padrao")).toHaveAttribute("aria-pressed", "false");
  expect(await modal.evaluate((el) => el.querySelector(".modal-body")!.scrollWidth <= el.querySelector(".modal-body")!.clientWidth)).toBe(true);

  const salvo = page.waitForResponse((r) => new RegExp(`/v1/grupos-acesso/${grupo.id}/escopos$`).test(r.url()) && r.request().method() === "PUT");
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  expect((await salvo).status()).toBe(200);
  await expect(modal).toBeHidden();
  const gravadas = await regras();
  expect(gravadas).toContainEqual({ dominio: "clientes", operacao: "ver", nivel: "proprio" });
  expect(gravadas).toContainEqual({ dominio: "clientes", operacao: "editar", nivel: "loja" });
  expect(gravadas).toContainEqual({ dominio: "comissoes", operacao: "ver", nivel: "equipe" });
  expect(gravadas).toContainEqual({ dominio: "entregas", operacao: "editar", nivel: "loja" });
  expect(gravadas).toHaveLength(4);

  // reabrir mostra o que foi gravado; voltar ao «Padrão» tira a regra
  await page.getByRole("row").filter({ hasText: "Vendedor alcance" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Vendedor alcance" })).getByRole("button", { name: "Editar" }).click();
  await expect(alcance.getByTestId("alcance-clientes-ver-proprio")).toHaveAttribute("aria-pressed", "true");
  await expect(alcance.getByTestId("alcance-entregas-editar-loja")).toHaveAttribute("aria-pressed", "true");
  await alcance.getByTestId("alcance-clientes-ver-padrao").click();
  await alcance.getByTestId("alcance-clientes-editar-padrao").click();
  const salvo2 = page.waitForResponse((r) => new RegExp(`/v1/grupos-acesso/${grupo.id}/escopos$`).test(r.url()) && r.request().method() === "PUT");
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  expect((await salvo2).status()).toBe(200);
  await expect(modal).toBeHidden();
  expect((await regras()).map((r) => r.dominio).sort()).toEqual(["comissoes", "entregas"]);
  await semRolagemLateral(page);

  // a API recusa o que o catálogo não oferece: «Todos» em comissões, domínio desconhecido, operação que o domínio não tem
  for (const regra of [
    { dominio: "comissoes", operacao: "ver", nivel: "empresa" },
    { dominio: "inexistente", operacao: "ver", nivel: "loja" },
    { dominio: "comissoes", operacao: "editar", nivel: "loja" },
  ]) {
    const r = await resposta("PUT", `/grupos-acesso/${grupo.id}/escopos`, { regras: [regra] });
    expect(r.status(), JSON.stringify(regra)).toBe(422);
  }
  // o grupo de acesso total não tem escopo para configurar
  const grupos = (await get("/grupos-acesso")) as { id: string; sistema: boolean }[];
  const sistema = grupos.find((g) => g.sistema)!;
  expect((await resposta("GET", `/grupos-acesso/${sistema.id}/escopos`)).status()).toBe(409);
});

// PERM-08: a aba «Limites» dos grupos de acesso (docs/modulos/permissoes-v2.md §5.4 e §10). O modo do motor por módulo só se liga no banco, então
// aqui se prova a tela, a API que ela chama e o que fica gravado; a álgebra, o modo ativo e a equivalência com a regra de hoje ficam nos
// testes Go (acesso_perm08_test.go). Tudo se faz tocando, e o botão de salvar tem 44 px nos aparelhos de toque.

type CatalogoLimiteApi = { chave: string; editavel: boolean; aplicada: boolean; legado?: string };
type LimitesApi = { limites: { chave: string; papel_regra: string; livre_ate: string | null; teto: string | null; legado: boolean }[] };
const DESCONTO = "vendas.desconto_pedido_pct";
const COMPRA = "compras.valor";

test("grupos: aba Limites pela tela e pela API", async ({ page, request }, info) => {
  const { email, get, post, resposta } = await empresaPorApi(request, { prefixo: "limites", empresa: "Limites E2E", nome: "Gestora Limites", base }, info);

  // o editor grava exatamente o que o sistema confere: hoje todo limite do catálogo é aplicado, e o que estiver fora dele é recusado
  const catalogo = (await get("/acesso/limites/catalogo")) as CatalogoLimiteApi[];
  expect(catalogo.find((c) => c.chave === DESCONTO)).toMatchObject({ editavel: true, aplicada: true });
  expect(catalogo.filter((c) => c.editavel).map((c) => c.chave)).toContain("compras.valor");
  expect(catalogo.filter((c) => c.editavel !== c.aplicada)).toEqual([]);
  expect(catalogo.filter((c) => c.editavel).map((c) => c.chave)).toEqual(expect.arrayContaining(["financeiro.pagamentos_dia_valor", "compras.mensal_valor", "ia.gasto_dia"]));

  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  const grupo = (await post("/grupos-acesso", { nome: "Vendedor limites", permissoes: ["cadastros.clientes.ver"] })) as { id: string };
  const emailPessoa = emailUnico("pessoa-limites", info);
  await post("/funcionarios", { nome: "Pessoa Limites", email: emailPessoa, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoas = (await get("/acesso/pessoas")) as { id: string; email: string }[];
  const pessoa = pessoas.find((p) => p.email === emailPessoa)!;
  const eu = pessoas.find((p) => p.email === email)!;
  const lidos = async (query: string) => ((await get(`/acesso/limites?${query}`)) as LimitesApi).limites;
  const num = (v: string | null) => (v === null ? null : Number(v));

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  const toque = await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches);
  await page.getByRole("tab", { name: "Limites" }).click();
  const aba = page.getByTestId("acesso-limites");
  await expect(aba).toBeVisible();

  // empresa: o padrão de desconto (livre 5 %, teto 15 %); a alçada vem do cadastro de origem e fica só para leitura
  const padrao = aba.getByTestId(`lim-linha-${DESCONTO}-padrao`);
  await padrao.getByTestId(`lim-livre-${DESCONTO}-padrao`).fill("5");
  await padrao.getByTestId(`lim-teto-${DESCONTO}-padrao`).fill("15");
  await expect(aba.getByTestId(`lim-legado-${COMPRA}-padrao`)).toBeVisible();
  await expect(aba.getByTestId(`lim-livre-${COMPRA}-padrao`)).toBeDisabled();
  const salvar = aba.getByTestId("lim-salvar");
  if (toque) conferirAlturaDeToque((await salvar.boundingBox())!.height);
  const salvo = page.waitForResponse((r) => r.url().endsWith("/v1/acesso/limites") && r.request().method() === "PUT");
  await salvar.click();
  await confirmarNoCelular(page, "Alterar limites");
  expect((await salvo).status()).toBe(200);
  const empresa = (await lidos("sujeito_tipo=empresa")).find((l) => l.chave === DESCONTO && l.papel_regra === "padrao")!;
  expect([num(empresa.livre_ate), num(empresa.teto)]).toEqual([5, 15]);
  await semRolagemLateral(page);

  // faixa invertida: a tela mostra o erro na linha e nada muda no servidor
  await padrao.getByTestId(`lim-livre-${DESCONTO}-padrao`).fill("30");
  await padrao.getByTestId(`lim-teto-${DESCONTO}-padrao`).fill("10");
  const recusado = page.waitForResponse((r) => r.url().endsWith("/v1/acesso/limites") && r.request().method() === "PUT");
  await salvar.click();
  await confirmarNoCelular(page, "Alterar limites");
  expect((await recusado).status()).toBe(422);
  await expect(padrao.locator(".has-error, [role=alert]").first()).toBeVisible();
  const intacto = (await lidos("sujeito_tipo=empresa")).find((l) => l.chave === DESCONTO && l.papel_regra === "padrao")!;
  expect([num(intacto.livre_ate), num(intacto.teto)]).toEqual([5, 15]);

  // pessoa: o desconto máximo dela vem do cadastro do funcionário (só leitura); o valor de compra se grava aqui, e a visão efetiva mostra o que vale
  // hoje (módulo em compat), o que foi configurado e a origem de cada número
  await aba.getByTestId("lim-tipo-usuario").click();
  await aba.getByTestId("lim-sujeito").selectOption(pessoa.id);
  await expect(aba.getByTestId(`lim-legado-${DESCONTO}-valor`)).toBeVisible();
  await expect(aba.getByTestId(`lim-livre-${DESCONTO}-valor`)).toBeDisabled();
  const linha = aba.getByTestId(`lim-linha-${COMPRA}-valor`);
  await linha.getByTestId(`lim-livre-${COMPRA}-valor`).fill("1000");
  await linha.getByTestId(`lim-teto-${COMPRA}-valor`).fill("3000");
  const salvoPessoa = page.waitForResponse((r) => r.url().endsWith("/v1/acesso/limites") && r.request().method() === "PUT");
  await aba.getByTestId("lim-salvar").click();
  await confirmarNoCelular(page, "Alterar limites");
  expect((await salvoPessoa).status()).toBe(200);
  const daPessoa = (await lidos(`sujeito_tipo=usuario&sujeito_id=${pessoa.id}`)).find((l) => l.chave === COMPRA)!;
  expect([num(daPessoa.livre_ate), num(daPessoa.teto)]).toEqual([1000, 3000]);
  const efetivo = aba.getByTestId(`lim-efetivo-${COMPRA}`);
  await expect(efetivo).toBeVisible();
  await expect(efetivo.getByTestId(`lim-efetivo-${COMPRA}-vigor`)).toHaveText("Aplica-se o atual"); // os módulos seguem em compat (regra 11)
  await expect(efetivo.getByTestId(`lim-efetivo-${COMPRA}-livre`)).toContainText("1.000");
  await expect(efetivo.getByTestId(`lim-efetivo-${COMPRA}-teto`)).toContainText("3.000");
  await semRolagemLateral(page);

  // a API: valor negativo, faixa invertida, chave que o sistema não confere, papel que não serve à pessoa e percentual acima de 100 (no
  // grupo) voltam 422; a alçada da empresa vem do cadastro (409 limite_legado); ninguém altera os próprios limites (403)
  const sujeito = { sujeito_tipo: "usuario", sujeito_id: pessoa.id };
  for (const limite of [
    { chave: COMPRA, papel_regra: "valor", livre_ate: "-1" },
    { chave: COMPRA, papel_regra: "valor", livre_ate: "3000", teto: "1000" },
    { chave: "compras.limite_que_nao_existe", papel_regra: "valor", livre_ate: "1" },
    { chave: COMPRA, papel_regra: "teto", livre_ate: "1" },
  ]) {
    const r = await resposta("PUT", "/acesso/limites", { ...sujeito, limites: [limite] });
    expect(r.status(), JSON.stringify(limite)).toBe(422);
  }
  const acima = await resposta("PUT", "/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [{ chave: DESCONTO, papel_regra: "valor", livre_ate: "150" }] });
  expect(acima.status()).toBe(422);
  const desconto = await resposta("PUT", "/acesso/limites", { ...sujeito, limites: [{ chave: DESCONTO, papel_regra: "valor", livre_ate: "10" }] });
  expect(desconto.status()).toBe(409);
  const proprio = await resposta("PUT", "/acesso/limites", { sujeito_tipo: "usuario", sujeito_id: eu.id, limites: [] });
  expect(proprio.status()).toBe(403);
  const legado = await resposta("PUT", "/acesso/limites", { sujeito_tipo: "empresa", limites: [{ chave: COMPRA, papel_regra: "padrao", livre_ate: "100" }] });
  expect(legado.status()).toBe(409);
  // «meus limites»: quem pergunta vê só os seus
  const meus = (await get("/eu/limites")) as { pessoa_id: string; linhas: { chave: string }[] };
  expect(meus.pessoa_id).toBe(eu.id);
  expect(meus.linhas.map((l) => l.chave)).toContain(DESCONTO);
});

// PERM-23: a aba «Modelos» (catálogo do sistema, criar grupo a partir do modelo, exportar e importar). Tudo se faz tocando.
test("grupos: aba Modelos cria grupo do modelo e exporta e importa em JSON", async ({ page, request }, info) => {
  const { email, get } = await empresaPorApi(request, { prefixo: "modelos", empresa: "Modelos E2E", nome: "Operador Modelos", base }, info);
  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Modelos" }).click();
  const aba = page.getByTestId("acesso-modelos");
  await expect(aba.getByTestId("modelo-comprador")).toBeVisible();
  const toque = await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches);
  if (toque) conferirAlturaDeToque((await aba.getByTestId("modelo-comprador-criar").boundingBox())!.height);
  await aba.getByTestId("modelo-comprador-nome").fill("Comprador da matriz");
  await aba.getByTestId("modelo-comprador-criar").click();
  await expect(aba.getByTestId("modelo-grupo-Comprador da matriz")).toBeVisible();
  await expect(page.locator(".toasts .toast")).toHaveCount(0); // o aviso «Grupo criado» fica sobre «Importar» no tablet, e o ponteiro em cima dele para o relógio
  const grupos = async () => (await get("/grupos-acesso")) as { nome: string; permissoes: string[] }[];
  expect((await grupos()).find((g) => g.nome === "Comprador da matriz")?.permissoes).toContain("estoque.compras.*");

  // exportar traz o grupo no formato versionado; importar um arquivo com chave inventada lista o erro e não grava nada
  await aba.getByTestId("modelos-exportar").click();
  await expect(aba.getByTestId("modelos-json")).toHaveValue(/nitrous\.politica\/v1/);
  await expect(aba.getByTestId("modelos-json")).toHaveValue(/Comprador da matriz/);
  await aba.getByTestId("modelos-json").fill(JSON.stringify({ formato: "nitrous.politica/v1", grupos: [{ nome: "Inventado", tipo: "papel", permissoes: ["modulo.inventado.ver"], negadas: [], exige_duas_etapas: false }] }));
  await aba.getByTestId("modelos-importar").click();
  await expect(aba).toContainText("modulo.inventado.ver");
  expect((await grupos()).some((g) => g.nome === "Inventado")).toBe(false);
  await semRolagemLateral(page);
});

// PERM-25: delegação com prazo. Quem recebe vê a faixa «atendendo por delegação» e o delegante revoga pela tela (tocando, sem passar o mouse).
// Precisa do banco da pilha para ligar o módulo (`delegacao` = ativo), como os specs dos limites.
test("delegação: faixa para quem recebe e revogação pela tela", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "delegacao", empresa: "Delegação E2E", nome: "Dono Delegação", base }, info);
  const ligou = sqlNoBanco(`UPDATE acesso_config SET modo = '{"delegacao":"ativo","clientes":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ligou, "sem E2E_DB_LIMITES (acesso ao banco da pilha) para ligar o módulo");
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Sem poder", permissoes: ["cadastros.clientes.ver"] });
  const recebe = "recebe." + dono.email;
  await dono.post("/funcionarios", { nome: "Substituta Delegação", email: recebe, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  sqlNoBanco(`UPDATE users SET email_confirmado = true WHERE email = '${recebe}'`, process.env.E2E_DB_LIMITES);
  const pessoas = (await dono.get("/delegacoes/pessoas")) as { id: string; nome: string }[];
  const alvo = pessoas.find((p) => p.nome === "Substituta Delegação");
  expect(alvo, "a substituta aparece na lista de quem pode receber").toBeTruthy();
  const fim = new Date(Date.now() + 86_400_000).toISOString(); // data-real: janela de 1 dia contada do relógio do servidor, no preparo
  await dono.post("/delegacoes", { para_usuario_id: alvo!.id, acoes: ["cadastros.clientes.criar"], motivo: "Férias do dono", fim });

  // quem recebe: a faixa diz de quem e até quando
  await entrar(page, recebe, { exato: true, titulo: "Substituta" });
  await expect(page.getByTestId("faixa-delegacao")).toContainText("Dono Delegação");
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });

  // o delegante vê a delegação vigente e revoga; depois a faixa some para quem recebia
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, dono.email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/delegacoes");
  const item = page.getByTestId("delegacao-item").first();
  await expect(item).toContainText("Substituta Delegação");
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  const revogar = item.getByTestId("delegacao-revogar");
  if (info.project.use.hasTouch) conferirAlturaDeToque((await revogar.boundingBox())!.height);
  await revogar.click();
  await page.getByRole("dialog").getByRole("button", { name: "Revogar" }).click();
  await expect(page.getByTestId("delegacao-revogar")).toHaveCount(0);
  await expect.poll(async () => ((await dono.get("/delegacoes?todas=true")) as { estado: string }[])[0].estado).toBe("revogada");

  // quem recebia entra de novo: a faixa sumiu
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, recebe, { exato: true, titulo: "Substituta" });
  await expect(page.getByTestId("faixa-delegacao")).toHaveCount(0);

  // nova delegação pela tela: no celular pergunta antes, e «Cancelar» não grava
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, dono.email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/delegacoes");
  const delegadas = () => dono.get("/delegacoes?todas=true") as Promise<unknown[]>;
  await page.getByTestId("delegacao-nova").click();
  const nova = page.getByRole("dialog").first();
  await nova.getByTestId("delegacao-para").selectOption(alvo!.id);
  await nova.getByTestId("delegacao-motivo").fill("Folga do dono");
  // a ação é de cadastro de clientes: o módulo «clientes» está ligado no preparo deste teste
  const modulos = (await dono.get("/permissoes")) as { modulo: string; itens: { chave: string; nome: string }[] }[];
  const modulo = modulos.find((m) => m.itens.some((i) => i.chave === "cadastros.clientes.criar"))!;
  const acao = modulo.itens.find((i) => i.chave === "cadastros.clientes.criar")!;
  await nova.locator("fieldset.del-modulo").filter({ has: page.locator("legend", { hasText: modulo.modulo }) }).getByRole("checkbox", { name: acao.nome, exact: true }).check();
  await provarPergunta(page, () => page.getByTestId("delegacao-criar").click(), "Delegar acesso", delegadas);
  await expect.poll(async () => (await delegadas()).length).toBe(2);
});

// PERM-25b: a tela de delegações e a janela de nova delegação (com o limite próprio) em todos os tamanhos e nos dois temas.
test("delegação: tela e limites próprios em todos os tamanhos", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "deltela", empresa: "Delegação Tela", nome: "Dono Tela", base }, info);
  await entrar(page, dono.email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/delegacoes");
  await expect(page.getByTestId("delegacoes")).toBeVisible();
  await verificarTelaResponsiva(page, info, "delegacoes");
  await page.getByTestId("delegacao-nova").click();
  const janela = page.getByRole("dialog");
  await janela.getByRole("checkbox", { name: /Aprovar ou rejeitar compras/ }).check();
  await expect(janela.getByTestId("delegacao-limite-alcada.aprovacao_valor_max")).toBeVisible();
  // o campo nativo de data e hora tem partes internas (dia, mês, hora…) em que o Tab para sem trocar de campo: a ordem é conferida até chegar nele
  await verificarTelaResponsiva(page, info, "delegacao-nova", { passosTeclado: 2 });
});
