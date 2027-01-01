import { confirmarAlteracaoDeAcesso, confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral, verificarTelaResponsiva } from "./helpers/layout";

// PERM-22 (docs/modulos/permissoes-v2.md §5, §6 e §24): tipo do grupo, matriz tri-estado (concede · nega · herda) e a aba «Pessoas» (grupos
// adicionais, ajustes individuais e visão efetiva). Roda no computador e nos perfis de toque (a lista `toque` do playwright.config.ts inclui
// este arquivo): tudo se faz tocando, e os alvos têm 44 px nos aparelhos de toque. O modo do motor por módulo só se liga no banco, então aqui
// o que se prova é a tela, a API que ela chama e o que fica gravado; a álgebra e o modo ativo ficam nos testes Go (acesso_perm22_test.go).

type GrupoApi = { id: string; nome: string; tipo: string; permissoes: string[]; negadas: string[] };
type PessoaApi = { grupos: { grupo_id: string }[]; ajustes: { acao: string; efeito: string; motivo: string }[]; proprio: boolean };

const linhaDe = (page: Page, texto: string) => page.getByRole("row").filter({ hasText: texto }).or(page.locator(".lista-cartoes article").filter({ hasText: texto }));

test("grupos: tipo, matriz tri-estado e aba Pessoas", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "matriz", empresa: "Matriz E2E", nome: "Gestora Matriz", base }, info);
  const catalogo = (await get("/permissoes")) as { modulo: string; itens: { chave: string; nome: string }[] }[];
  const chaves = catalogo.flatMap((m) => m.itens.map((i) => i.chave));
  const criar = chaves.find((c) => c.endsWith(".criar"))!;
  const excluir = chaves.find((c) => c.endsWith(".excluir"))!;
  expect(criar && excluir).toBeTruthy();

  const papel = (await post("/grupos-acesso", { nome: "Caixa matriz", permissoes: [criar] })) as { id: string };
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  const emailPessoa = emailUnico("pessoa-matriz", info);
  await post("/funcionarios", { nome: "Pessoa Matriz", email: emailPessoa, lojas: [lojaId], acesso: { permitir: true, grupo_id: papel.id, senha: SENHA } });
  // o acesso é da pessoa-usuário (não do funcionário): acha o id dela na lista da aba «Pessoas»
  const pessoa = ((await get("/acesso/pessoas")) as { id: string; email: string }[]).find((p) => p.email === emailPessoa)!;
  expect(pessoa).toBeTruthy();
  const grupos = async () => (await get("/grupos-acesso")) as GrupoApi[];

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  const toque = await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches);

  // editar o papel: a ação concedida aparece como «Concede»; negar a tira das permissões e grava em «negadas»
  await linhaDe(page, "Caixa matriz").getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  await expect(modal.getByTestId("grupo-tipo-select")).toHaveValue("papel");
  await modal.getByTestId("matriz-busca").fill(criar);
  const linhaCriar = modal.getByTestId(`matriz-${criar}`);
  await expect(linhaCriar.getByTestId(`matriz-${criar}-concede`)).toHaveAttribute("aria-pressed", "true");
  if (toque) conferirAlturaDeToque((await linhaCriar.getByTestId(`matriz-${criar}-nega`).boundingBox())!.height);
  await linhaCriar.getByTestId(`matriz-${criar}-nega`).click();
  await expect(linhaCriar.getByTestId(`matriz-${criar}-nega`)).toHaveAttribute("aria-pressed", "true");
  await expect(linhaCriar.getByTestId(`matriz-${criar}-concede`)).toHaveAttribute("aria-pressed", "false");
  await semRolagemLateral(page);
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  await confirmarAlteracaoDeAcesso(page);
  await expect(modal).toBeHidden();
  let g = (await grupos()).find((x) => x.id === papel.id)!;
  expect(g.tipo).toBe("papel");
  expect(g.negadas).toEqual([criar]);
  expect(g.permissoes).not.toContain(criar);

  // voltar a «Herda» tira a negação sem conceder nada
  await linhaDe(page, "Caixa matriz").getByRole("button", { name: "Editar" }).click();
  await modal.getByTestId("matriz-busca").fill(criar);
  await expect(modal.getByTestId(`matriz-${criar}-nega`)).toHaveAttribute("aria-pressed", "true");
  await modal.getByTestId(`matriz-${criar}-herda`).click();
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  await confirmarAlteracaoDeAcesso(page);
  await expect(modal).toBeHidden();
  g = (await grupos()).find((x) => x.id === papel.id)!;
  expect(g.negadas).toEqual([]);
  expect(g.permissoes).not.toContain(criar);

  // um grupo novo de restrição: só nega (não há «Concede») e não tem permissões
  await page.getByRole("button", { name: "Novo grupo" }).click();
  await modal.getByRole("textbox", { name: "Nome" }).fill("Sem exclusão matriz");
  await modal.getByTestId("grupo-tipo-select").selectOption("restricao");
  await modal.getByTestId("matriz-busca").fill(excluir);
  await expect(modal.getByTestId(`matriz-${excluir}-concede`)).toHaveCount(0);
  await modal.getByTestId(`matriz-${excluir}-nega`).click();
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  await expect(modal).toBeHidden();
  const restricao = (await grupos()).find((x) => x.nome === "Sem exclusão matriz")!;
  expect(restricao.tipo).toBe("restricao");
  expect(restricao.negadas).toEqual([excluir]);
  expect(restricao.permissoes).toEqual([]);
  await expect(page.getByTestId("grupo-tipo-Sem exclusão matriz")).toHaveText("Restrição");

  // aba «Pessoas»: grupo adicional (a restrição), ajuste individual com motivo e a visão efetiva
  await page.getByRole("tab", { name: "Pessoas" }).click();
  await linhaDe(page, "Pessoa Matriz").getByRole("button", { name: "Acesso" }).click();
  const acesso = page.getByTestId("acesso-pessoa-modal");
  await expect(acesso.getByText("Grupo principal:")).toContainText("Caixa matriz");
  await acesso.getByTestId("ap-grupo-adicionar").click();
  await acesso.getByTestId("ap-grupo-0-grupo").selectOption(restricao.id);
  await provarPergunta(page, () => acesso.getByTestId("ap-grupos-salvar").click(), "Alterar acesso", () => get(`/acesso/pessoas/${pessoa.id}`));
  await expect(async () => expect(((await get(`/acesso/pessoas/${pessoa.id}`)) as PessoaApi).grupos.map((x) => x.grupo_id)).toEqual([restricao.id])).toPass();

  await acesso.getByTestId("ap-ajuste-adicionar").click();
  await acesso.getByTestId("ap-ajuste-0-acao").selectOption(criar);
  await acesso.getByTestId("ap-ajuste-0-efeito-desliga").click();
  // sem motivo o servidor recusa e a tela mostra o erro
  await acesso.getByTestId("ap-ajustes-salvar").click();
  await confirmarNoCelular(page, "Alterar acesso");
  await expect(acesso.getByTestId("ap-erro-ajustes")).toBeVisible();
  await acesso.getByTestId("ap-ajuste-0-motivo").fill("Teste E2E da matriz");
  if (toque) conferirAlturaDeToque((await acesso.getByTestId("ap-ajustes-salvar").boundingBox())!.height);
  await provarPergunta(page, () => acesso.getByTestId("ap-ajustes-salvar").click(), "Alterar acesso", () => get(`/acesso/pessoas/${pessoa.id}`));
  await expect(async () => expect(((await get(`/acesso/pessoas/${pessoa.id}`)) as PessoaApi).ajustes).toEqual([expect.objectContaining({ acao: criar, efeito: "desliga", motivo: "Teste E2E da matriz" })])).toPass();

  // visão efetiva: a ação filtrada aparece com a origem do ajuste
  await acesso.getByTestId("ap-efetivo-busca").fill(criar);
  const efetiva = acesso.getByTestId(`ap-efetivo-${criar}`);
  await expect(efetiva).toBeVisible();
  await expect(efetiva).toContainText("ajuste: desliga");
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }

  // «Herdar» tira o ajuste (herda = sem linha)
  await acesso.getByTestId("ap-ajuste-0-herdar").click();
  await acesso.getByTestId("ap-ajustes-salvar").click();
  await confirmarNoCelular(page, "Alterar acesso");
  await expect(async () => expect(((await get(`/acesso/pessoas/${pessoa.id}`)) as PessoaApi).ajustes).toEqual([])).toPass();
  await page.keyboard.press("Escape");

  // ninguém altera o próprio acesso: a tela avisa e trava os botões; a API recusa (invariante 4)
  await page.getByTestId("pessoas-busca").fill(email);
  await linhaDe(page, "Gestora Matriz").getByRole("button", { name: "Acesso" }).click();
  await expect(page.getByTestId("acesso-proprio")).toBeVisible();
  await expect(page.getByTestId("ap-ajustes-salvar")).toBeDisabled();
});

// PERM-24 (permissoes-v2.md §24.1): o editor guarda a mudança no rascunho (nada muda na empresa), a aba «Histórico» mostra o diff e o impacto,
// publicar cria a versão 1 e «Restaurar» publica o estado antigo como versão nova, sem apagar o histórico.
test("grupos: rascunho, publicação, versões e restaurar", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "politica", empresa: "Politica E2E", nome: "Gestora Politica", base }, info);
  const catalogo = (await get("/permissoes")) as { itens: { chave: string }[] }[];
  const chave = catalogo.flatMap((m) => m.itens.map((i) => i.chave)).find((c) => c.endsWith(".criar"))!;
  const grupo = (await post("/grupos-acesso", { nome: "Caixa politica", permissoes: [chave] })) as { id: string };
  const doGrupo = async () => ((await get("/grupos-acesso")) as { id: string; permissoes: string[] }[]).find((g) => g.id === grupo.id)!;

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await linhaDe(page, "Caixa politica").getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  await modal.getByTestId("matriz-busca").fill(chave);
  await modal.getByTestId(`matriz-${chave}-nega`).click();
  await modal.getByTestId("grupo-no-rascunho").click();
  await expect(modal).toBeHidden();

  // nada mudou na empresa; o diff e a publicação estão na aba Histórico
  expect((await doGrupo()).permissoes).toContain(chave);
  const historico = page.getByTestId("acesso-historico");
  await expect(historico).toBeVisible();
  await expect(historico.getByTestId("pol-rascunho-diff")).toContainText(chave);
  await semRolagemLateral(page);
  await historico.getByTestId("pol-publicar").click();
  const pub = page.getByTestId("pol-publicar-modal");
  await pub.getByTestId("pol-motivo").fill("Tirar criar do caixa");
  await page.getByTestId("pol-publicar-confirmar").click();
  await expect(historico.getByTestId("pol-versao-1")).toBeVisible();
  expect((await doGrupo()).permissoes).not.toContain(chave);

  // a tela de restauração abre com o impacto; o histórico fica na lista
  await historico.getByTestId("pol-versao-1-restaurar").click();
  const rest = page.getByTestId("pol-restaurar-modal");
  await expect(rest).toBeVisible();
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }
});

// PERM-32: conferência visual nos 7 tamanhos (1920/1366 mouse; 1180/1024/820/390/360 toque) e 2 temas, teclado e alvos de 44 px.
test("PERM-32: conferência visual de Grupos, matriz tri-estado e Pessoas", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "perm32-grp", empresa: "PERM32 Grupos", nome: "Gestora PERM32", base }, info);
  const catalogo = (await get("/permissoes")) as { itens: { chave: string }[] }[];
  const criar = catalogo.flatMap((m) => m.itens.map((i) => i.chave)).find((c) => c.endsWith(".criar"))!;
  const grupo = (await post("/grupos-acesso", { nome: "Caixa visual", permissoes: [criar] })) as { id: string };
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  await post("/funcionarios", { nome: "Pessoa Visual", email: emailUnico("pessoa-perm32", info), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await expect(linhaDe(page, "Caixa visual")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-grupos");

  await linhaDe(page, "Caixa visual").getByRole("button", { name: "Editar" }).click();
  await expect(page.getByTestId("grupo-tipo-select")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-grupo-matriz-modal");
  await page.keyboard.press("Escape");

  await page.getByRole("tab", { name: "Pessoas" }).click();
  await expect(linhaDe(page, "Pessoa Visual")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-pessoas");

  await linhaDe(page, "Pessoa Visual").getByRole("button", { name: "Acesso" }).click();
  await expect(page.getByTestId("acesso-pessoa-modal")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-pessoa-modal");
});

test("PERM-32: conferência visual de Campos, Modelos, Horário e rede, Simulador e Histórico", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "perm32-abas", empresa: "PERM32 Abas", nome: "Gestora Abas", base }, info);
  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");

  await page.getByRole("tab", { name: "Campos" }).click();
  await expect(page.getByTestId("cmp-editor")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-campos");

  await page.getByRole("tab", { name: "Modelos" }).click();
  await expect(page.getByTestId("acesso-modelos")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-modelos");

  await page.getByRole("tab", { name: "Horário e rede" }).click();
  await expect(page.getByTestId("acesso-contexto")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-contexto");

  await page.getByRole("tab", { name: "Simulador" }).click();
  await expect(page.getByTestId("acesso-simulador")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-simulador");

  await page.getByRole("tab", { name: "Histórico" }).click();
  await expect(page.getByTestId("acesso-historico")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-historico");
});

test("PERM-32: conferência visual de Segurança (todas as abas) e Equipes", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "perm32-seg", empresa: "PERM32 Seguranca", nome: "Gestora Seguranca", base }, info);
  await entrar(page, email, { exato: true, titulo: "Gestora" });

  await page.goto("/configuracoes/seguranca");
  await expect(page.getByTestId("seguranca")).toBeVisible();
  await verificarTelaResponsiva(page, info, "seguranca-alertas");

  for (const [aba, rotulo, slug] of [
    ["configuracao", "Destinatários e tipos de alerta", "seguranca-config"],
    ["sessoes", "Aparelhos e sessões", "seguranca-sessoes"],
    ["trilha", "Trilha de acesso", "seguranca-trilha"],
    ["emergencia", "Emergências", "seguranca-emergencia"],
    ["regras", "Regras de sessão", "seguranca-regras"],
    ["exportar", "Exportar dados", "seguranca-exportar"],
  ] as const) {
    await page.getByRole("tab", { name: rotulo }).click();
    await expect(page).toHaveURL(new RegExp(`aba=${aba}`));
    await expect(page.locator(".spinner")).toHaveCount(0);
    await verificarTelaResponsiva(page, info, slug);
  }

  await page.goto("/configuracoes/equipes");
  await expect(page.getByRole("heading", { name: "Equipes" }).first()).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-equipes");
});
